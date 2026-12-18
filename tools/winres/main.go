// Command winres writes rsrc_windows_amd64.syso, which `go build` links into
// the Windows executable: the app icon, a DPI-aware manifest and version info.
//
//	go run ./tools/winres -version 1.0.0
package main

import (
	"flag"
	"image/png"
	"log"
	"os"
	"strings"

	"github.com/tc-hib/winres"
	"github.com/tc-hib/winres/version"
)

func main() {
	ver := flag.String("version", "0.0.0", "version number, e.g. 1.2.0")
	icon := flag.String("icon", "build/icon.png", "square PNG, 256x256")
	out := flag.String("o", "rsrc_windows_amd64.syso", "output file")
	flag.Parse()
	v := strings.TrimPrefix(*ver, "v")

	f, err := os.Open(*icon)
	if err != nil {
		log.Fatal(err)
	}
	img, err := png.Decode(f)
	f.Close()
	if err != nil {
		log.Fatal(err)
	}
	ico, err := winres.NewIconFromResizedImage(img, []int{256, 64, 48, 32, 24, 16})
	if err != nil {
		log.Fatal(err)
	}

	rs := winres.ResourceSet{}
	if err := rs.SetIcon(winres.ID(1), ico); err != nil { // ID 1 is loaded for the window icon
		log.Fatal(err)
	}
	rs.SetManifest(winres.AppManifest{
		Description:         "Skyrim Loading Screen Maker",
		ExecutionLevel:      winres.AsInvoker,
		DPIAwareness:        winres.DPIPerMonitorV2,
		UseCommonControlsV6: true,
		LongPathAware:       true,
		Compatibility:       winres.Win10AndAbove,
	})

	vi := version.Info{}
	vi.SetFileVersion(v)
	vi.SetProductVersion(v)
	for k, val := range map[string]string{
		version.ProductName:      "Skyrim Loading Screen Maker",
		version.FileDescription:  "Skyrim Loading Screen Maker",
		version.OriginalFilename: "LoadingScreenMaker.exe",
		version.InternalName:     "LoadingScreenMaker",
		version.ProductVersion:   v,
		version.FileVersion:      v,
	} {
		if err := vi.Set(0, k, val); err != nil {
			log.Fatal(err)
		}
	}
	rs.SetVersionInfo(vi)

	w, err := os.Create(*out)
	if err != nil {
		log.Fatal(err)
	}
	defer w.Close()
	if err := rs.WriteObject(w, winres.ArchAMD64); err != nil {
		log.Fatal(err)
	}
}
