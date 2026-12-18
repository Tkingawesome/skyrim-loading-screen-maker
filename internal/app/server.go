// Package app serves the user interface and its JSON API on 127.0.0.1.
// On Windows the UI is shown in a WebView2 window; elsewhere (development)
// it can be opened in any browser.
package app

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"

	"loadscreenmaker/internal/gen"
)

// Native is what the host platform provides: file dialogs and Explorer.
type Native interface {
	// PickFolder shows a folder dialog; "" means cancelled.
	PickFolder(title, initial string) (string, error)
	// PickImages shows a multi-select image file dialog; nil means cancelled.
	PickImages(initial string) ([]string, error)
	// Reveal opens a folder, or shows a file in its folder.
	Reveal(path string) error
}

// Server is the local UI server.
type Server struct {
	web     fs.FS
	version string
	token   string

	nmu    sync.RWMutex
	native Native

	mu  sync.Mutex
	job *job

	thumbs  *thumbCache
	thumbMu chan struct{} // limits concurrent thumbnail decodes
}

type job struct {
	cancel  context.CancelFunc
	running bool
	done    int
	total   int
	log     []string
	result  *gen.Result
	err     string
}

// New creates a server for the embedded web files.
func New(web fs.FS, version string, native Native) *Server {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return &Server{
		web: web, version: version, token: hex.EncodeToString(b), native: native,
		thumbs: newThumbCache(256 << 20), thumbMu: make(chan struct{}, max(2, runtime.NumCPU())),
	}
}

// SetNative replaces the platform integration (the window exists only after start-up).
func (s *Server) SetNative(n Native) {
	s.nmu.Lock()
	s.native = n
	s.nmu.Unlock()
}

func (s *Server) nat() Native {
	s.nmu.RLock()
	defer s.nmu.RUnlock()
	return s.native
}

// Handler returns the HTTP handler.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/", s.index)
	mux.Handle("/assets/", http.StripPrefix("/assets/", http.FileServer(http.FS(s.web))))
	mux.HandleFunc("/thumb", s.thumb)
	api := map[string]func(*http.Request) (any, error){
		"info": s.apiInfo, "pick-folder": s.apiPickFolder, "pick-images": s.apiPickImages,
		"scan": s.apiScan, "inspect": s.apiInspect, "build": s.apiBuild, "status": s.apiStatus,
		"cancel": s.apiCancel, "reveal": s.apiReveal,
	}
	for name, fn := range api {
		fn := fn
		mux.HandleFunc("/api/"+name, func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost || r.Header.Get("X-Token") != s.token {
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
			out, err := fn(r)
			w.Header().Set("Content-Type", "application/json")
			if err != nil {
				w.WriteHeader(http.StatusBadRequest)
				out = map[string]string{"error": err.Error()}
			}
			_ = json.NewEncoder(w).Encode(out)
		})
	}
	return localOnly(mux)
}

// localOnly rejects requests whose Host is not the loopback address (DNS rebinding).
func localOnly(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if i := strings.LastIndex(host, ":"); i >= 0 {
			host = host[:i]
		}
		if host != "127.0.0.1" && host != "localhost" {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		h.ServeHTTP(w, r)
	})
}

func (s *Server) index(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	page, err := fs.ReadFile(s.web, "index.html")
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	page = bytes.ReplaceAll(page, []byte("{{TOKEN}}"), []byte(s.token))
	page = bytes.ReplaceAll(page, []byte("{{VERSION}}"), []byte(s.version))
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(page)
}

func decode[T any](r *http.Request) (T, error) {
	var v T
	err := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 32<<20)).Decode(&v)
	return v, err
}

// ---- API ----

func (s *Server) apiInfo(*http.Request) (any, error) {
	home, _ := os.UserHomeDir()
	return map[string]any{"version": s.version, "os": runtime.GOOS, "home": home, "sep": string(filepath.Separator)}, nil
}

func (s *Server) apiPickFolder(r *http.Request) (any, error) {
	req, err := decode[struct{ Title, Initial string }](r)
	if err != nil {
		return nil, err
	}
	p, err := s.nat().PickFolder(req.Title, req.Initial)
	return map[string]string{"path": p}, err
}

func (s *Server) apiPickImages(r *http.Request) (any, error) {
	req, err := decode[struct{ Initial string }](r)
	if err != nil {
		return nil, err
	}
	paths, err := s.nat().PickImages(req.Initial)
	if err != nil || len(paths) == 0 {
		return map[string]any{"images": []gen.ImageInfo{}}, err
	}
	return map[string]any{"images": gen.Inspect(paths)}, nil
}

