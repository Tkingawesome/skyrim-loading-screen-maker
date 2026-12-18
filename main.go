// Skyrim Loading Screen Maker turns a folder of images into a Skyrim Special
// Edition loading screen mod: DDS textures, NIF meshes and an ESP plugin.
package main

import (
	"embed"
	"flag"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"

	"loadscreenmaker/internal/app"
)

// version is set at build time: -ldflags "-X main.version=1.0.0"
var version = "dev"

//go:embed web
var webFiles embed.FS

func main() {
	addr := flag.String("addr", "127.0.0.1:0", "address for the UI server (development)")
	flag.Parse()

	web, _ := fs.Sub(webFiles, "web")
	srv := app.New(web, version, newNative())
	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		fatal("Could not start the user interface: " + err.Error())
		return
	}
	go func() { _ = http.Serve(ln, srv.Handler()) }()
	run(srv, fmt.Sprintf("http://%s/", ln.Addr().String()))
}

func fatal(msg string) {
	showError(msg)
	os.Exit(1)
}
