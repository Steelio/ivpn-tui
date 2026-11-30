// Package textsafe makes text from outside sources (the daemon, IVPN's API,
// other processes) safe to print in a terminal.
//
// Terminals act on control sequences embedded in printed text: OSC 52 can
// write the clipboard, OSC 0 sets the window title, others move the cursor
// to forge screen contents. Bidirectional overrides can make text read
// differently from what it is. Clean removes all of these.
package textsafe

import (
	"reflect"
	"strings"
	"unicode/utf8"
)

// unsafeRune reports runes that must never reach the terminal.
func unsafeRune(r rune) bool {
	switch {
	case r < 0x20, r == 0x7f: // C0 controls incl. ESC, BEL, CR, LF, TAB
		return true
	case r >= 0x80 && r <= 0x9f: // C1 controls (8-bit CSI/OSC/ST)
		return true
	case r >= 0x202a && r <= 0x202e, r >= 0x2066 && r <= 0x2069, r == 0x200e, r == 0x200f, r == 0x061c:
		return true // bidi embeddings, overrides, isolates and marks
	}
	return false
}

// Clean drops control characters and bidi overrides. Line breaks and tabs
// become spaces so multi-line messages stay readable on one line.
func Clean(s string) string {
	ok := utf8.ValidString(s) // stray bytes like 0x9b act as 8-bit CSI on some terminals
	for _, r := range s {
		if !ok || unsafeRune(r) {
			ok = false
			break
		}
	}
	if ok {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		i += size
		switch {
		case r == utf8.RuneError && size == 1: // invalid byte: drop
		case r == '\n' || r == '\r' || r == '\t':
			b.WriteByte(' ')
		case unsafeRune(r):
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// CleanStruct cleans every string reachable from ptr (struct fields,
// slices, arrays, maps, pointers), in place.
func CleanStruct(ptr any) {
	cleanValue(reflect.ValueOf(ptr), 0)
}

func cleanValue(v reflect.Value, depth int) {
	if depth > 32 || !v.IsValid() {
		return
	}
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface:
		if !v.IsNil() {
			cleanValue(v.Elem(), depth+1)
		}
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			if f := v.Field(i); f.CanSet() || f.Kind() != reflect.String {
				cleanValue(f, depth+1)
			}
		}
	case reflect.Slice, reflect.Array:
		for i := 0; i < v.Len(); i++ {
			cleanValue(v.Index(i), depth+1)
		}
	case reflect.Map:
		// maps reached through unexported fields are read-only
		if v.CanInterface() && !v.IsNil() && v.Type().Elem().Kind() == reflect.String {
			for _, k := range v.MapKeys() {
				if s := v.MapIndex(k).String(); Clean(s) != s {
					v.SetMapIndex(k, reflect.ValueOf(Clean(s)).Convert(v.Type().Elem()))
				}
			}
		}
	case reflect.String:
		if v.CanSet() {
			if s := v.String(); Clean(s) != s {
				v.SetString(Clean(s))
			}
		}
	}
}