func (s *Server) apiScan(r *http.Request) (any, error) {
	req, err := decode[struct {
		Folder    string
		Recursive bool
	}](r)
	if err != nil {
		return nil, err
	}
	st, err := os.Stat(req.Folder)
	if err != nil || !st.IsDir() {
		return nil, errors.New("folder not found: " + req.Folder)
	}
	paths, err := gen.FindImages(req.Folder, req.Recursive)
	if err != nil {
		return nil, err
	}
	return map[string]any{"folder": filepath.Clean(req.Folder), "images": gen.Inspect(paths)}, nil
}

func (s *Server) apiInspect(r *http.Request) (any, error) {
	req, err := decode[struct{ Paths []string }](r)
	if err != nil {
		return nil, err
	}
	return map[string]any{"images": gen.Inspect(req.Paths)}, nil
}

func (s *Server) apiBuild(r *http.Request) (any, error) {
	req, err := decode[struct {
		Options gen.Options
		Items   []gen.Item
		Test    bool // build the placement test instead of the user's images
	}](r)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.job != nil && s.job.running {
		return nil, errors.New("a build is already running")
	}
	ctx, cancel := context.WithCancel(context.Background())
	j := &job{cancel: cancel, running: true, total: max(1, len(req.Items))}
	s.job = j
	logf := func(line string) {
		s.mu.Lock()
		j.log = append(j.log, line)
		s.mu.Unlock()
	}
	prog := func(done, total int) {
		s.mu.Lock()
		j.done, j.total = done, total
		s.mu.Unlock()
	}
	go func() {
		var res *gen.Result
		var err error
		if req.Test {
			res, err = gen.BuildPlacementTest(ctx, req.Options, logf, prog)
		} else {
			res, err = gen.Build(ctx, req.Options, req.Items, logf, prog)
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		j.running, j.result = false, res
		if err != nil {
			j.err = err.Error()
		}
	}()
	return map[string]bool{"ok": true}, nil
}

func (s *Server) apiStatus(r *http.Request) (any, error) {
	req, _ := decode[struct{ Since int }](r)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.job == nil {
		return map[string]any{"running": false}, nil
	}
	j := s.job
	since := min(max(req.Since, 0), len(j.log))
	return map[string]any{
		"running": j.running, "done": j.done, "total": j.total,
		"log": j.log[since:], "next": len(j.log), "result": j.result, "error": j.err,
	}, nil
}

func (s *Server) apiCancel(*http.Request) (any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.job != nil && s.job.running {
		s.job.cancel()
	}
	return map[string]bool{"ok": true}, nil
}

func (s *Server) apiReveal(r *http.Request) (any, error) {
	req, err := decode[struct{ Path string }](r)
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(req.Path); err != nil {
		return nil, errors.New("not found: " + req.Path)
	}
	return map[string]bool{"ok": true}, s.nat().Reveal(req.Path)
}

// ---- thumbnails ----

func (s *Server) thumb(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if q.Get("t") != s.token {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	path := q.Get("p")
	size, _ := strconv.Atoi(q.Get("s"))
	size = min(max(size, 32), 2048)
	st, err := os.Stat(path)
	if err != nil || !gen.IsImage(path) {
		http.NotFound(w, r)
		return
	}
	key := path + "|" + strconv.Itoa(size) + "|" + strconv.FormatInt(st.ModTime().UnixNano(), 10)
	data, ok := s.thumbs.get(key)
	if !ok {
		s.thumbMu <- struct{}{}
		data, err = gen.Thumbnail(path, size)
		<-s.thumbMu
		if err != nil {
			http.Error(w, err.Error(), http.StatusUnsupportedMediaType)
			return
		}
		s.thumbs.put(key, data)
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	_, _ = w.Write(data)
}

type thumbCache struct {
	mu    sync.Mutex
	limit int
	size  int
	order []string
	items map[string][]byte
}

func newThumbCache(limit int) *thumbCache {
	return &thumbCache{limit: limit, items: map[string][]byte{}}
}

func (c *thumbCache) get(k string) ([]byte, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	v, ok := c.items[k]
	return v, ok
}

func (c *thumbCache) put(k string, v []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.items[k]; ok {
		return
	}
	c.items[k] = v
	c.order = append(c.order, k)
	c.size += len(v)
	for c.size > c.limit && len(c.order) > 1 {
		old := c.order[0]
		c.order = c.order[1:]
		c.size -= len(c.items[old])
		delete(c.items, old)
	}
}
