package desktop

import (
	"os"
	"strings"
	"testing"
)

func TestQuoteExec(t *testing.T) {
	if got := quoteExec(`/home/a b/$x"y`); got != `"/home/a b/\$x\"y"` {
		t.Fatalf("got %s", got)
	}
}

func TestEntriesOnlyTouchOurFiles(t *testing.T) {
	home := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", home+"/config")
	t.Setenv("XDG_DATA_HOME", home+"/data")
	if AutostartEnabled() {
		t.Fatal("unexpected autostart")
	}
	if err := SetAutostart(true); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(AutostartPath())
	if !AutostartEnabled() || !strings.Contains(string(b), `" tray`) || !strings.Contains(string(b), marker) {
		t.Fatalf("bad entry:\n%s", b)
	}
	if err := SetAutostart(false); err != nil || AutostartEnabled() {
		t.Fatal("remove failed")
	}
	// a foreign file with the same name must never be overwritten or removed
	os.MkdirAll(home+"/data/applications", 0o755)
	if err := os.WriteFile(MenuEntryPath(), []byte("[Desktop Entry]\nName=other\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if SetMenuEntry(true) == nil || SetMenuEntry(false) == nil {
		t.Fatal("foreign entry was touched")
	}
}

func TestKonsoleFont(t *testing.T) {
	home := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", home+"/config")
	t.Setenv("XDG_DATA_HOME", home+"/data")
	if f, s := konsoleFont(); f != "Monospace" || s != 10 {
		t.Fatalf("defaults: %q %d", f, s)
	}
	os.MkdirAll(home+"/config", 0o755)
	os.WriteFile(home+"/config/kdeglobals", []byte("[General]\nfixed=Hack,11,-1,5,50,0,0,0,0,0\n"), 0o644)
	if f, s := konsoleFont(); f != "Hack" || s != 11 {
		t.Fatalf("kdeglobals: %q %d", f, s)
	}
	os.MkdirAll(home+"/data/konsole", 0o755)
	os.WriteFile(home+"/config/konsolerc", []byte("[Desktop Entry]\nDefaultProfile=Mine.profile\n"), 0o644)
	os.WriteFile(home+"/data/konsole/Mine.profile", []byte("[Appearance]\nFont=Fira;\x07Code,13,-1\n"), 0o644)
	if f, s := konsoleFont(); f != "FiraCode" || s != 13 {
		t.Fatalf("profile: %q %d", f, s)
	}
	if got := KonsoleFontSequence(16); got != "\x1b]50;Font=FiraCode,16\x07" {
		t.Fatalf("sequence %q", got)
	}
	if got := KonsoleFontSequence(0); got != "\x1b]50;Font=FiraCode,13\x07" {
		t.Fatalf("restore sequence %q", got)
	}
}
