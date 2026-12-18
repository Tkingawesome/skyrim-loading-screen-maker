//go:build windows

package main

import (
	"fmt"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Native Windows file dialogs (IFileOpenDialog), called through COM vtables.

var (
	ole32                = windows.NewLazySystemDLL("ole32.dll")
	shell32              = windows.NewLazySystemDLL("shell32.dll")
	procCoCreateInstance = ole32.NewProc("CoCreateInstance")
	procCoInitializeEx   = ole32.NewProc("CoInitializeEx")
	procCoTaskMemFree    = ole32.NewProc("CoTaskMemFree")
	procSHCreateItem     = shell32.NewProc("SHCreateItemFromParsingName")

	clsidFileOpenDialog = windows.GUID{Data1: 0xDC1C5A9C, Data2: 0xE88A, Data3: 0x4DDE,
		Data4: [8]byte{0xA5, 0xA1, 0x60, 0xF8, 0x2A, 0x20, 0xAE, 0xF7}}
	iidIFileOpenDialog = windows.GUID{Data1: 0xD57C7288, Data2: 0xD4AD, Data3: 0x4768,
		Data4: [8]byte{0xBE, 0x02, 0x9D, 0x96, 0x95, 0x32, 0xD9, 0x60}}
	iidIShellItem = windows.GUID{Data1: 0x43826D1E, Data2: 0xE718, Data3: 0x42EE,
		Data4: [8]byte{0xBC, 0x55, 0xA1, 0xE2, 0x61, 0xC3, 0x7B, 0xFE}}
)

const (
	fosPickFolders     = 0x20
	fosForceFileSystem = 0x40
	fosAllowMulti      = 0x200
	fosPathMustExist   = 0x800
	fosFileMustExist   = 0x1000
	sigdnFileSysPath   = 0x80058000
	errCancelled       = 0x800704C7 // HRESULT_FROM_WIN32(ERROR_CANCELLED)

	// vtable slots
	vRelease       = 2
	vShow          = 3
	vSetFileTypes  = 4
	vSetOptions    = 9
	vGetOptions    = 10
	vSetFolder     = 12
	vSetTitle      = 17
	vGetResult     = 20
	vGetResults    = 27 // IFileOpenDialog
	vItemGetName   = 5  // IShellItem::GetDisplayName
	vArrayGetCount = 7  // IShellItemArray
	vArrayGetItem  = 8
)

// comObj is a COM interface pointer: its first field points at the vtable.
type comObj struct{ vtbl *[32]uintptr }

func (o *comObj) ptr() uintptr { return uintptr(unsafe.Pointer(o)) }

// method returns the function pointer in slot i of the object's vtable.
func method(o *comObj, i int) uintptr { return o.vtbl[i] }

func release(o *comObj) {
	if o != nil {
		_, _, _ = syscall.SyscallN(method(o, vRelease), o.ptr())
	}
}

type filterSpec struct{ name, spec *uint16 }

// openDialog shows a modal Explorer-style open dialog. It returns nil when cancelled.
func openDialog(owner uintptr, folders, multi bool, title, initial string) ([]string, error) {
	_, _, _ = procCoInitializeEx.Call(0, 2) // apartment-threaded; harmless if already initialised

	var dlg *comObj
	hr, _, _ := procCoCreateInstance.Call(uintptr(unsafe.Pointer(&clsidFileOpenDialog)), 0, 1, // CLSCTX_INPROC_SERVER
		uintptr(unsafe.Pointer(&iidIFileOpenDialog)), uintptr(unsafe.Pointer(&dlg)))
	if uint32(hr) != 0 || dlg == nil {
		return nil, fmt.Errorf("could not open the file dialog (0x%08X)", uint32(hr))
	}
	defer release(dlg)

	var opts uint32
	_, _, _ = syscall.SyscallN(method(dlg, vGetOptions), dlg.ptr(), uintptr(unsafe.Pointer(&opts)))
	opts |= fosForceFileSystem | fosPathMustExist
	if folders {
		opts |= fosPickFolders
	} else {
		opts |= fosFileMustExist
	}
	if multi {
		opts |= fosAllowMulti
	}
	_, _, _ = syscall.SyscallN(method(dlg, vSetOptions), dlg.ptr(), uintptr(opts))

	t, _ := windows.UTF16PtrFromString(title)
	_, _, _ = syscall.SyscallN(method(dlg, vSetTitle), dlg.ptr(), uintptr(unsafe.Pointer(t)))

	if !folders {
		n1, _ := windows.UTF16PtrFromString("Images")
		s1, _ := windows.UTF16PtrFromString("*.png;*.jpg;*.jpeg;*.webp;*.bmp;*.tga;*.tif;*.tiff;*.gif")
		n2, _ := windows.UTF16PtrFromString("All files")
		s2, _ := windows.UTF16PtrFromString("*.*")
		specs := []filterSpec{{n1, s1}, {n2, s2}}
		_, _, _ = syscall.SyscallN(method(dlg, vSetFileTypes), dlg.ptr(), uintptr(len(specs)), uintptr(unsafe.Pointer(&specs[0])))
	}

	if initial = strings.TrimSpace(initial); initial != "" {
		if p, err := windows.UTF16PtrFromString(initial); err == nil {
			var item *comObj
			r, _, _ := procSHCreateItem.Call(uintptr(unsafe.Pointer(p)), 0,
				uintptr(unsafe.Pointer(&iidIShellItem)), uintptr(unsafe.Pointer(&item)))
			if uint32(r) == 0 && item != nil {
				_, _, _ = syscall.SyscallN(method(dlg, vSetFolder), dlg.ptr(), item.ptr())
				release(item)
			}
		}
	}

	hr, _, _ = syscall.SyscallN(method(dlg, vShow), dlg.ptr(), owner)
	switch uint32(hr) {
	case 0:
	case errCancelled:
		return nil, nil
	default:
		return nil, fmt.Errorf("file dialog failed (0x%08X)", uint32(hr))
	}

	if multi {
		var arr *comObj
		hr, _, _ = syscall.SyscallN(method(dlg, vGetResults), dlg.ptr(), uintptr(unsafe.Pointer(&arr)))
		if uint32(hr) != 0 || arr == nil {
			return nil, fmt.Errorf("could not read the selection (0x%08X)", uint32(hr))
		}
		defer release(arr)
		var count uint32
		_, _, _ = syscall.SyscallN(method(arr, vArrayGetCount), arr.ptr(), uintptr(unsafe.Pointer(&count)))
		var paths []string
		for i := uint32(0); i < count; i++ {
			var item *comObj
			if r, _, _ := syscall.SyscallN(method(arr, vArrayGetItem), arr.ptr(), uintptr(i), uintptr(unsafe.Pointer(&item))); uint32(r) == 0 {
				if p := itemPath(item); p != "" {
					paths = append(paths, p)
				}
				release(item)
			}
		}
		return paths, nil
	}

	var item *comObj
	hr, _, _ = syscall.SyscallN(method(dlg, vGetResult), dlg.ptr(), uintptr(unsafe.Pointer(&item)))
	if uint32(hr) != 0 || item == nil {
		return nil, fmt.Errorf("could not read the selection (0x%08X)", uint32(hr))
	}
	defer release(item)
	if p := itemPath(item); p != "" {
		return []string{p}, nil
	}
	return nil, fmt.Errorf("that location is not a folder on disk")
}

func itemPath(item *comObj) string {
	var name *uint16
	r, _, _ := syscall.SyscallN(method(item, vItemGetName), item.ptr(), sigdnFileSysPath, uintptr(unsafe.Pointer(&name)))
	if uint32(r) != 0 || name == nil {
		return ""
	}
	defer procCoTaskMemFree.Call(uintptr(unsafe.Pointer(name)))
	return windows.UTF16PtrToString(name)
}
