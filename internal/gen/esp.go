package gen

import "fmt"

// Screen is one loading screen in the plugin.
type Screen struct {
	EditorID string
	Mesh     string // path under Data\meshes\
	Caption  string
	Bounds   [6]int16
}

// PluginOptions control the TES4 header and LSCR records.
type PluginOptions struct {
	Author, Description string
	Light               bool // ESL flag
	Prefer              bool // always-true condition: conditioned screens are chosen over unconditioned ones (UESP)
	MainMenu            bool // "Displays In Main Menu" record flag
}

const firstObjectID = 0x800 // valid for ESL-flagged plugins (header 1.70)

// MaxLightScreens is how many STAT+LSCR pairs fit in an ESL's 0x800-0xFFF range.
const MaxLightScreens = 1024

func sub(w *writer, tag string, data []byte) error {
	if len(data) > 0xFFFF {
		return fmt.Errorf("%s subrecord too large", tag)
	}
	w.WriteString(tag)
	w.u16(uint16(len(data)))
	w.Write(data)
	return nil
}

func zstr(s string) []byte { return append(ToCP1252(s), 0) }

func record(out *writer, tag string, formID uint32, flags uint32, data []byte) {
	out.WriteString(tag)
	out.u32(uint32(len(data)))
	out.u32(flags)
	out.u32(formID)
	out.u16(0)  // timestamp
	out.u16(0)  // version control
	out.u16(44) // form version (Skyrim SE)
	out.u16(0)
	out.Write(data)
}

func group(out *writer, label string, body []byte) {
	out.WriteString("GRUP")
	out.u32(uint32(24 + len(body)))
	out.WriteString(label)
	out.u32(0) // top-level group
	out.u16(0)
	out.u16(0)
	out.u32(0)
	out.Write(body)
}

func pack(f func(w *writer)) []byte {
	var w writer
	f(&w)
	return w.Bytes()
}

// BuildESP writes a Skyrim SE plugin with one STAT and one LSCR per screen.
func BuildESP(screens []Screen, o PluginOptions) ([]byte, error) {
	var stats, lscrs writer
	for i, s := range screens {
		statID := uint32(0x01000000 | (firstObjectID + 2*i))
		var st, ls writer
		if err := firstErr(
			sub(&st, "EDID", zstr(s.EditorID+"_STAT")),
			sub(&st, "OBND", pack(func(w *writer) {
				for _, b := range s.Bounds {
					w.i16(b)
				}
			})),
			sub(&st, "MODL", zstr(s.Mesh)),
			sub(&st, "DNAM", pack(func(w *writer) { w.f32(90); w.u32(0) })), // xEdit's default max angle, no material
			sub(&ls, "EDID", zstr(s.EditorID)),
			sub(&ls, "DESC", zstr(s.Caption)),
		); err != nil {
			return nil, err
		}
		if o.Prefer { // GetRandomPercent <= 100 on the subject
			_ = sub(&ls, "CTDA", pack(func(w *writer) {
				w.u8(5 << 5)
				w.Write([]byte{0, 0, 0})
				w.f32(100)
				w.u16(77) // GetRandomPercent
				w.u16(0)
				w.u32(0)
				w.u32(0)
				w.u32(0) // run on: subject
				w.u32(0)
				w.i32(-1)
			}))
		}
		_ = sub(&ls, "NNAM", pack(func(w *writer) { w.u32(statID) }))
		// The mesh is already placed in loading-screen space, so the record's
		// scale, rotation and offset are neutral; ONAM 0..0 stops the player
		// from turning the picture.
		_ = sub(&ls, "SNAM", pack(func(w *writer) { w.f32(1) }))
		_ = sub(&ls, "RNAM", pack(func(w *writer) { w.i16(0); w.i16(0); w.i16(0) }))
		_ = sub(&ls, "ONAM", pack(func(w *writer) { w.i16(0); w.i16(0) }))
		_ = sub(&ls, "XNAM", pack(func(w *writer) { w.f32s(0, 0, 0) }))

		record(&stats, "STAT", statID, 0, st.Bytes())
		flags := uint32(0)
		if o.MainMenu {
			flags = 0x400
		}
		record(&lscrs, "LSCR", statID+1, flags, ls.Bytes())
	}

	var body writer
	group(&body, "STAT", stats.Bytes())
	group(&body, "LSCR", lscrs.Bytes())

	author := o.Author
	if author == "" {
		author = "Skyrim Loading Screen Maker"
	}
	var hdr writer
	_ = sub(&hdr, "HEDR", pack(func(w *writer) {
		w.f32(1.7)
		w.u32(uint32(2*len(screens) + 2)) // records + groups
		w.u32(uint32(firstObjectID + 2*len(screens)))
	}))
	if err := sub(&hdr, "CNAM", zstr(author)); err != nil {
		return nil, err
	}
	if o.Description != "" {
		if err := sub(&hdr, "SNAM", zstr(o.Description)); err != nil {
			return nil, err
		}
	}
	_ = sub(&hdr, "MAST", zstr("Skyrim.esm"))
	_ = sub(&hdr, "DATA", make([]byte, 8))

	var out writer
	flags := uint32(0)
	if o.Light {
		flags = 0x200
	}
	record(&out, "TES4", 0, flags, hdr.Bytes())
	out.Write(body.Bytes())
	return out.Bytes(), nil
}

func firstErr(errs ...error) error {
	for _, e := range errs {
		if e != nil {
			return e
		}
	}
	return nil
}
