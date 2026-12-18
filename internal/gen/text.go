package gen

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// cp1252 characters in 0x80-0x9F (the rest of 0xA0-0xFF matches Latin-1).
var cp1252High = map[rune]byte{
	'€': 0x80, '‚': 0x82, 'ƒ': 0x83, '„': 0x84, '…': 0x85, '†': 0x86, '‡': 0x87,
	'ˆ': 0x88, '‰': 0x89, 'Š': 0x8A, '‹': 0x8B, 'Œ': 0x8C, 'Ž': 0x8E,
	'‘': 0x91, '’': 0x92, '“': 0x93, '”': 0x94, '•': 0x95, '–': 0x96, '—': 0x97,
	'˜': 0x98, '™': 0x99, 'š': 0x9A, '›': 0x9B, 'œ': 0x9C, 'ž': 0x9E, 'Ÿ': 0x9F,
}

// ToCP1252 encodes text the way Skyrim's non-localized plugins expect it.
// Characters that cp1252 cannot hold become '?'.
func ToCP1252(s string) []byte {
	out := make([]byte, 0, len(s))
	for _, r := range s {
		switch {
		case r < 0x80 || (r >= 0xA0 && r <= 0xFF):
			out = append(out, byte(r))
		default:
			if b, ok := cp1252High[r]; ok {
				out = append(out, b)
			} else {
				out = append(out, '?')
			}
		}
	}
	return out
}

// MaxCaption is the longest loading screen text the tool writes.
const MaxCaption = 1000

// CleanCaption collapses whitespace (the loading screen shows one paragraph)
// and limits the length.
func CleanCaption(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) > MaxCaption {
		s = string([]rune(s)[:MaxCaption])
	}
	return s
}

var unsafeChars = regexp.MustCompile(`[^A-Za-z0-9_-]+`)

// SafeName makes an ASCII name usable in Skyrim asset paths and editor IDs.
func SafeName(s string, limit int) string {
	s = strings.Trim(unsafeChars.ReplaceAllString(s, "_"), "_-")
	if len(s) > limit {
		s = strings.TrimRight(s[:limit], "_-")
	}
	if s == "" {
		return "image"
	}
	return s
}

var badFileChars = regexp.MustCompile(`[<>:"/\\|?*\x00-\x1f]+`)

// PluginFileName turns user input into a plugin file name. An empty name uses
// the mod name; anything without an .esp/.esl extension gets ".esp".
func PluginFileName(input, modName string) string {
	s := strings.TrimSpace(badFileChars.ReplaceAllString(input, ""))
	s = strings.TrimRight(s, ". ")
	if s == "" {
		s = modName
	}
	low := strings.ToLower(s)
	if strings.HasSuffix(low, ".esp") || strings.HasSuffix(low, ".esl") {
		if len(s) == 4 {
			return modName + ".esp"
		}
		return s
	}
	return s + ".esp"
}
