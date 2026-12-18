package app

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"
	"time"
)

type fakeNative struct{}

func (fakeNative) PickFolder(string, string) (string, error) { return "", nil }
func (fakeNative) PickImages(string) ([]string, error)       { return nil, nil }
func (fakeNative) Reveal(string) error                       { return nil }

func newTestServer(t *testing.T) (*Server, *httptest.Server) {
	web := fstest.MapFS{"index.html": {Data: []byte(`<meta name="token" content="{{TOKEN}}">`)}}
	s := New(web, "test", fakeNative{})
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(ts.Close)
	return s, ts
}

func call(t *testing.T, ts *httptest.Server, token, name string, body any, out any) int {
	b, _ := json.Marshal(body)
	req, _ := http.NewRequest("POST", ts.URL+"/api/"+name, bytes.NewReader(b))
	req.Header.Set("X-Token", token)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if out != nil {
		_ = json.NewDecoder(res.Body).Decode(out)
	}
	return res.StatusCode
}

func TestTokenRequired(t *testing.T) {
	_, ts := newTestServer(t)
	if code := call(t, ts, "wrong", "info", nil, nil); code != http.StatusForbidden {
		t.Fatalf("got %d without a valid token", code)
	}
	res, _ := http.Get(ts.URL + "/thumb?p=x")
	if res.StatusCode != http.StatusForbidden {
		t.Fatalf("thumbnail served without token: %d", res.StatusCode)
	}
}

func TestScanAndBuild(t *testing.T) {
	s, ts := newTestServer(t)
	dir := t.TempDir()
	img := image.NewRGBA(image.Rect(0, 0, 64, 36))
	for i := range img.Pix {
		img.Pix[i] = uint8(i)
	}
	img.Set(0, 0, color.RGBA{255, 0, 0, 255})
	f, _ := os.Create(filepath.Join(dir, "shot one.png"))
	_ = png.Encode(f, img)
	f.Close()
	_ = os.WriteFile(filepath.Join(dir, "shot one.txt"), []byte("Hello  Tamriel\n"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "broken.jpg"), []byte("nope"), 0o644)

	var scan struct {
		Images []struct {
			Path, Name, Caption, Error string
			Width, Height              int
		}
	}
	if code := call(t, ts, s.token, "scan", map[string]any{"folder": dir}, &scan); code != 200 {
		t.Fatalf("scan: %d", code)
	}
	if len(scan.Images) != 2 || scan.Images[1].Caption != "Hello Tamriel" || scan.Images[1].Width != 64 || scan.Images[0].Error == "" {
		t.Fatalf("unexpected scan result: %+v", scan.Images)
	}

	out := t.TempDir()
	body := map[string]any{
		"options": map[string]any{"modName": "Test Mod", "pluginName": "Custom Name", "outputDir": out,
			"screenRatio": 16.0 / 9, "mode": "fit", "maxSize": 512, "format": "bc1", "mipmaps": true, "light": true, "zip": true},
		"items": []map[string]string{{"path": scan.Images[1].Path, "caption": "Hello"}},
	}
	if code := call(t, ts, s.token, "build", body, nil); code != 200 {
		t.Fatalf("build: %d", code)
	}
	var st struct {
		Running bool
		Error   string
		Result  struct{ PluginPath, ZipPath string }
	}
	for deadline := time.Now().Add(20 * time.Second); ; {
		call(t, ts, s.token, "status", map[string]int{"since": 0}, &st)
		if !st.Running || time.Now().After(deadline) {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if st.Error != "" || filepath.Base(st.Result.PluginPath) != "Custom Name.esp" {
		t.Fatalf("build result: %+v", st)
	}
	for _, p := range []string{st.Result.PluginPath, st.Result.ZipPath,
		filepath.Join(out, "Test_Mod", "meshes", "Test_Mod", "shot_one.nif"),
		filepath.Join(out, "Test_Mod", "textures", "Test_Mod", "shot_one.dds")} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("missing %s", p)
		}
	}

	res, _ := http.Get(ts.URL + "/thumb?s=64&t=" + s.token + "&p=" + url.QueryEscape(scan.Images[1].Path))
	if res.StatusCode != 200 || res.Header.Get("Content-Type") != "image/jpeg" {
		t.Fatalf("thumbnail: %d", res.StatusCode)
	}
}
