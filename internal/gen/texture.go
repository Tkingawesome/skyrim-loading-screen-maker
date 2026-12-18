package gen

import (
	"encoding/binary"
	"image"
	"math"
	"runtime"
	"sync"

	"golang.org/x/image/draw"
)

// Texture formats.
const (
	FormatBC1  = "bc1"  // DXT1, 4 bits per pixel
	FormatRGBA = "rgba" // uncompressed B8G8R8A8
)

// pow2Round returns the power of two nearest to x (in log space), at least 4.
func pow2Round(x float64) int {
	if x < 1 {
		x = 1
	}
	e := math.RoundToEven(math.Log2(x))
	if e < 2 {
		e = 2
	}
	return 1 << int(e)
}

// TextureSize picks power-of-two texture dimensions for an image. The texture
// is stretched to these dimensions; the mesh restores the real aspect ratio.
func TextureSize(w, h, maxSize int) (int, int) {
	scale := math.Min(1, float64(maxSize)/float64(max(w, h)))
	tw := min(maxSize, pow2Round(float64(w)*scale))
	th := min(maxSize, pow2Round(float64(h)*scale))
	return tw, th
}

// MakeDDS converts an opaque image into a DDS file. It returns the file bytes
// and the texture dimensions.
func MakeDDS(img image.Image, maxSize int, format string, mipmaps bool) ([]byte, int, int) {
	b := img.Bounds()
	tw, th := TextureSize(b.Dx(), b.Dy(), maxSize)
	levels := 1
	if mipmaps {
		levels = int(math.Log2(float64(max(tw, th)))) + 1
	}

	cur := image.NewRGBA(image.Rect(0, 0, tw, th))
	draw.CatmullRom.Scale(cur, cur.Bounds(), img, b, draw.Src, nil)

	var data []byte
	topSize := 0
	for lv := 0; lv < levels; lv++ {
		if lv > 0 {
			next := image.NewRGBA(image.Rect(0, 0, max(1, tw>>lv), max(1, th>>lv)))
			draw.BiLinear.Scale(next, next.Bounds(), cur, cur.Bounds(), draw.Src, nil)
			cur = next
		}
		var level []byte
		if format == FormatRGBA {
			level = encodeBGRA(cur)
		} else {
			level = EncodeBC1(cur)
		}
		if lv == 0 {
			topSize = len(level)
			if format == FormatRGBA {
				topSize = tw * 4 // pitch
			}
		}
		data = append(data, level...)
	}
	return append(ddsHeader(tw, th, levels, format, topSize), data...), tw, th
}

func ddsHeader(w, h, mips int, format string, topSize int) []byte {
	const (
		ddsdCaps, ddsdHeight, ddsdWidth, ddsdPitch = 0x1, 0x2, 0x4, 0x8
		ddsdPixelFormat, ddsdMipCount, ddsdLinear  = 0x1000, 0x20000, 0x80000
	)
	flags := uint32(ddsdCaps | ddsdHeight | ddsdWidth | ddsdPixelFormat)
	if mips > 1 {
		flags |= ddsdMipCount
	}
	caps := uint32(0x1000) // DDSCAPS_TEXTURE
	if mips > 1 {
		caps |= 0x8 | 0x400000 // COMPLEX | MIPMAP
	}
	h32 := []uint32{124, 0, uint32(h), uint32(w), uint32(topSize), 0, uint32(mips)}
	pf := make([]byte, 32)
	if format == FormatRGBA {
		flags |= ddsdPitch
		binary.LittleEndian.PutUint32(pf[0:], 32)
		binary.LittleEndian.PutUint32(pf[4:], 0x41) // RGB | ALPHAPIXELS
		binary.LittleEndian.PutUint32(pf[12:], 32)
		binary.LittleEndian.PutUint32(pf[16:], 0x00FF0000)
		binary.LittleEndian.PutUint32(pf[20:], 0x0000FF00)
		binary.LittleEndian.PutUint32(pf[24:], 0x000000FF)
		binary.LittleEndian.PutUint32(pf[28:], 0xFF000000)
	} else {
		flags |= ddsdLinear
		binary.LittleEndian.PutUint32(pf[0:], 32)
		binary.LittleEndian.PutUint32(pf[4:], 0x4) // FOURCC
		copy(pf[8:], "DXT1")
	}
	h32[1] = flags

	out := make([]byte, 0, 128)
	out = append(out, "DDS "...)
	for _, v := range h32 {
		out = binary.LittleEndian.AppendUint32(out, v)
	}
	out = append(out, make([]byte, 44)...) // reserved1
	out = append(out, pf...)
	for _, v := range []uint32{caps, 0, 0, 0, 0} {
		out = binary.LittleEndian.AppendUint32(out, v)
	}
	return out
}

