package gen

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"os"
	"path/filepath"
	"strings"

	_ "image/gif" // registered decoders
	_ "image/png"

	_ "golang.org/x/image/bmp"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/tiff"
	_ "golang.org/x/image/webp"
)

// ImageExts are the file types the tool reads.
var ImageExts = map[string]bool{
	".png": true, ".jpg": true, ".jpeg": true, ".bmp": true, ".webp": true,
	".tga": true, ".tif": true, ".tiff": true, ".gif": true,
}

// IsImage reports whether a path has a supported image extension.
func IsImage(path string) bool { return ImageExts[strings.ToLower(filepath.Ext(path))] }

// LoadImage decodes an image, applies its EXIF rotation and flattens any
// transparency onto black.
func LoadImage(path string) (*image.RGBA, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var src image.Image
	if strings.EqualFold(filepath.Ext(path), ".tga") {
		src, err = decodeTGA(bytes.NewReader(data))
	} else {
		src, _, err = image.Decode(bytes.NewReader(data))
	}
	if err != nil {
		return nil, friendlyDecodeErr(err)
	}
	b := src.Bounds()
	flat := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(flat, flat.Bounds(), image.NewUniform(color.Black), image.Point{}, draw.Src)
	draw.Draw(flat, flat.Bounds(), src, b.Min, draw.Over)
	return orient(flat, jpegOrientation(data)), nil
}

// ImageSize returns the displayed size of an image without decoding all of it.
func ImageSize(path string) (int, int, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, 0, err
	}
	defer f.Close()
	head := make([]byte, 256*1024)
	n, _ := io.ReadFull(f, head)
	head = head[:n]
	var cfg image.Config
	if strings.EqualFold(filepath.Ext(path), ".tga") {
		cfg, err = decodeTGAConfig(bytes.NewReader(head))
	} else {
		if _, err = f.Seek(0, io.SeekStart); err != nil {
			return 0, 0, err
		}
		cfg, _, err = image.DecodeConfig(bufio.NewReader(f))
	}
	if err != nil {
		return 0, 0, friendlyDecodeErr(err)
	}
	if o := jpegOrientation(head); o >= 5 {
		return cfg.Height, cfg.Width, nil
	}
	return cfg.Width, cfg.Height, nil
}

func friendlyDecodeErr(err error) error {
	if errors.Is(err, image.ErrFormat) {
		return errors.New("not a supported image")
	}
	return err
}

// Thumbnail returns a JPEG no larger than maxSide on its long edge.
func Thumbnail(path string, maxSide int) ([]byte, error) {
	img, err := LoadImage(path)
	if err != nil {
		return nil, err
	}
	w, h := img.Rect.Dx(), img.Rect.Dy()
	if s := float64(maxSide) / float64(max(w, h)); s < 1 {
		tw, th := max(1, int(float64(w)*s+0.5)), max(1, int(float64(h)*s+0.5))
		small := image.NewRGBA(image.Rect(0, 0, tw, th))
		draw.BiLinear.Scale(small, small.Bounds(), img, img.Bounds(), draw.Src, nil)
		img = small
	}
	var buf bytes.Buffer
	err = jpeg.Encode(&buf, img, &jpeg.Options{Quality: 88})
	return buf.Bytes(), err
}

// jpegOrientation reads the EXIF orientation tag (1-8) of a JPEG, or 1.
func jpegOrientation(d []byte) int {
	if len(d) < 4 || d[0] != 0xFF || d[1] != 0xD8 {
		return 1
	}
	p := 2
	for p+4 <= len(d) {
		if d[p] != 0xFF {
			return 1
		}
		marker := d[p+1]
		if marker == 0xD9 || marker == 0xDA { // end / start of scan
			return 1
		}
		size := int(binary.BigEndian.Uint16(d[p+2:]))
		seg := d[p+4 : min(len(d), p+2+size)]
		if marker == 0xE1 && len(seg) > 14 && string(seg[:6]) == "Exif\x00\x00" {
			return exifOrientation(seg[6:])
		}
		p += 2 + size
	}
	return 1
}

func exifOrientation(t []byte) int {
	var bo binary.ByteOrder
	switch string(t[:2]) {
	case "II":
		bo = binary.LittleEndian
	case "MM":
		bo = binary.BigEndian
	default:
		return 1
	}
	ifd := int(bo.Uint32(t[4:]))
	if ifd+2 > len(t) {
		return 1
	}
	n := int(bo.Uint16(t[ifd:]))
	for i := 0; i < n; i++ {
		e := ifd + 2 + i*12
		if e+12 > len(t) {
			return 1
		}
		if bo.Uint16(t[e:]) == 0x0112 {
			if v := int(bo.Uint16(t[e+8:])); v >= 1 && v <= 8 {
				return v
			}
			return 1
		}
	}
	return 1
}

