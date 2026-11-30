package ui

import (
	"math"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/Steelio/ivpn-tui/internal/config"
	"github.com/Steelio/ivpn-tui/internal/daemon"
)

func TestParseColor(t *testing.T) {
	good := map[string]string{"#abc": "#AABBCC", "#7aa2f7": "#7AA2F7", " 250 ": "250", "0": "0"}
	for in, want := range good {
		if got, ok := parseColor(in); !ok || got != want {
			t.Errorf("parseColor(%q) = %q, %v; want %q", in, got, ok, want)
		}
	}
	for _, bad := range []string{"", "red", "#12", "#1234567", "256", "-1", "#ggg", "\x1b[31m"} {
		if _, ok := parseColor(bad); ok {
			t.Errorf("parseColor(%q) should fail", bad)
		}
	}
}

func TestApplyThemeOverrides(t *testing.T) {
	defer applyTheme(&config.Config{})
	applyTheme(&config.Config{Theme: "high-contrast", Colors: map[string]string{"muted": "#ff0000", "accent": "junk"}})
	if cMuted != lipgloss.Color("#FF0000") {
		t.Fatalf("muted override not applied: %v", cMuted)
	}
	if cAccent != themeByID("high-contrast").p.accent {
		t.Fatalf("invalid override should fall back to the theme: %v", cAccent)
	}
	applyTheme(&config.Config{Theme: "mono", Colors: map[string]string{"muted": "#ff0000"}})
	if _, ok := cMuted.(lipgloss.NoColor); !ok || !monoMode {
		t.Fatal("mono theme must ignore overrides")
	}
	applyTheme(&config.Config{Theme: "no-such-theme"})
	if cAccent != themes[0].p.accent {
		t.Fatal("unknown theme should fall back to the default")
	}
}

func TestEmboldenAll(t *testing.T) {
	got := emboldenAll("a\x1b[31mb\x1b[0mc\nd")
	want := "\x1b[1ma\x1b[31mb\x1b[0;1mc\x1b[0m\n\x1b[1md\x1b[0m"
	if got != want {
		t.Fatalf("got %q", got)
	}
}

func TestDashCardWidth(t *testing.T) {
	cases := []struct{ setting, natural, screen, want int }{
		{0, 50, 200, 64}, // fit: never narrower than the classic card
		{0, 90, 200, 90}, // fit: grows with the content
		{0, 90, 80, 76},  // fit: capped by the window
		{100, 50, 200, 100},
		{100, 50, 80, 76},
		{-1, 50, 200, 196},
		{0, 90, 10, 20}, // tiny window: keep a sane minimum
	}
	for _, c := range cases {
		if got := dashCardWidth(c.setting, c.natural, c.screen); got != c.want {
			t.Errorf("dashCardWidth(%d, %d, %d) = %d, want %d", c.setting, c.natural, c.screen, got, c.want)
		}
	}
}

// The fitted dashboard card must not wrap its lines on a wide window.
func TestDashboardDoesNotWrap(t *testing.T) {
	m := New("test", &config.Config{})
	m.daemonUp, m.haveHello = true, true
	m.fw.IsEnabled, m.fw.IsPersistent, m.fw.IsAllowLAN = true, true, true
	m.st.IsEnabled, m.st.IsInversed = true, true
	m.conn.lastErr = strings.Repeat("x", 70)
	v6 := "2001:0db8:85a3:0000:0000:8a2e:0370:7334"
	m.geo = geoState{v4: &geoResult{info: daemon.GeoInfo{IP: "198.51.100.7", City: "Los Angeles", Country: "United States"}},
		v6: &geoResult{info: daemon.GeoInfo{IP: v6, City: "Los Angeles", Country: "United States"}}}
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 50})
	out := m.tabs[tabDashboard].view(m, 160, 46)
	if !strings.Contains(out, "only listed apps use VPN, 0 running") || !strings.Contains(out, m.conn.lastErr) ||
		!strings.Contains(out, v6+"  Los Angeles, United States  your real address") {
		t.Fatalf("dashboard lines wrapped:\n%s", out)
	}
}