func encodeBGRA(img *image.RGBA) []byte {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	out := make([]byte, w*h*4)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			s := img.PixOffset(x+img.Rect.Min.X, y+img.Rect.Min.Y)
			d := (y*w + x) * 4
			out[d], out[d+1], out[d+2], out[d+3] = img.Pix[s+2], img.Pix[s+1], img.Pix[s], 255
		}
	}
	return out
}

// EncodeBC1 compresses an opaque image to BC1 (DXT1) blocks. Edges are padded
// by repeating the last row/column.
func EncodeBC1(img *image.RGBA) []byte {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	bw, bh := (w+3)/4, (h+3)/4
	out := make([]byte, bw*bh*8)

	rows := make(chan int, bh)
	for by := 0; by < bh; by++ {
		rows <- by
	}
	close(rows)
	var wg sync.WaitGroup
	for t := 0; t < runtime.NumCPU(); t++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var px [16][3]float32
			for by := range rows {
				for bx := 0; bx < bw; bx++ {
					for y := 0; y < 4; y++ {
						sy := min(by*4+y, h-1)
						for x := 0; x < 4; x++ {
							sx := min(bx*4+x, w-1)
							o := img.PixOffset(sx+img.Rect.Min.X, sy+img.Rect.Min.Y)
							px[y*4+x] = [3]float32{float32(img.Pix[o]), float32(img.Pix[o+1]), float32(img.Pix[o+2])}
						}
					}
					c0, c1, bits := encodeBlock(&px)
					o := (by*bw + bx) * 8
					binary.LittleEndian.PutUint16(out[o:], c0)
					binary.LittleEndian.PutUint16(out[o+2:], c1)
					binary.LittleEndian.PutUint32(out[o+4:], bits)
				}
			}
		}()
	}
	wg.Wait()
	return out
}

func clamp255(v float32) float32 {
	return float32(math.Max(0, math.Min(255, float64(v))))
}

// quantize565 packs a colour to RGB565 and returns the colour the GPU decodes.
func quantize565(c [3]float32) (uint16, [3]float32) {
	q := func(v float32, maxv float64) uint16 {
		return uint16(math.Max(0, math.Min(maxv, math.RoundToEven(float64(v)*maxv/255))))
	}
	r, g, b := q(c[0], 31), q(c[1], 63), q(c[2], 31)
	dec := [3]float32{float32(r<<3 | r>>2), float32(g<<2 | g>>4), float32(b<<3 | b>>2)}
	return r<<11 | g<<5 | b, dec
}

func palette(d0, d1 [3]float32) [4][3]float32 {
	var p [4][3]float32
	for c := 0; c < 3; c++ {
		p[0][c] = d0[c]
		p[1][c] = d1[c]
		p[2][c] = (2*d0[c] + d1[c]) / 3
		p[3][c] = (d0[c] + 2*d1[c]) / 3
	}
	return p
}

func bestIndices(px *[16][3]float32, pal *[4][3]float32) [16]uint8 {
	var idx [16]uint8
	for i := 0; i < 16; i++ {
		best := float32(math.MaxFloat32)
		for k := 0; k < 4; k++ {
			var d float32
			for c := 0; c < 3; c++ {
				t := px[i][c] - pal[k][c]
				d += t * t
			}
			if d < best {
				best, idx[i] = d, uint8(k)
			}
		}
	}
	return idx
}