// orient applies an EXIF orientation so the image displays upright.
func orient(src *image.RGBA, o int) *image.RGBA {
	if o <= 1 || o > 8 {
		return src
	}
	w, h := src.Rect.Dx(), src.Rect.Dy()
	dw, dh := w, h
	if o >= 5 {
		dw, dh = h, w
	}
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	for y := 0; y < dh; y++ {
		for x := 0; x < dw; x++ {
			var sx, sy int
			switch o {
			case 2:
				sx, sy = w-1-x, y
			case 3:
				sx, sy = w-1-x, h-1-y
			case 4:
				sx, sy = x, h-1-y
			case 5:
				sx, sy = y, x
			case 6:
				sx, sy = y, h-1-x
			case 7:
				sx, sy = w-1-y, h-1-x
			case 8:
				sx, sy = w-1-y, x
			}
			copy(dst.Pix[dst.PixOffset(x, y):][:4], src.Pix[src.PixOffset(sx, sy):][:4])
		}
	}
	return dst
}

// ---- minimal TGA reader: true-colour and greyscale, raw or RLE ----

type tgaHeader struct {
	idLen, cmapType, imgType byte
	cmapLen                  uint16
	cmapDepth                byte
	width, height            int
	depth, descriptor        byte
}

func readTGAHeader(r io.Reader) (tgaHeader, error) {
	var b [18]byte
	if _, err := io.ReadFull(r, b[:]); err != nil {
		return tgaHeader{}, err
	}
	h := tgaHeader{idLen: b[0], cmapType: b[1], imgType: b[2],
		cmapLen: binary.LittleEndian.Uint16(b[5:]), cmapDepth: b[7],
		width: int(binary.LittleEndian.Uint16(b[12:])), height: int(binary.LittleEndian.Uint16(b[14:])),
		depth: b[16], descriptor: b[17]}
	ok := (h.imgType == 2 || h.imgType == 10) && (h.depth == 24 || h.depth == 32) ||
		(h.imgType == 3 || h.imgType == 11) && h.depth == 8
	if !ok || h.cmapType != 0 || h.width == 0 || h.height == 0 {
		return h, errors.New("unsupported TGA type (use 24/32-bit colour or 8-bit grey)")
	}
	return h, nil
}

func decodeTGAConfig(r io.Reader) (image.Config, error) {
	h, err := readTGAHeader(r)
	if err != nil {
		return image.Config{}, err
	}
	return image.Config{ColorModel: color.NRGBAModel, Width: h.width, Height: h.height}, nil
}

func decodeTGA(r io.Reader) (image.Image, error) {
	br := bufio.NewReader(r)
	h, err := readTGAHeader(br)
	if err != nil {
		return nil, err
	}
	if _, err := br.Discard(int(h.idLen)); err != nil {
		return nil, err
	}
	bpp := int(h.depth) / 8
	n := h.width * h.height
	raw := make([]byte, n*bpp)
	if h.imgType >= 9 { // RLE
		for i := 0; i < n; {
			c, err := br.ReadByte()
			if err != nil {
				return nil, err
			}
			count := int(c&0x7F) + 1
			if i+count > n {
				return nil, errors.New("corrupt TGA")
			}
			if c&0x80 != 0 {
				px := make([]byte, bpp)
				if _, err := io.ReadFull(br, px); err != nil {
					return nil, err
				}
				for k := 0; k < count; k++ {
					copy(raw[(i+k)*bpp:], px)
				}
			} else if _, err := io.ReadFull(br, raw[i*bpp:(i+count)*bpp]); err != nil {
				return nil, err
			}
			i += count
		}
	} else if _, err := io.ReadFull(br, raw); err != nil {
		return nil, err
	}
	img := image.NewNRGBA(image.Rect(0, 0, h.width, h.height))
	topDown := h.descriptor&0x20 != 0
	for y := 0; y < h.height; y++ {
		sy := y
		if !topDown {
			sy = h.height - 1 - y
		}
		for x := 0; x < h.width; x++ {
			s := (sy*h.width + x) * bpp
			d := img.PixOffset(x, y)
			if bpp == 1 {
				img.Pix[d], img.Pix[d+1], img.Pix[d+2], img.Pix[d+3] = raw[s], raw[s], raw[s], 255
				continue
			}
			img.Pix[d], img.Pix[d+1], img.Pix[d+2] = raw[s+2], raw[s+1], raw[s]
			img.Pix[d+3] = 255
			if bpp == 4 && h.descriptor&0x0F != 0 {
				img.Pix[d+3] = raw[s+3]
			}
		}
	}
	return img, nil
}