func TestRenderAllThemes(t *testing.T) {
	defer applyTheme(&config.Config{})
	m := New("test", &config.Config{BoldText: true, Colors: map[string]string{"text": "15"}})
	m.daemonUp = true
	for _, th := range themes {
		m.cfg.Theme = th.id
		m.applyTheme()
		m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
		for i := range m.tabs {
			m.active = i
			if v := m.View(); v == "" {
				t.Fatalf("%s: empty view", th.id)
			}
		}
	}
}

func TestHSLRoundTrip(t *testing.T) {
	for _, hex := range []string{"#7AA2F7", "#000000", "#FFFFFF", "#808080", "#CD0000", "#00CDCD"} {
		c, ok := hexRGB(hex)
		if !ok {
			t.Fatalf("hexRGB(%s) failed", hex)
		}
		if got := hslRGB(c.hsl()).hex(); got != hex {
			t.Errorf("%s → hsl → %s", hex, got)
		}
	}
	if got := ansiRGB(196).hex(); got != "#FF0000" {
		t.Errorf("ansi 196 = %s", got)
	}
	if got := ansiRGB(244).hex(); got != "#808080" {
		t.Errorf("ansi 244 = %s", got)
	}
}

func key(s string) tea.KeyMsg {
	switch s {
	case "enter":
		return tea.KeyMsg{Type: tea.KeyEnter}
	case "esc":
		return tea.KeyMsg{Type: tea.KeyEsc}
	case "up":
		return tea.KeyMsg{Type: tea.KeyUp}
	case "down":
		return tea.KeyMsg{Type: tea.KeyDown}
	case "left":
		return tea.KeyMsg{Type: tea.KeyLeft}
	case "right":
		return tea.KeyMsg{Type: tea.KeyRight}
	}
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
}

// openPicker selects the given color role on the Appearance tab and opens it.
func openPicker(t *testing.T, m *Model, role string) *appearanceTab {
	t.Helper()
	m.active = tabAppearance
	a := m.tabs[tabAppearance].(*appearanceTab)
	for i, r := range a.rows(m) {
		if r.label == role {
			a.cursor = i
		}
	}
	m.handleKey(key("enter"))
	if a.open == nil || a.open.(*colorPicker).role.label != role {
		t.Fatalf("picker for %q did not open", role)
	}
	return a
}

func picker(a *appearanceTab) *colorPicker {
	p, _ := a.open.(*colorPicker)
	return p
}

func TestThemeChooser(t *testing.T) {
	defer applyTheme(&config.Config{})
	m := New("test", &config.Config{})
	m.daemonUp = true
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m.active = tabAppearance
	a := m.tabs[tabAppearance].(*appearanceTab)
	a.cursor = 1 // Theme
	m.handleKey(key("enter"))
	if _, ok := a.open.(*themeChooser); !ok {
		t.Fatal("enter on Theme should open the theme list")
	}
	before := cAccent
	m.handleKey(key("down"))
	if cAccent == before || m.cfg.Theme != "" {
		t.Fatal("moving should preview without saving")
	}
	if v := m.View(); !strings.Contains(v, "Rosé Pine") || !strings.Contains(v, "Preview") {
		t.Fatal("theme list not shown")
	}
	m.handleKey(key("esc"))
	if a.open != nil || cAccent != before {
		t.Fatal("esc should close and restore")
	}
	m.handleKey(key("enter"))
	m.handleKey(key("end"))
	m.handleKey(key("enter"))
	if m.cfg.Theme != themes[len(themes)-1].id || a.open != nil {
		t.Fatalf("enter should save the theme, got %q", m.cfg.Theme)
	}
}

