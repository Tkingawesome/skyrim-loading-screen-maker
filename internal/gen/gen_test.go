package gen

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"math"
	"testing"
)

// ---- a small NIF reader that follows the NifTools nif.xml layout ----

type reader struct {
	b   []byte
	pos int
	t   *testing.T
}

func (r *reader) take(n int) []byte {
	if r.pos+n > len(r.b) {
		r.t.Fatalf("read past end at %d (+%d of %d)", r.pos, n, len(r.b))
	}
	v := r.b[r.pos : r.pos+n]
	r.pos += n
	return v
}
func (r *reader) u8() byte      { return r.take(1)[0] }
func (r *reader) u16() uint16   { return binary.LittleEndian.Uint16(r.take(2)) }
func (r *reader) u32() uint32   { return binary.LittleEndian.Uint32(r.take(4)) }
func (r *reader) i32() int32    { return int32(r.u32()) }
func (r *reader) u64() uint64   { return binary.LittleEndian.Uint64(r.take(8)) }
func (r *reader) f32() float64  { return float64(math.Float32frombits(r.u32())) }
func (r *reader) sized() string { return string(r.take(int(r.u32()))) }

func TestNIFStructure(t *testing.T) {
	verts := PlaneVertices(16.0/9, 16.0/9, ModeFit, DefaultFOV, Placement{})
	data := BuildNIF(verts, `textures\Mod\shot.dds`)
	r := &reader{b: data, t: t}
	if hdr := string(r.take(39)); hdr != "Gamebryo File Format, Version 20.2.0.7\n" {
		t.Fatalf("header %q", hdr)
	}
	if v, endian, uv := r.u32(), r.u8(), r.u32(); v != 0x14020007 || endian != 1 || uv != 12 {
		t.Fatal("version fields")
	}
	nBlocks := int(r.u32())
	if r.u32() != 100 {
		t.Fatal("BS version")
	}
	for i := 0; i < 3; i++ {
		r.take(int(r.u8()))
	}
	types := make([]string, r.u16())
	for i := range types {
		types[i] = r.sized()
	}
	idx := make([]int, nBlocks)
	for i := range idx {
		idx[i] = int(r.u16())
	}
	sizes := make([]int, nBlocks)
	for i := range sizes {
		sizes[i] = int(r.u32())
	}
	nStr, longest := int(r.u32()), int(r.u32())
	for i := 0; i < nStr; i++ {
		if s := r.sized(); len(s) > longest {
			t.Fatal("max string length too small")
		}
	}
	if r.u32() != 0 {
		t.Fatal("groups")
	}

	for b := 0; b < nBlocks; b++ {
		start := r.pos
		switch types[idx[b]] {
		case "BSFadeNode":
			r.take(4*4 + 4*13 + 4) // NiObjectNET, flags, transform, collision
			n := int(r.u32())
			r.take(4 * n)
			r.take(4 * int(r.u32()))
		case "BSTriShape":
			r.take(4*4 + 4*13 + 4)
			r.take(16)    // bounding sphere
			r.take(4 * 3) // skin, shader, alpha
			desc := r.u64()
			nTri, nVert := int(r.u16()), int(r.u16())
			size := int(desc&0xF) * 4
			if attrs := desc >> 44; attrs != 0xB || size != 24 || (desc>>8)&0xF != 4 || (desc>>16)&0xF != 5 {
				t.Fatalf("vertex desc %#x", desc)
			}
			if ds := int(r.u32()); ds != size*nVert+nTri*6 {
				t.Fatalf("data size %d", ds)
			}
			for v := 0; v < nVert; v++ {
				x, y, z := r.f32(), r.f32(), r.f32()
				if math.Abs(x-verts[v][0]) > 1e-3 || math.Abs(y-verts[v][1]) > 1e-3 || math.Abs(z-verts[v][2]) > 1e-3 {
					t.Fatalf("vertex %d moved", v)
				}
				r.take(size - 12)
			}
			for i := 0; i < nTri*3; i++ {
				if int(r.u16()) >= nVert {
					t.Fatal("triangle index out of range")
				}
			}
			if r.u32() != 0 {
				t.Fatal("particle data")
			}
		case "BSEffectShaderProperty":
			r.take(4 * 3) // NiObjectNET
			r.take(4 * 2) // shader flags
			r.take(4 * 4) // UV offset, scale
			if tex := r.sized(); tex != `textures\Mod\shot.dds` {
				t.Fatalf("texture %q", tex)
			}
			r.take(4)     // clamp, lighting influence, env LOD, unused
			r.take(4 * 4) // falloff
			r.take(4 * 4) // base colour
			r.take(4 * 2) // base colour scale, soft falloff depth
			r.sized()     // greyscale texture
		default:
			t.Fatalf("unexpected block %s", types[idx[b]])
		}
		if r.pos-start != sizes[b] {
			t.Fatalf("block %d (%s): read %d bytes, header says %d", b, types[idx[b]], r.pos-start, sizes[b])
		}
	}
	if r.u32() != 1 || r.i32() != 0 || r.pos != len(data) {
		t.Fatal("footer")
	}
}

