package ui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/swooski/ivpn-tui/internal/config"
	"github.com/swooski/ivpn-tui/internal/daemon"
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