// encodeBlock: principal-axis endpoints, one least-squares refinement, 4-colour mode.
func encodeBlock(px *[16][3]float32) (uint16, uint16, uint32) {
	var mean [3]float32
	for i := 0; i < 16; i++ {
		for c := 0; c < 3; c++ {
			mean[c] += px[i][c]
		}
	}
	for c := range mean {
		mean[c] /= 16
	}
	var cen [16][3]float32
	var cov [3][3]float32
	for i := 0; i < 16; i++ {
		for c := 0; c < 3; c++ {
			cen[i][c] = px[i][c] - mean[c]
		}
		for a := 0; a < 3; a++ {
			for b := 0; b < 3; b++ {
				cov[a][b] += cen[i][a] * cen[i][b]
			}
		}
	}
	axis := [3]float32{0.577, 0.577, 0.577}
	for it := 0; it < 6; it++ {
		var n [3]float32
		for a := 0; a < 3; a++ {
			for b := 0; b < 3; b++ {
				n[a] += cov[a][b] * axis[b]
			}
		}
		norm := float32(math.Sqrt(float64(n[0]*n[0] + n[1]*n[1] + n[2]*n[2])))
		for a := 0; a < 3; a++ {
			axis[a] = n[a] / (norm + 1e-9)
		}
	}
	if math.Sqrt(float64(axis[0]*axis[0]+axis[1]*axis[1]+axis[2]*axis[2])) < 0.5 {
		axis = [3]float32{0.577, 0.577, 0.577}
	}
	tmin, tmax := float32(math.MaxFloat32), float32(-math.MaxFloat32)
	for i := 0; i < 16; i++ {
		t := cen[i][0]*axis[0] + cen[i][1]*axis[1] + cen[i][2]*axis[2]
		tmin, tmax = min(tmin, t), max(tmax, t)
	}
	var e0, e1 [3]float32
	for c := 0; c < 3; c++ {
		e0[c] = mean[c] + axis[c]*tmax
		e1[c] = mean[c] + axis[c]*tmin
		inset := (e0[c] - e1[c]) / 16
		e0[c], e1[c] = clamp255(e0[c]-inset), clamp255(e1[c]+inset)
	}

	// least-squares refinement of the endpoints for the chosen indices
	_, d0 := quantize565(e0)
	_, d1 := quantize565(e1)
	pal := palette(d0, d1)
	idx := bestIndices(px, &pal)
	weights := [4]float32{1, 0, 2.0 / 3, 1.0 / 3}
	var aa, bb, ab float32
	var ax, bx [3]float32
	for i := 0; i < 16; i++ {
		a := weights[idx[i]]
		b := 1 - a
		aa += a * a
		bb += b * b
		ab += a * b
		for c := 0; c < 3; c++ {
			ax[c] += a * px[i][c]
			bx[c] += b * px[i][c]
		}
	}
	if det := aa*bb - ab*ab; det > 1e-3 { // degenerate when every pixel uses one palette entry
		for c := 0; c < 3; c++ {
			e0[c] = clamp255((bb*ax[c] - ab*bx[c]) / det)
			e1[c] = clamp255((aa*bx[c] - ab*ax[c]) / det)
		}
	}

	c0, d0 := quantize565(e0)
	c1, d1 := quantize565(e1)
	if c0 < c1 { // 4-colour mode needs c0 > c1
		c0, c1, d0, d1 = c1, c0, d1, d0
	}
	if c0 == c1 { // would be 3-colour mode: use index 0 everywhere
		return c0, c1, 0
	}
	pal = palette(d0, d1)
	idx = bestIndices(px, &pal)
	var bits uint32
	for i := 0; i < 16; i++ {
		bits |= uint32(idx[i]) << (2 * i)
	}
	return c0, c1, bits
}
