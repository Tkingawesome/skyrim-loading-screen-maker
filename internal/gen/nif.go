package gen

import (
	"bytes"
	"encoding/binary"
	"math"
)

// In-game calibration of the picture plane and LSCR placement. These values
// come from Jampi0n's Easy Loading Screen Generator (GPL-3.0), which found
// them by testing in game; this file writes the mesh itself.
const (
	refHalfWidth  = 44.8 // half width of a plane that fills a 1.6 (16:10) screen
	refHalfHeight = 27.7
	refOffsetX    = 2.5
	refRatio      = 1.6
)

// Image fit modes.
const (
	ModeFit     = "fit"     // whole image visible, black bars
	ModeFill    = "fill"    // covers the screen, edges cropped
	ModeStretch = "stretch" // distorted to the screen
)

// Vec3 is a 3D point.
type Vec3 [3]float64

// PlaneVertices returns the corners (top-left, bottom-left, bottom-right,
// top-right) of the picture plane in loading-screen space.
func PlaneVertices(screenRatio, imageRatio float64, mode string, fov float64) [4]Vec3 {
	w, h := 1.0, refRatio/screenRatio // this size fills the whole screen
	switch mode {
	case ModeFit:
		if screenRatio > imageRatio {
			w *= imageRatio / screenRatio
		} else if screenRatio < imageRatio {
			h *= screenRatio / imageRatio
		}
	case ModeFill:
		if screenRatio > imageRatio {
			h *= screenRatio / imageRatio
		} else if screenRatio < imageRatio {
			w *= imageRatio / screenRatio
		}
	}
	yOff := 0.622 - 0.108*screenRatio
	if mode == ModeFit && imageRatio > screenRatio {
		yOff = 0.37
	}
	k := (fov - 3) / 72 // fUIMistMenu_CameraFOV_G, 75 by default
	w, h = w*k, h*k
	x0, x1 := refOffsetX-refHalfWidth*w, refOffsetX+refHalfWidth*w
	yt, yb, zb := yOff+refHalfHeight*h, yOff-refHalfHeight*h, 8.0*h
	return [4]Vec3{{x0, yt, 0}, {x0, yb, zb}, {x1, yb, zb}, {x1, yt, 0}}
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

// niAVObject writes NiObjectNET + NiAVObject with an identity transform.
func (w *writer) niAVObject(nameIdx int32, flags uint32) {
	w.i32(nameIdx)
	w.u32(0)  // extra data
	w.i32(-1) // controller
	w.u32(flags)
	w.f32s(0, 0, 0, 1, 0, 0, 0, 1, 0, 0, 0, 1, 1)
	w.i32(-1) // collision
}

// BuildNIF writes a Skyrim SE mesh (20.2.0.7, user version 12, BS version 100):
// a BSFadeNode with one textured BSTriShape quad.
func BuildNIF(v [4]Vec3, texturePath string) []byte {
	var lo, hi Vec3
	lo, hi = v[0], v[0]
	for _, p := range v {
		for i := 0; i < 3; i++ {
			lo[i], hi[i] = math.Min(lo[i], p[i]), math.Max(hi[i], p[i])
		}
	}
	c := Vec3{(lo[0] + hi[0]) / 2, (lo[1] + hi[1]) / 2, (lo[2] + hi[2]) / 2}
	r := 0.0
	for _, p := range v {
		r = math.Max(r, math.Sqrt((p[0]-c[0])*(p[0]-c[0])+(p[1]-c[1])*(p[1]-c[1])+(p[2]-c[2])*(p[2]-c[2])))
	}
	return buildNIF(v, texturePath, [4]float64{c[0], c[1], c[2], r})
}

func buildNIF(v [4]Vec3, texturePath string, bound [4]float64) []byte {
	var root, shape, shader, texset, alpha writer

	root.niAVObject(0, 0x0008000E)
	root.u32(1) // children
	root.i32(1)
	root.u32(0) // effects

	uvs := [4][2]uint16{{0, 0}, {0, 0x3C00}, {0x3C00, 0x3C00}, {0x3C00, 0}} // half floats 0 / 1
	shape.niAVObject(1, 0x0000000E)
	shape.f32s(bound[:]...)
	shape.i32(-1)                 // skin
	shape.i32(2)                  // shader property
	shape.i32(4)                  // alpha property
	shape.u64(0x0001B00000650407) // VERTEX|UV|NORMAL|TANGENT, 28-byte vertices
	shape.u16(2)                  // triangles
	shape.u16(4)                  // vertices
	shape.u32(4*28 + 2*6)
	for i, p := range v {
		shape.f32s(p[0], p[1], p[2], 1.0) // position, bitangent X
		shape.u16(uvs[i][0])
		shape.u16(uvs[i][1])
		shape.Write([]byte{0x80, 0x80, 0xFF, 0x7F, 0x80, 0x00, 0x80, 0x7F}) // normal+bitY, tangent+bitZ
	}
	for _, t := range []uint16{0, 1, 2, 2, 3, 0} {
		shape.u16(t)
	}
	shape.u32(0) // particle data size

	shader.u32(0)  // shader type: default
	shader.i32(-1) // name
	shader.u32(0)  // extra data
	shader.i32(-1) // controller
	shader.u32(0x82400300)
	shader.u32(0x00008001)
	shader.f32s(0, 0, 1, 1) // UV offset, UV scale
	shader.i32(3)           // texture set
	shader.f32s(0, 0, 0, 1) // emissive colour, multiple
	shader.u32(3)           // clamp: wrap S, wrap T
	shader.f32s(1, 0, 80, 0, 0, 0, 1, 0.3, 2)

	texset.u32(9)
	texset.sized(texturePath)
	for i := 0; i < 8; i++ {
		texset.sized("")
	}

	alpha.i32(-1)
	alpha.u32(0)
	alpha.i32(-1)
	alpha.u16(0x12EC)
	alpha.u8(188)

	types := []string{"BSFadeNode", "BSTriShape", "BSLightingShaderProperty", "BSShaderTextureSet", "NiAlphaProperty"}
	blocks := []*writer{&root, &shape, &shader, &texset, &alpha}
	strs := []string{"Scene Root", "LoadScreenArt"}

	var out writer
	out.WriteString("Gamebryo File Format, Version 20.2.0.7\n")
	out.u32(0x14020007)
	out.u8(1)
	out.u32(12)
	out.u32(uint32(len(blocks)))
	out.u32(100)
	for _, s := range []string{"LoadingScreenMaker", "", ""} { // author, process, export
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
	out.u32(uint32(len(strs)))
	out.u32(13) // longest string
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
