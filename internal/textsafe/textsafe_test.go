package textsafe

import "testing"

func TestClean(t *testing.T) {
	cases := map[string]string{
		"firefox \x1b]52;c;ZXZpbA==\x07": "firefox ]52;c;ZXZpbA==", // OSC 52 clipboard write: ESC/BEL gone
		"x\x1b[2J\x1b[Hy":                "x[2J[Hy",                // CSI clear/home neutered
		"a\u009b31mb":                    "a31mb",                  // 8-bit CSI
		"invoice‮fdp.exe":                "invoicefdp.exe",         // RTL override
		"line1\nline2\tx":                "line1 line2 x",          // breaks become spaces
		"a\x9b31mb\xff":                  "a31mb",                  // raw invalid bytes
		"São Paulo 🇧🇷":                   "São Paulo 🇧🇷",           // normal unicode kept
	}
	for in, want := range cases {
		if got := Clean(in); got != want {
			t.Errorf("Clean(%q) = %q, want %q", in, got, want)
		}
	}
}

type inner struct {
	Name   string
	hidden string
	m      map[string]string
}
type outer struct {
	Title string
	Items []inner
	Ptr   *inner
	Map   map[string]string
	Arr   [1]string
}

func TestCleanStruct(t *testing.T) {
	o := outer{
		Title: "t\x1b]0;pwned\x07",
		Items: []inner{{Name: "n\x1b[31m", hidden: "\x1b", m: map[string]string{"k": "\x1b"}}},
		Ptr:   &inner{Name: "\x9bp"},
		Map:   map[string]string{"k": "v\x07"},
		Arr:   [1]string{"\x1ba"},
	}
	CleanStruct(&o) // must not panic on unexported fields/maps
	if o.Title != "t]0;pwned" || o.Items[0].Name != "n[31m" || o.Ptr.Name != "p" || o.Map["k"] != "v" || o.Arr[0] != "a" {
		t.Fatalf("%+v %+v", o, *o.Ptr)
	}
	CleanStruct(nil)
}
