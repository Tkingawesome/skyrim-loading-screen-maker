package gen

import (
	"bytes"
	"encoding/binary"
	"math"
)

// Where the loading screen shows the picture, in mesh space. The default
// Skyrim.ini [Interface] settings look at X = -50 from 80 units up and 600 out
// (fUIMistMenu_CameraLookAtX_G, CameraZ_G, CameraY_G). In game the scene is
// mirrored: the screen centre is at X = +50, screen-right is +X, and the
// camera views the picture from the -Y side, looking down atan(80 / 600) =
// 7.6 degrees. The picture faces the camera, so its top leans back toward +Y.
// The LSCR record uses neutral values (scale 1, no rotation, no offset).
//
// These were measured from an in-game screenshot of the placement test: with
// the tilt the other way, the frames showed the picture's top 15.3 degrees
// toward the camera (twice the camera's angle), centred within 1 px.
var (
	cameraPitch  = math.Atan2(80, 600)
	screenCentre = Vec3{50, 0, 0}
	screenRight  = Vec3{1, 0, 0}
	screenUp     = Vec3{0, math.Sin(cameraPitch), math.Cos(cameraPitch)}
	towardCamera = Vec3{0, -math.Cos(cameraPitch), math.Sin(cameraPitch)}
)

// viewDistance sets the visible area. Measured in game at 1920x1080 and the
// default field of view, the screen shows 90.48 x 50.89 units either side of
// the centre, facing the camera. 88.6 gives 90.66 x 51.0: 0.2% larger, so no
// black edge shows.
const viewDistance = 88.6

// DefaultFOV is the game's default fUIMistMenu_CameraFOV_G.
const DefaultFOV = 75.0

// Image fit modes.
const (
	ModeFit     = "fit"     // whole image visible, black bars
	ModeFill    = "fill"    // covers the screen, edges cropped
	ModeStretch = "stretch" // distorted to the screen
)

// Vec3 is a 3D point or direction.
type Vec3 [3]float64

func (a Vec3) add(b Vec3) Vec3    { return Vec3{a[0] + b[0], a[1] + b[1], a[2] + b[2]} }
func (a Vec3) sub(b Vec3) Vec3    { return Vec3{a[0] - b[0], a[1] - b[1], a[2] - b[2]} }
func (a Vec3) mul(s float64) Vec3 { return Vec3{a[0] * s, a[1] * s, a[2] * s} }
func (a Vec3) dot(b Vec3) float64 { return a[0]*b[0] + a[1]*b[1] + a[2]*b[2] }
func (a Vec3) length() float64    { return math.Sqrt(a.dot(a)) }
func (a Vec3) normalized() Vec3   { return a.mul(1 / a.length()) }
func (a Vec3) cross(b Vec3) Vec3 {
	return Vec3{a[1]*b[2] - a[2]*b[1], a[2]*b[0] - a[0]*b[2], a[0]*b[1] - a[1]*b[0]}
}

// Placement fine-tunes where the picture sits, for setups that differ from the
// defaults. Size is a percentage (100 = as calculated); shifts are a percentage
// of the screen's width or height (positive = right / up).
type Placement struct {
	SizePct float64 `json:"sizePct"`
	ShiftX  float64 `json:"shiftX"`
	ShiftY  float64 `json:"shiftY"`
}

func (p Placement) withDefaults() Placement {
	if p.SizePct <= 0 {
		p.SizePct = 100
	}
	return p
}

// visibleHalfSize is half the width and height of the screen, measured on the
// picture plane. The field of view is treated as the horizontal angle of a 4:3
// view that widens with wider screens (Hor+), so the visible height is fixed.
// At the default 75 degrees this gives 51.0 units (see viewDistance).
func visibleHalfSize(screenRatio, fov float64) (float64, float64) {
	halfH := viewDistance * math.Tan(fov*math.Pi/360) * 3 / 4
	return halfH * screenRatio, halfH
}

