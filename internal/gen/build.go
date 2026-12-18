package gen

import (
	"archive/zip"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// Options describe the mod to build.
type Options struct {
	ModName     string    `json:"modName"`    // folder name and asset sub-folder
	PluginName  string    `json:"pluginName"` // plugin file name; empty = <ModName>.esp
	OutputDir   string    `json:"outputDir"`
	Author      string    `json:"author"`
	ScreenRatio float64   `json:"screenRatio"`
	Mode        string    `json:"mode"`
	MaxSize     int       `json:"maxSize"`
	Format      string    `json:"format"`
	Mipmaps     bool      `json:"mipmaps"`
	Prefer      bool      `json:"prefer"`
	MainMenu    bool      `json:"mainMenu"`
	Light       bool      `json:"light"`
	FOV         float64   `json:"fov"`
	Placement   Placement `json:"placement"`
}

// Item is one source image and its loading screen text.
type Item struct {
	Path    string `json:"path"`
	Caption string `json:"caption"`
}

// Result describes a finished build.
type Result struct {
	PluginName string   `json:"pluginName"`
	ZipPath    string   `json:"zipPath"` // the finished mod, ready for a mod manager
	Count      int      `json:"count"`
	Light      bool     `json:"light"`
	Skipped    []string `json:"skipped"`
}

// Defaults fills in unset options.
func (o *Options) Defaults() {
	o.ModName = SafeName(o.ModName, 32)
	if o.ModName == "image" {
		o.ModName = "CustomLoadingScreens"
	}
	o.PluginName = PluginFileName(o.PluginName, o.ModName)
	if o.ScreenRatio <= 0 {
		o.ScreenRatio = 16.0 / 9
	}
	if o.Mode != ModeFill && o.Mode != ModeStretch {
		o.Mode = ModeFit
	}
	switch o.MaxSize {
	case 512, 1024, 2048, 4096:
	default:
		o.MaxSize = 2048
	}
	if o.Format != FormatRGBA {
		o.Format = FormatBC1
	}
	if o.FOV <= 3 || o.FOV > 170 {
		o.FOV = DefaultFOV
	}
	o.Placement = o.Placement.withDefaults()
}

// Build creates the mod as a single zip in OutputDir. The files are written to
// a temporary folder first, which is removed afterwards.
// log receives progress lines; progress receives (done, total).
func Build(ctx context.Context, o Options, items []Item, log func(string), progress func(int, int)) (*Result, error) {
	o.Defaults()
	if len(items) == 0 {
		return nil, fmt.Errorf("no images selected")
	}
	if o.OutputDir == "" {
		return nil, fmt.Errorf("choose an output folder")
	}
	if err := os.MkdirAll(o.OutputDir, 0o755); err != nil {
		return nil, err
	}
	stage, err := os.MkdirTemp("", "loadscreen-build-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(stage)
	modDir := filepath.Join(stage, o.ModName)
	meshRel := filepath.Join("meshes", o.ModName)
	texRel := filepath.Join("textures", o.ModName)
	for _, d := range []string{meshRel, texRel} {
		if err := os.MkdirAll(filepath.Join(modDir, d), 0o755); err != nil {
			return nil, err
		}
	}

	// unique, path-safe file stems, decided up front so workers can run in parallel
	stems := make([]string, len(items))
	used := map[string]bool{}
	for i, it := range items {
		base := SafeName(strings.TrimSuffix(filepath.Base(it.Path), filepath.Ext(it.Path)), 40)
		stem := base
		for k := 2; used[strings.ToLower(stem)]; k++ {
			stem = fmt.Sprintf("%s_%d", base, k)
		}
		used[strings.ToLower(stem)] = true
		stems[i] = stem
	}

	results := make([]oneResult, len(items))
	jobs := make(chan int)
	var wg sync.WaitGroup
	var mu sync.Mutex
	finished := 0
	workers := min(runtime.NumCPU(), 4, len(items))
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				r := buildOne(o, items[i], stems[i], modDir, meshRel, texRel)
				results[i] = r
				mu.Lock()
				finished++
				if r.err != nil {
					log(fmt.Sprintf("Skipped %s: %v", filepath.Base(items[i].Path), r.err))
				} else {
					log(fmt.Sprintf("[%d/%d] %s", finished, len(items), filepath.Base(items[i].Path)))
				}
				if progress != nil {
					progress(finished, len(items))
				}
				mu.Unlock()
			}
		}()
	}
	for i := range items {
		if ctx.Err() != nil {
			break
		}
		jobs <- i
	}
	close(jobs)
	wg.Wait()
	if ctx.Err() != nil {
		return nil, fmt.Errorf("cancelled")
	}

	res := &Result{PluginName: o.PluginName}
	var screens []Screen
	var written []string
	for i, r := range results {
		if r.err != nil {
			res.Skipped = append(res.Skipped, filepath.Base(items[i].Path))
			continue
		}
		r.screen.EditorID = fmt.Sprintf("%s_%04d", truncate(o.ModName, 20), len(screens)+1)
		screens = append(screens, *r.screen)
		written = append(written, r.files...)
	}
	if len(screens) == 0 {
		return nil, fmt.Errorf("none of the images could be read")
	}

	res.Light = o.Light && len(screens) <= MaxLightScreens
	if o.Light && !res.Light {
		log(fmt.Sprintf("More than %d screens: writing a regular (non-ESL) plugin.", MaxLightScreens))
	}
	esp, err := BuildESP(screens, PluginOptions{
		Author: o.Author, Description: fmt.Sprintf("%d loading screens", len(screens)),
		Light: res.Light, Prefer: o.Prefer, MainMenu: o.MainMenu,
	})
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(modDir, o.PluginName), esp, 0o644); err != nil {
		return nil, err
	}
	written = append(written, o.PluginName)
	res.Count = len(screens)

	res.ZipPath = filepath.Join(o.OutputDir, o.ModName+".zip")
	log("Packing " + filepath.Base(res.ZipPath))
	// write next to the final name, then swap it in, so a failed build never
	// leaves a half-written zip behind
	tmpZip := res.ZipPath + ".partial"
	if err := writeZip(tmpZip, modDir, written); err != nil {
		os.Remove(tmpZip)
		return nil, err
	}
	if err := os.Rename(tmpZip, res.ZipPath); err != nil {
		os.Remove(tmpZip)
		return nil, err
	}
	return res, nil
}

