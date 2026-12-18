//go:build windows

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"syscall"
	"unsafe"

	"github.com/jchv/go-webview2"
	"github.com/jchv/go-webview2/webviewloader"
	"golang.org/x/sys/windows"

	"loadscreenmaker/internal/app"
)

const (
	appTitle       = "Skyrim Loading Screen Maker"
	webView2Link   = "https://developer.microsoft.com/microsoft-edge/webview2/"
	mbOK           = 0x0
	mbYesNo        = 0x4
	mbIconError    = 0x10
	mbIconWarning  = 0x30
	idYes          = 6
	smCxScreen     = 0
	smCyScreen     = 1
	dwmaDarkMode   = 20 // DWMWA_USE_IMMERSIVE_DARK_MODE (Windows 10 20H1+)
	dwmaDarkModeV1 = 19 // same attribute on older Windows 10 builds
)

var (
	user32               = windows.NewLazySystemDLL("user32.dll")
	dwmapi               = windows.NewLazySystemDLL("dwmapi.dll")
	procMessageBoxW      = user32.NewProc("MessageBoxW")
	procGetDpiForSystem  = user32.NewProc("GetDpiForSystem")
	procGetSystemMetrics = user32.NewProc("GetSystemMetrics")
	procDwmSetWindowAttr = dwmapi.NewProc("DwmSetWindowAttribute")
)

// The WebView2 message loop must stay on the main OS thread.
func init() { runtime.LockOSThread() }

type winNative struct {
	w    webview2.WebView
	hwnd uintptr
}

// newNative returns a placeholder until the window exists.
func newNative() app.Native { return &winNative{} }

// onUI runs f on the window thread (dialogs need it) and waits for it.
func (n *winNative) onUI(f func()) {
	if n.w == nil {
		f()
		return
	}
	done := make(chan struct{})
	n.w.Dispatch(func() {
		defer close(done)
		f()
	})
	<-done
}

func (n *winNative) PickFolder(title, initial string) (path string, err error) {
	n.onUI(func() {
		var paths []string
		paths, err = openDialog(n.hwnd, true, false, title, initial)
		if len(paths) > 0 {
			path = paths[0]
		}
	})
	return
}

func (n *winNative) PickImages(initial string) (paths []string, err error) {
	n.onUI(func() { paths, err = openDialog(n.hwnd, false, true, "Add images", initial) })
	return
}

func (n *winNative) Reveal(path string) error {
	cmd := exec.Command("explorer.exe")
	if st, err := os.Stat(path); err == nil && !st.IsDir() {
		// explorer wants exactly: /select,"C:\path\file" (Go's default quoting breaks it)
		cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `explorer.exe /select,"` + path + `"`}
	} else {
		cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `explorer.exe "` + path + `"`}
	}
	return cmd.Start()
}

func messageBox(text string, flags uintptr) uintptr {
	t, _ := windows.UTF16PtrFromString(text)
	c, _ := windows.UTF16PtrFromString(appTitle)
	r, _, _ := procMessageBoxW.Call(0, uintptr(unsafe.Pointer(t)), uintptr(unsafe.Pointer(c)), flags)
	return r
}

func showError(msg string) { messageBox(msg, mbOK|mbIconError) }

func openURL(url string) {
	_ = exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
}

func systemDPI() int {
	if procGetDpiForSystem.Find() == nil {
		if d, _, _ := procGetDpiForSystem.Call(); d >= 96 {
			return int(d)
		}
	}
	return 96
}

func screenSize() (int, int) {
	w, _, _ := procGetSystemMetrics.Call(smCxScreen)
	h, _, _ := procGetSystemMetrics.Call(smCyScreen)
	return int(w), int(h)
}

func darkTitleBar(hwnd uintptr) {
	if procDwmSetWindowAttr.Find() != nil {
		return
	}
	on := int32(1)
	r, _, _ := procDwmSetWindowAttr.Call(hwnd, dwmaDarkMode, uintptr(unsafe.Pointer(&on)), 4)
	if r != 0 {
		_, _, _ = procDwmSetWindowAttr.Call(hwnd, dwmaDarkModeV1, uintptr(unsafe.Pointer(&on)), 4)
	}
}

func run(srv *app.Server, url string) {
	if v, err := webviewloader.GetInstalledVersion(); err == nil && v == "" {
		if messageBox("This tool needs the Microsoft Edge WebView2 Runtime, which is part of Windows 11 "+
			"and most Windows 10 installs but is missing on this PC.\n\nOpen the download page now?",
			mbYesNo|mbIconWarning) == idYes {
			openURL(webView2Link)
		}
		return
	}

	// Window size in physical pixels: scale for the display and keep it on screen.
	dpi := systemDPI()
	sw, sh := screenSize()
	width := min(1320*dpi/96, sw*92/100)
	height := min(860*dpi/96, sh*88/100)

	// Dark background while the page loads (read by the WebView2 runtime).
	_ = os.Setenv("WEBVIEW2_DEFAULT_BACKGROUND_COLOR", "FF1B1B1F")
	dataDir := filepath.Join(os.Getenv("LOCALAPPDATA"), "SkyrimLoadingScreenMaker")

	w := webview2.NewWithOptions(webview2.WebViewOptions{
		AutoFocus: true,
		DataPath:  dataDir,
		WindowOptions: webview2.WindowOptions{
			Title: appTitle, Width: uint(width), Height: uint(height), IconId: 1, Center: true,
		},
	})
	if w == nil {
		showError("The window could not be created. Updating or repairing the Microsoft Edge WebView2 " +
			"Runtime usually fixes this:\n" + webView2Link)
		return
	}
	defer w.Destroy()

	hwnd := uintptr(w.Window())
	darkTitleBar(hwnd)
	w.SetSize(min(1000*dpi/96, width), min(660*dpi/96, height), webview2.HintMin)
	srv.SetNative(&winNative{w: w, hwnd: hwnd})
	w.Navigate(url)
	w.Run()
}