func TestColorPicker(t *testing.T) {
	defer applyTheme(&config.Config{})
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	m := New("test", &config.Config{})
	m.daemonUp = true
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})

	// esc previews then restores
	a := openPicker(t, m, "Accent")
	before := cAccent
	m.handleKey(key("right"))
	if cAccent == before {
		t.Fatal("moving in the swatches should preview the color")
	}
	if !strings.Contains(m.View(), "Swatches") {
		t.Fatal("picker not shown")
	}
	if m.handleKey(key("q")); picker(a) != nil {
		t.Fatal("q/esc should close the picker")
	}
	if cAccent != before || len(m.cfg.Colors) != 0 {
		t.Fatal("cancel must restore the color and save nothing")
	}

	// a swatch, then a slider tweak, then enter saves
	a = openPicker(t, m, "Accent")
	picker(a).row, picker(a).col = 3, 4 // vivid, 120°
	picker(a).pickSwatch(m)
	want := swatchRows[3].colors[4]
	if picker(a).value != want {
		t.Fatalf("value %q, want %q", picker(a).value, want)
	}
	for picker(a).row < len(swatchRows)+sliderLight {
		m.handleKey(key("down"))
	}
	m.handleKey(key("right"))
	_, _, l := picker(a).rgbNow(m).hsl()
	if l < .51 {
		t.Fatalf("lightness slider did not raise lightness: %.2f", l)
	}
	m.handleKey(key("enter"))
	if picker(a) != nil || m.cfg.Colors["accent"] == "" || m.cfg.Colors["accent"] == want {
		t.Fatalf("enter should save the adjusted color, got %v", m.cfg.Colors)
	}

	// typed color, terminal palette, theme reset
	a = openPicker(t, m, "Warning")
	for _, k := range []string{"#", "#", "f", "8", "0"} {
		m.handleKey(key(k))
	}
	m.handleKey(key("enter"))
	if picker(a).value != "#FF8800" {
		t.Fatalf("typed color: %q", picker(a).value)
	}
	m.handleKey(key("t"))
	if picker(a).value != "" {
		t.Fatal("t should go back to the theme color")
	}
	m.handleKey(key("enter"))
	if _, ok := m.cfg.Colors["warn"]; ok {
		t.Fatal("theme color must remove the override")
	}
}

// contrast is the WCAG contrast ratio of two hex colors.
func contrast(a, b string) float64 {
	lum := func(h string) float64 {
		c, _ := hexRGB(h)
		f := func(v float64) float64 {
			if v <= 0.03928 {
				return v / 12.92
			}
			return math.Pow((v+0.055)/1.055, 2.4)
		}
		return 0.2126*f(c.r) + 0.7152*f(c.g) + 0.0722*f(c.b)
	}
	x, y := lum(a), lum(b)
	if x < y {
		x, y = y, x
	}
	return (x + 0.05) / (y + 0.05)
}

// Every built-in theme must keep text readable in both its variants.
func TestThemeContrast(t *testing.T) {
	ids := map[string]bool{}
	for _, th := range themes {
		if ids[th.id] {
			t.Errorf("duplicate theme id %q", th.id)
		}
		ids[th.id] = true
		if th.p.mono || th.id == "terminal" {
			continue
		}
		for _, dark := range []bool{false, true} {
			get := func(c lipgloss.TerminalColor) string {
				a, ok := c.(lipgloss.AdaptiveColor)
				if !ok {
					t.Fatalf("%s: colors must be adaptive", th.id)
				}
				if dark {
					return a.Dark
				}
				return a.Light
			}
			p := th.p
			bg := "#FFFFFF" // a typical terminal background
			if dark {
				bg = get(p.onAccent)
			}
			checks := []struct {
				what   string
				fg, bg string
				min    float64
			}{
				{"text on background", get(p.text), bg, 4.5},
				{"secondary text on background", get(p.muted), bg, 3},
				{"text on selection", get(p.text), get(p.selBg), 4.5},
				{"text on status bar", get(p.text), get(p.barBg), 4.5},
				{"text on borders", get(p.text), get(p.subtle), 3},
				{"accent on background", get(p.accent), bg, 3},
				{"good on background", get(p.good), bg, 3},
				{"warning on background", get(p.warn), bg, 3},
				{"bad on background", get(p.bad), bg, 3},
				{"favorite on background", get(p.fav), bg, 3},
				{"text on accent", get(p.onAccent), get(p.accent), 3},
				{"text on good", get(p.onAccent), get(p.good), 3},
				{"text on warning", get(p.onAccent), get(p.warn), 3},
				{"text on bad", get(p.onAccent), get(p.bad), 3},
			}
			for _, c := range checks {
				if r := contrast(c.fg, c.bg); r < c.min {
					t.Errorf("%s (dark=%v): %s %s on %s = %.2f, want %.1f", th.id, dark, c.what, c.fg, c.bg, r, c.min)
				}
			}
		}
	}
}
