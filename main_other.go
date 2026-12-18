//go:build !windows

package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"

	"loadscreenmaker/internal/app"
)

// On other platforms the app runs as a local server for development:
// open the printed address in a browser.

type devNative struct{}

func newNative() app.Native { return devNative{} }

var errNoDialogs = errors.New("file dialogs are only available on Windows: type or paste the path instead")

func (devNative) PickFolder(string, string) (string, error) { return "", errNoDialogs }
func (devNative) PickImages(string) ([]string, error)       { return nil, errNoDialogs }

func (devNative) Reveal(path string) error {
	if st, err := os.Stat(path); err == nil && !st.IsDir() {
		path = filepath.Dir(path)
	}
	cmd := "xdg-open"
	if runtime.GOOS == "darwin" {
		cmd = "open"
	}
	return exec.Command(cmd, path).Start()
}

func run(_ *app.Server, url string) {
	fmt.Println("Skyrim Loading Screen Maker", version, "- open", url)
	select {}
}

func showError(msg string) { fmt.Fprintln(os.Stderr, msg) }