func TestPlaneGeometry(t *testing.T) {
	forward, right, up := towardCamera, screenRight, screenUp
	near := func(a, b float64) bool { return math.Abs(a-b) < 1e-6 }
	for _, c := range []struct {
		screen, image float64
		mode          string
	}{{16.0 / 9, 16.0 / 9, ModeFit}, {16.0 / 9, 4.0 / 3, ModeFit}, {16.0 / 9, 21.0 / 9, ModeFit},
		{21.0 / 9, 16.0 / 9, ModeFill}, {16.0 / 10, 0.75, ModeFill}, {32.0 / 9, 1, ModeStretch}} {
		v := PlaneVertices(c.screen, c.image, c.mode, DefaultFOV, Placement{})
		centre := v[0].add(v[2]).mul(0.5)
		if centre.sub(screenCentre).length() > 1e-6 {
			t.Errorf("%+v: picture not centred on the screen", c)
		}
		w, h := v[3].sub(v[0]).length(), v[1].sub(v[0]).length()
		if !near(v[3].sub(v[0]).dot(forward), 0) || !near(v[1].sub(v[0]).dot(forward), 0) {
			t.Errorf("%+v: picture not facing the camera", c)
		}
		if v[3].sub(v[0]).dot(right) <= 0 || v[0].sub(v[1]).dot(up) <= 0 {
			t.Errorf("%+v: picture mirrored or upside down", c)
		}
		sw, sh := visibleHalfSize(c.screen, DefaultFOV)
		switch c.mode {
		case ModeFit:
			if !near(w/h, c.image) || w > 2*sw+1e-6 || h > 2*sh+1e-6 || (!near(w, 2*sw) && !near(h, 2*sh)) {
				t.Errorf("%+v: fit wrong (%.1f x %.1f, screen %.1f x %.1f)", c, w, h, 2*sw, 2*sh)
			}
		case ModeFill:
			if !near(w/h, c.image) || w < 2*sw-1e-6 || h < 2*sh-1e-6 || (!near(w, 2*sw) && !near(h, 2*sh)) {
				t.Errorf("%+v: fill wrong", c)
			}
		case ModeStretch:
			if !near(w, 2*sw) || !near(h, 2*sh) {
				t.Errorf("%+v: stretch wrong", c)
			}
		}
	}
	// in-game measurement (1920x1080, default FOV): 90.48 x 50.89 units either side of the centre
	m := PlaneVertices(16.0/9, 16.0/9, ModeStretch, DefaultFOV, Placement{})
	hw, hh := m[3].sub(m[0]).length()/2, m[1].sub(m[0]).length()/2
	if math.Abs(hw-90.48)/90.48 > 0.004 || math.Abs(hh-50.89)/50.89 > 0.004 || hw < 90.48 || hh < 50.89 {
		t.Errorf("visible area %.2f x %.2f should just cover the measured 90.48 x 50.89", hw, hh)
	}
	if screenUp[1] <= 0 {
		t.Error("the picture's top must lean back toward +Y, away from the camera")
	}
	if math.Abs(cameraPitch*180/math.Pi-7.595) > 0.01 || !near(screenUp.dot(towardCamera), 0) {
		t.Error("picture should face the camera, tilted back 7.6 degrees")
	}
	// fine-tuning: 10% bigger, moved a fifth of the screen right and a tenth up
	base := PlaneVertices(16.0/9, 16.0/9, ModeStretch, DefaultFOV, Placement{})
	moved := PlaneVertices(16.0/9, 16.0/9, ModeStretch, DefaultFOV, Placement{SizePct: 110, ShiftX: 20, ShiftY: 10})
	sw, sh := visibleHalfSize(16.0/9, DefaultFOV)
	d := moved[0].add(moved[2]).mul(0.5).sub(base[0].add(base[2]).mul(0.5))
	if !near(d.dot(right), 0.2*2*sw) || !near(d.dot(up), 0.1*2*sh) {
		t.Error("shift wrong")
	}
	if !near(moved[3].sub(moved[0]).length(), 1.1*base[3].sub(base[0]).length()) {
		t.Error("size adjustment wrong")
	}
}