type oneResult struct {
	screen *Screen
	files  []string
	err    error
}

func buildOne(o Options, it Item, stem, modDir, meshRel, texRel string) (r oneResult) {
	img, err := LoadImage(it.Path)
	if err != nil {
		r.err = err
		return
	}
	dds, _, _ := MakeDDS(img, o.MaxSize, o.Format, o.Mipmaps)
	texFile := filepath.Join(texRel, stem+".dds")
	if r.err = os.WriteFile(filepath.Join(modDir, texFile), dds, 0o644); r.err != nil {
		return
	}
	verts := PlaneVertices(o.ScreenRatio, float64(img.Rect.Dx())/float64(img.Rect.Dy()), o.Mode, o.FOV, o.Placement)
	nifFile := filepath.Join(meshRel, stem+".nif")
	texPath := `textures\` + o.ModName + `\` + stem + ".dds"
	if r.err = os.WriteFile(filepath.Join(modDir, nifFile), BuildNIF(verts, texPath), 0o644); r.err != nil {
		return
	}
	r.files = []string{texFile, nifFile}
	r.screen = &Screen{Mesh: o.ModName + `\` + stem + ".nif", Caption: CleanCaption(it.Caption), Bounds: Bounds(verts)}
	return
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

func writeZip(zipPath, root string, files []string) error {
	f, err := os.Create(zipPath)
	if err != nil {
		return err
	}
	zw := zip.NewWriter(f)
	for _, rel := range files {
		w, err := zw.Create(filepath.ToSlash(rel))
		if err != nil {
			f.Close()
			return err
		}
		src, err := os.Open(filepath.Join(root, rel))
		if err != nil {
			f.Close()
			return err
		}
		_, err = io.Copy(w, src)
		src.Close()
		if err != nil {
			f.Close()
			return err
		}
	}
	if err := zw.Close(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// ---- folder scanning ----

// ImageInfo describes a source image for the UI.
type ImageInfo struct {
	Path    string `json:"path"`
	Name    string `json:"name"`
	Width   int    `json:"width"`
	Height  int    `json:"height"`
	Caption string `json:"caption"` // from a <name>.txt file next to the image
	Error   string `json:"error,omitempty"`
}

// Inspect reads size and side-car caption for each path.
func Inspect(paths []string) []ImageInfo {
	out := make([]ImageInfo, len(paths))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 8)
	for i, p := range paths {
		wg.Add(1)
		go func(i int, p string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			info := ImageInfo{Path: p, Name: filepath.Base(p)}
			w, h, err := ImageSize(p)
			if err != nil {
				info.Error = err.Error()
			}
			info.Width, info.Height = w, h
			if b, err := os.ReadFile(strings.TrimSuffix(p, filepath.Ext(p)) + ".txt"); err == nil {
				info.Caption = CleanCaption(strings.TrimPrefix(string(b), "\ufeff"))
			}
			out[i] = info
		}(i, p)
	}
	wg.Wait()
	return out
}

// FindImages lists supported images in a folder, naturally sorted.
func FindImages(dir string, recursive bool) ([]string, error) {
	var found []string
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			if p == dir {
				return err
			}
			return nil // unreadable sub-folder: skip
		}
		if d.IsDir() {
			if p != dir && !recursive {
				return filepath.SkipDir
			}
			return nil
		}
		if IsImage(p) {
			found = append(found, p)
		}
		return nil
	})
	sort.SliceStable(found, func(i, j int) bool { return naturalLess(found[i], found[j]) })
	return found, err
}

var digits = regexp.MustCompile(`\d+|\D+`)

func naturalLess(a, b string) bool {
	pa, pb := digits.FindAllString(strings.ToLower(a), -1), digits.FindAllString(strings.ToLower(b), -1)
	for i := 0; i < len(pa) && i < len(pb); i++ {
		if pa[i] == pb[i] {
			continue
		}
		na, ea := strconv.Atoi(pa[i])
		nb, eb := strconv.Atoi(pb[i])
		if ea == nil && eb == nil && na != nb {
			return na < nb
		}
		return pa[i] < pb[i]
	}
	return len(pa) < len(pb)
}
