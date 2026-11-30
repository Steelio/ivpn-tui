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