// PlaneVertices returns the corners (top-left, bottom-left, bottom-right,
// top-right) of the picture in loading-screen space.
func PlaneVertices(screenRatio, imageRatio float64, mode string, fov float64, p Placement) [4]Vec3 {
	p = p.withDefaults()
	sw, sh := visibleHalfSize(screenRatio, fov)
	w, h := sw, sh // stretch: exactly the screen
	switch mode {
	case ModeFit:
		if imageRatio > screenRatio {
			h = sw / imageRatio
		} else {
			w = sh * imageRatio
		}
	case ModeFill:
		if imageRatio > screenRatio {
			w = sh * imageRatio
		} else {
			h = sw / imageRatio
		}
	}
	w, h = w*p.SizePct/100, h*p.SizePct/100

	right, up := screenRight, screenUp
	c := screenCentre.add(right.mul(p.ShiftX / 100 * 2 * sw)).add(up.mul(p.ShiftY / 100 * 2 * sh))
	return [4]Vec3{
		c.sub(right.mul(w)).add(up.mul(h)),
		c.sub(right.mul(w)).sub(up.mul(h)),
		c.add(right.mul(w)).sub(up.mul(h)),
		c.add(right.mul(w)).add(up.mul(h)),
	}
}

// Bounds returns the rounded-out object bounds (x1, y1, z1, x2, y2, z2).
func Bounds(v [4]Vec3) [6]int16 {
	var out [6]int16
	for i := 0; i < 3; i++ {
		lo, hi := v[0][i], v[0][i]
		for _, p := range v {
			lo, hi = math.Min(lo, p[i]), math.Max(hi, p[i])
		}
		out[i], out[i+3] = int16(math.Floor(lo)), int16(math.Ceil(hi))
	}
	return out
}

type writer struct{ bytes.Buffer }

func (w *writer) u8(v uint8)    { w.WriteByte(v) }
func (w *writer) u16(v uint16)  { w.Write(binary.LittleEndian.AppendUint16(nil, v)) }
func (w *writer) u32(v uint32)  { w.Write(binary.LittleEndian.AppendUint32(nil, v)) }
func (w *writer) i32(v int32)   { w.u32(uint32(v)) }
func (w *writer) u64(v uint64)  { w.Write(binary.LittleEndian.AppendUint64(nil, v)) }
func (w *writer) i16(v int16)   { w.u16(uint16(v)) }
func (w *writer) f32(v float64) { w.u32(math.Float32bits(float32(v))) }
func (w *writer) f32s(v ...float64) {
	for _, f := range v {
		w.f32(f)
	}
}
func (w *writer) sized(s string) { b := ToCP1252(s); w.u32(uint32(len(b))); w.Write(b) }

// Field values below follow the NifTools nif.xml format description for
// Skyrim SE (NIF 20.2.0.7, user version 12, BS version 100).
const (
	avObjectFlags = 0x8000E // nif.xml default for NiAVObject flags

	// SkyrimShaderPropertyFlags1/2
	sf1ZBufferTest  = 1 << 31
	sf2ZBufferWrite = 1 << 0
	sf2NoFade       = 1 << 3
	sf2DoubleSided  = 1 << 4

	// VertexAttribute bits, stored in bits 44+ of BSVertexDesc
	vfVertex  = 1 << 0
	vfUVs     = 1 << 1
	vfNormals = 1 << 3

	clampBoth = 0 // TexClampMode CLAMP_S_CLAMP_T
)

// vertex layout for VF_Vertex|VF_UVs|VF_Normals (BSVertexDataSSE):
// position (12) + unused W (4) + half UV (4) + normal (3) + bitangent Y (1)
const vertexSize = 24

func vertexDesc() uint64 {
	const (
		uvOffset     = 16 / 4 // offsets are in 4-byte units
		normalOffset = 20 / 4
	)
	return uint64(vertexSize/4) | uvOffset<<8 | normalOffset<<16 |
		uint64(vfVertex|vfUVs|vfNormals)<<44
}

// normbyte maps -1..1 to 0..255 (nif.xml "normbyte").
func normbyte(v float64) byte {
	return byte(math.Round((math.Max(-1, math.Min(1, v)) + 1) / 2 * 255))
}

// niAVObject writes NiObjectNET + NiAVObject with an identity transform.
func (w *writer) niAVObject(nameIdx int32) {
	w.i32(nameIdx)
	w.u32(0)  // extra data
	w.i32(-1) // controller
	w.u32(avObjectFlags)
	w.f32s(0, 0, 0)                   // translation
	w.f32s(1, 0, 0, 0, 1, 0, 0, 0, 1) // rotation
	w.f32(1)                          // scale
	w.i32(-1)                         // collision
}

