package gen

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"testing"
)

// The reference files in testdata were written by the original prototype,
// whose mesh output is byte-identical to a mesh known to work in game.
func nifBody(b []byte) []byte { return b[bytes.Index(b, []byte("BSFadeNode"))-4:] }

func TestNIFMatchesReference(t *testing.T) {
	var cases []struct {
		Screen, Image, Fov float64
		Mode               string
	}
	raw, _ := os.ReadFile("testdata/nif_cases.json")
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	for i, c := range cases {
		want, _ := os.ReadFile(filepath.Join("testdata", "ref_"+string(rune('0'+i))+".nif"))
		got := BuildNIF(PlaneVertices(c.Screen, c.Image, c.Mode, c.Fov), `textures\Mod\café shot.dds`)
		if !bytes.Equal(nifBody(got), nifBody(want)) {
			t.Errorf("case %d (%+v): mesh differs from reference", i, c)
		}
	}
}

func TestESPMatchesReference(t *testing.T) {
	screens := []Screen{
		{EditorID: "Mod_0001", Mesh: `Mod\a.nif`, Caption: "Fus Ro Dah — café “quotes” 日本", Bounds: [6]int16{-43, -25, 0, 48, 26, 8}},
		{EditorID: "Mod_0002", Mesh: `Mod\b.nif`, Caption: "", Bounds: [6]int16{-1, -2, -3, 4, 5, 6}},
	}
	check := func(name string, s []Screen, o PluginOptions) {
		want, _ := os.ReadFile("testdata/" + name)
		got, err := BuildESP(s, o)
		if err != nil || !bytes.Equal(got, want) {
			t.Errorf("%s differs from reference (err %v)", name, err)
		}
	}
	check("ref.esp", screens, PluginOptions{Author: "Tester", Description: "2 loading screens", Light: true, Prefer: true, MainMenu: true})
	check("ref_plain.esp", screens[:1], PluginOptions{Author: "Tester"})
}

func TestPluginFileName(t *testing.T) {
	for in, want := range map[string]string{
		"": "Mod.esp", "My Screens": "My Screens.esp", "x.esp": "x.esp", "x.ESL": "x.ESL",
		"a/b:c?.esp": "abc.esp", ".esp": "Mod.esp", "name.txt": "name.txt.esp", " spaced . ": "spaced.esp",
	} {
		if got := PluginFileName(in, "Mod"); got != want {
			t.Errorf("PluginFileName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestBC1RoundTrip(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 37, 21)) // odd size exercises edge padding
	for y := 0; y < 21; y++ {
		for x := 0; x < 37; x++ {
			img.Set(x, y, color.RGBA{uint8(x * 6), uint8(y * 12), uint8((x + y) * 4), 255})
		}
	}
	data := EncodeBC1(img)
	if len(data) != 10*6*8 {
		t.Fatalf("got %d bytes", len(data))
	}
	dds, w, h := MakeDDS(img, 2048, FormatBC1, true)
	if w != 32 || h != 16 || string(dds[:4]) != "DDS " {
		t.Fatalf("bad texture %dx%d", w, h)
	}
}

func TestOrientation(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 3, 2))
	src.Set(0, 0, color.RGBA{255, 0, 0, 255})
	r := orient(src, 6) // rotate 90° clockwise: top-left goes to top-right
	if r.Rect.Dx() != 2 || r.Rect.Dy() != 3 || r.RGBAAt(1, 0).R != 255 {
		t.Fatal("orientation 6 wrong")
	}
	r = orient(src, 8) // 90° counter-clockwise: top-left goes to bottom-left
	if r.RGBAAt(0, 2).R != 255 {
		t.Fatal("orientation 8 wrong")
	}
}

// decodeBC1 is a reference decoder used to measure encoder quality.
func decodeBC1(data []byte, w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	bw := (w + 3) / 4
	for b := 0; b*8 < len(data); b++ {
		o := b * 8
		c0 := uint16(data[o]) | uint16(data[o+1])<<8
		c1 := uint16(data[o+2]) | uint16(data[o+3])<<8
		bits := uint32(data[o+4]) | uint32(data[o+5])<<8 | uint32(data[o+6])<<16 | uint32(data[o+7])<<24
		exp := func(c uint16) [3]int {
			r, g, b := int(c>>11), int(c>>5&63), int(c&31)
			return [3]int{r<<3 | r>>2, g<<2 | g>>4, b<<3 | b>>2}
		}
		p0, p1 := exp(c0), exp(c1)
		var pal [4][3]int
		pal[0], pal[1] = p0, p1
		for c := 0; c < 3; c++ {
			pal[2][c] = (2*p0[c] + p1[c]) / 3
			pal[3][c] = (p0[c] + 2*p1[c]) / 3
		}
		for i := 0; i < 16; i++ {
			x, y := (b%bw)*4+i%4, (b/bw)*4+i/4
			if x < w && y < h {
				p := pal[bits>>(2*i)&3]
				img.SetRGBA(x, y, color.RGBA{uint8(p[0]), uint8(p[1]), uint8(p[2]), 255})
			}
		}
	}
	return img
}

// hard_blocks.png holds blocks where every pixel maps to one palette entry;
// a too-small determinant threshold once turned them into garbage.
func TestBC1Quality(t *testing.T) {
	img, err := LoadImage("testdata/hard_blocks.png")
	if err != nil {
		t.Fatal(err)
	}
	w, h := img.Rect.Dx(), img.Rect.Dy()
	dec := decodeBC1(EncodeBC1(img), w, h)
	var se float64
	for i := range img.Pix {
		if i%4 != 3 {
			d := float64(img.Pix[i]) - float64(dec.Pix[i])
			se += d * d
		}
	}
	mse := se / float64(w*h*3)
	if psnr := 10 * math.Log10(255*255/mse); psnr < 38 {
		t.Fatalf("BC1 quality too low: %.1f dB", psnr)
	}
}