func TestESPStructure(t *testing.T) {
	screens := []Screen{
		{EditorID: "Mod_0001", Mesh: `Mod\a.nif`, Caption: "Fus Ro Dah — café “quotes” 日本", Bounds: [6]int16{-1, -2, -3, 4, 5, 6}},
		{EditorID: "Mod_0002", Mesh: `Mod\b.nif`},
	}
	data, err := BuildESP(screens, PluginOptions{Author: "Tester", Light: true, Prefer: true, MainMenu: true})
	if err != nil {
		t.Fatal(err)
	}
	type rec struct {
		tag   string
		flags uint32
		id    uint32
		subs  map[string][]byte
		order []string
	}
	var recs []rec
	parse := func(b []byte) rec {
		r := rec{tag: string(b[:4]), flags: binary.LittleEndian.Uint32(b[8:]), id: binary.LittleEndian.Uint32(b[12:]), subs: map[string][]byte{}}
		if v := binary.LittleEndian.Uint16(b[20:]); v != 44 {
			t.Fatalf("form version %d", v)
		}
		body := b[24 : 24+binary.LittleEndian.Uint32(b[4:])]
		for p := 0; p < len(body); {
			tag, n := string(body[p:p+4]), int(binary.LittleEndian.Uint16(body[p+4:]))
			r.subs[tag], r.order = body[p+6:p+6+n], append(r.order, tag)
			p += 6 + n
		}
		return r
	}
	for p := 0; p < len(data); {
		if string(data[p:p+4]) == "GRUP" {
			p += 24
			continue
		}
		recs = append(recs, parse(data[p:]))
		p += 24 + int(binary.LittleEndian.Uint32(data[p+4:]))
	}
	if len(recs) != 5 || recs[0].tag != "TES4" || recs[0].flags != 0x200 {
		t.Fatalf("expected TES4 + 2 STAT + 2 LSCR, got %d records", len(recs))
	}
	lscr := recs[3]
	if lscr.tag != "LSCR" || lscr.flags != 0x400 || lscr.id != 0x01000801 {
		t.Fatalf("first LSCR: %+v", lscr)
	}
	want := []string{"EDID", "DESC", "CTDA", "NNAM", "SNAM", "RNAM", "ONAM", "XNAM"}
	if fmt.Sprint(lscr.order) != fmt.Sprint(want) {
		t.Fatalf("LSCR subrecord order %v", lscr.order)
	}
	if string(lscr.subs["DESC"]) != "Fus Ro Dah \x97 caf\xe9 \x93quotes\x94 ??\x00" {
		t.Fatalf("caption encoding %q", lscr.subs["DESC"])
	}
	if math.Float32frombits(binary.LittleEndian.Uint32(lscr.subs["SNAM"])) != 1 ||
		!bytes.Equal(lscr.subs["RNAM"], make([]byte, 6)) || !bytes.Equal(lscr.subs["XNAM"], make([]byte, 12)) {
		t.Fatal("placement should be neutral")
	}
	if c := lscr.subs["CTDA"]; len(c) != 32 || c[0] != 0xA0 || binary.LittleEndian.Uint16(c[8:]) != 77 {
		t.Fatal("expected GetRandomPercent <= 100 condition")
	}
	if binary.LittleEndian.Uint32(lscr.subs["NNAM"]) != recs[1].id {
		t.Fatal("LSCR should point at its STAT")
	}
}

func TestTestPattern(t *testing.T) {
	img := TestPattern(16.0 / 9)
	if img.Rect.Dx() != 2400 || img.Rect.Dy() != 1350 {
		t.Fatalf("size %v", img.Rect)
	}
	if c := img.RGBAAt(1200, 675); c.R != 255 || c.G != 255 {
		t.Fatal("centre cross missing")
	}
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