// BuildNIF writes a mesh with one textured, unlit, double-sided quad:
// BSFadeNode -> BSTriShape -> BSEffectShaderProperty.
func BuildNIF(v [4]Vec3, texturePath string) []byte {
	var lo, hi Vec3
	lo, hi = v[0], v[0]
	for _, p := range v {
		for i := 0; i < 3; i++ {
			lo[i], hi[i] = math.Min(lo[i], p[i]), math.Max(hi[i], p[i])
		}
	}
	center := lo.add(hi).mul(0.5)
	radius := 0.0
	for _, p := range v {
		radius = math.Max(radius, p.sub(center).length())
	}
	normal := towardCamera

	var root, shape, shader writer
	root.niAVObject(0)
	root.u32(1) // children
	root.i32(1)
	root.u32(0) // effects

	half := [4][2]uint16{{0, 0}, {0, 0x3C00}, {0x3C00, 0x3C00}, {0x3C00, 0}} // UVs as half floats 0 / 1
	shape.niAVObject(1)
	shape.f32s(center[0], center[1], center[2], radius)
	shape.i32(-1) // skin
	shape.i32(2)  // shader property
	shape.i32(-1) // alpha property: none, the picture is opaque
	shape.u64(vertexDesc())
	shape.u16(2) // triangles
	shape.u16(4) // vertices
	shape.u32(4*vertexSize + 2*6)
	for i, p := range v {
		shape.f32s(p[0], p[1], p[2])
		shape.u32(0) // unused W
		shape.u16(half[i][0])
		shape.u16(half[i][1])
		shape.Write([]byte{normbyte(normal[0]), normbyte(normal[1]), normbyte(normal[2]), normbyte(0)})
	}
	for _, t := range []uint16{0, 1, 2, 0, 2, 3} {
		shape.u16(t)
	}
	shape.u32(0) // particle data size

	shader.i32(-1) // name
	shader.u32(0)  // extra data
	shader.i32(-1) // controller
	shader.u32(sf1ZBufferTest)
	shader.u32(sf2ZBufferWrite | sf2NoFade | sf2DoubleSided)
	shader.f32s(0, 0, 1, 1) // UV offset, UV scale
	shader.sized(texturePath)
	shader.u8(clampBoth)
	shader.u8(0)               // lighting influence: unlit, shows the image's own colours
	shader.u8(0)               // env map min LOD
	shader.u8(0)               // unused
	shader.f32s(1, 1, 1, 1)    // falloff start/stop angle and opacity (falloff is off)
	shader.f32s(1, 1, 1, 1, 1) // base colour (white), base colour scale
	shader.f32(100)            // soft falloff depth (nif.xml default)
	shader.sized("")           // greyscale texture

	types := []string{"BSFadeNode", "BSTriShape", "BSEffectShaderProperty"}
	blocks := []*writer{&root, &shape, &shader}
	strs := []string{"LoadingScreen", "Picture"}

	var out writer
	out.WriteString("Gamebryo File Format, Version 20.2.0.7\n")
	out.u32(0x14020007)
	out.u8(1) // little endian
	out.u32(12)
	out.u32(uint32(len(blocks)))
	out.u32(100)                                               // BS version: Skyrim SE
	for _, s := range []string{"LoadingScreenMaker", "", ""} { // author, process script, export script
		out.u8(uint8(len(s) + 1))
		out.WriteString(s)
		out.u8(0)
	}
	out.u16(uint16(len(types)))
	for _, t := range types {
		out.sized(t)
	}
	for i := range blocks {
		out.u16(uint16(i))
	}
	for _, b := range blocks {
		out.u32(uint32(b.Len()))
	}
	longest := 0
	for _, s := range strs {
		longest = max(longest, len(s))
	}
	out.u32(uint32(len(strs)))
	out.u32(uint32(longest))
	for _, s := range strs {
		out.sized(s)
	}
	out.u32(0) // groups
	for _, b := range blocks {
		out.Write(b.Bytes())
	}
	out.u32(1) // roots
	out.i32(0)
	return out.Bytes()
}
