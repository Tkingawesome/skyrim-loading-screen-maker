package gen

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"

	"golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/math/fixed"
)

// The placement test shows a picture stretched to testScale times the
// calculated screen size. Frames drawn at 70-130% of the screen size then show
// where the real screen edges fall, so one screenshot tells how far off the
// calculation is.
const testScale = 1.3

var testFrames = []struct {
	pct int
	col color.RGBA
}{
	{70, color.RGBA{120, 120, 255, 255}},
	{80, color.RGBA{80, 165, 255, 255}},
	{90, color.RGBA{70, 210, 190, 255}},
	{100, color.RGBA{255, 255, 255, 255}},
	{110, color.RGBA{240, 195, 65, 255}},
	{120, color.RGBA{255, 140, 60, 255}},
	{130, color.RGBA{255, 80, 110, 255}},
}

// TestPattern draws the placement test picture for a screen aspect ratio.
func TestPattern(screenRatio float64) *image.RGBA {
	const w = 2400
	h := int(float64(w)/screenRatio + 0.5)
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.RGBA{18, 20, 24, 255}), image.Point{}, draw.Src)
	cx, cy := w/2, h/2
	unitX, unitY := float64(w)/2/(testScale*100), float64(h)/2/(testScale*100) // pixels per 1% of half-screen

	grid := color.RGBA{40, 45, 52, 255}
	for p := -130; p <= 130; p += 10 {
		vline(img, cx+int(float64(p)*unitX), 0, h, 1, grid)
		hline(img, 0, w, cy+int(float64(p)*unitY), 1, grid)
	}
	for _, f := range testFrames {
		x0, x1 := cx-int(float64(f.pct)*unitX), cx+int(float64(f.pct)*unitX)
		y0, y1 := cy-int(float64(f.pct)*unitY), cy+int(float64(f.pct)*unitY)
		t := 4
		if f.pct == 100 {
			t = 8
		}
		x0, x1, y0, y1 = clamp(x0, 0, w-t), clamp(x1, t, w), clamp(y0, 0, h-t), clamp(y1, t, h)
		hline(img, x0, x1, y0, t, f.col)
		hline(img, x0, x1, y1-t, t, f.col)
		vline(img, x0, y0, y1, t, f.col)
		vline(img, x1-t, y0, y1, t, f.col)
		label := fmt.Sprintf("%d%%", f.pct)
		drawText(img, label, cx+w/5, y0+30, 3, f.col)
		drawText(img, label, cx-w/5, y1-30, 3, f.col)
		drawText(img, label, x0+60, cy+h/6, 3, f.col)
		drawText(img, label, x1-60, cy-h/6, 3, f.col)
	}
	white := color.RGBA{255, 255, 255, 255}
	hline(img, cx-80, cx+80, cy-2, 4, white)
	vline(img, cx-2, cy-80, cy+80, 4, white)
	drawText(img, "TOP", cx, cy-int(45*unitY), 4, white)
	drawText(img, "BOTTOM", cx, cy+int(45*unitY), 4, white)
	drawText(img, "LEFT", cx-int(45*unitX), cy, 4, white)
	drawText(img, "RIGHT", cx+int(45*unitX), cy, 4, white)
	drawText(img, "PLACEMENT TEST", cx, cy-130, 5, white)
	drawText(img, "Which frame lines up with each screen edge?", cx, cy+120, 3, white)
	return img
}

func clamp(v, lo, hi int) int { return max(lo, min(hi, v)) }

func hline(img *image.RGBA, x0, x1, y, t int, c color.RGBA) {
	draw.Draw(img, image.Rect(x0, y, x1, y+t), image.NewUniform(c), image.Point{}, draw.Src)
}

func vline(img *image.RGBA, x, y0, y1, t int, c color.RGBA) {
	draw.Draw(img, image.Rect(x, y0, x+t, y1), image.NewUniform(c), image.Point{}, draw.Src)
}

// drawText draws text centred on (cx, cy), scaled up from a small bitmap font.
func drawText(dst *image.RGBA, s string, cx, cy, scale int, c color.RGBA) {
	face := basicfont.Face7x13
	d := font.Drawer{Face: face}
	tw := d.MeasureString(s).Ceil()
	small := image.NewRGBA(image.Rect(0, 0, tw, 13))
	d = font.Drawer{Dst: small, Src: image.NewUniform(c), Face: face, Dot: fixed.P(0, 10)}
	d.DrawString(s)
	r := image.Rect(cx-tw*scale/2, cy-13*scale/2, cx+tw*scale/2, cy+13*scale/2)
	draw.NearestNeighbor.Scale(dst, r, small, small.Bounds(), draw.Over, nil)
}

// BuildPlacementTest builds a one-screen mod showing the test pattern with the
// current screen and placement settings.
func BuildPlacementTest(ctx context.Context, o Options, log func(string), progress func(int, int)) (*Result, error) {
	o.Defaults()
	tmp, err := os.MkdirTemp("", "loadscreen-test")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	path := filepath.Join(tmp, "PlacementTest.png")
	f, err := os.Create(path)
	if err != nil {
		return nil, err
	}
	if err := png.Encode(f, TestPattern(o.ScreenRatio)); err != nil {
		f.Close()
		return nil, err
	}
	f.Close()

	o.ModName, o.PluginName = "LoadingScreenPlacementTest", ""
	o.Mode, o.Format, o.MaxSize, o.Mipmaps = ModeStretch, FormatBC1, 2048, true
	o.Prefer, o.MainMenu, o.Light = true, true, true // the test screen replaces all others
	o.Placement.SizePct *= testScale
	item := Item{Path: path, Caption: "Placement test. Note which frame lines up with each screen edge, " +
		"and whether the cross is in the middle of the screen."}
	return Build(ctx, o, []Item{item}, log, progress)
}
