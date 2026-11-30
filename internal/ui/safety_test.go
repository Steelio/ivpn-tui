package ui

import (
	"errors"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ivpn/desktop-app/daemon/protocol/types"
	"github.com/ivpn/desktop-app/daemon/vpn"

	"github.com/Steelio/ivpn-tui/internal/config"
	"github.com/Steelio/ivpn-tui/internal/daemon"
	"github.com/Steelio/ivpn-tui/internal/dnscheck"
	"github.com/ivpn/desktop-app/daemon/protocol/ivpnclient"
)

func runes(s string) tea.KeyMsg { return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)} }

func TestEAAPrompt(t *testing.T) {
	m := New("test", &config.Config{})
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	reply := make(chan daemon.EAAReply, 1)
	m.handleEvent(daemon.EAAPasswordEvent{Reply: reply})
	if m.eaa == nil {
		t.Fatal("prompt not shown")
	}
	m.handleKey(runes("hunter22"))
	if v := m.View(); strings.Contains(v, "hunter22") {
		t.Fatal("password echoed on screen")
	}
	p := m.eaa
	m.handleKey(tea.KeyMsg{Type: tea.KeyEnter})
	if r := <-reply; r.Password != "hunter22" || r.Cancel {
		t.Fatalf("reply = %+v", r)
	}
	if m.eaa != nil || p.input.Value() != "" {
		t.Fatal("prompt should close and forget the password")
	}

	// esc cancels; global keys must not leak through while it is open
	m.handleEvent(daemon.EAAPasswordEvent{Reply: reply})
	m.handleKey(runes("q"))
	if m.eaa == nil {
		t.Fatal("'q' must type into the prompt, not quit")
	}
	m.handleKey(tea.KeyMsg{Type: tea.KeyEsc})
	if r := <-reply; !r.Cancel {
		t.Fatal("esc should cancel")
	}
}

func TestFormForgetsInput(t *testing.T) {
	m := New("test", &config.Config{})
	var got string
	f := newForm("x", func(*Model) []row {
		return []row{{label: "secret", edit: &editSpec{secret: true, submit: func(v string) tea.Cmd { got = v; return nil }}}}
	})
	f.update(m, tea.KeyMsg{Type: tea.KeyEnter})
	f.update(m, runes("i-AAAA-BBBB-CCCC"))
	f.update(m, tea.KeyMsg{Type: tea.KeyEnter})
	if got != "i-AAAA-BBBB-CCCC" || f.input.Value() != "" {
		t.Fatalf("submitted %q, input still holds %q", got, f.input.Value())
	}
	f.update(m, tea.KeyMsg{Type: tea.KeyEnter})
	f.update(m, runes("abc"))
	f.update(m, tea.KeyMsg{Type: tea.KeyEsc})
	if f.input.Value() != "" {
		t.Fatal("cancel should clear the input")
	}
}

func TestExposureBanner(t *testing.T) {
	m := New("test", &config.Config{})
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	m.daemonUp = true
	if m.viewExposure() != "" {
		t.Fatal("no banner before firewall status is known")
	}
	m.haveFW = true
	if !strings.Contains(m.viewExposure(), "NOT PROTECTED") {
		t.Fatal("VPN off + firewall off must warn")
	}
	m.fw.IsEnabled = true
	if m.viewExposure() != "" {
		t.Fatal("firewall on while disconnected is protected")
	}
	m.fw.IsEnabled = false
	m.conn = connState{state: vpn.CONNECTED, connected: &types.ConnectedResp{}}
	if m.viewExposure() != "" {
		t.Fatal("connected is protected")
	}
	m.conn.connected.IsPaused = true
	if !strings.Contains(m.viewExposure(), "paused") {
		t.Fatal("paused with firewall off must warn")
	}
	m.fw.IsEnabled = true
	if !strings.Contains(m.viewExposure(), "blocks traffic") {
		t.Fatal("paused with firewall on should say traffic is blocked")
	}
	if !strings.Contains(m.View(), "blocks traffic") {
		t.Fatal("banner missing from the full view")
	}
}

func TestLeakVerdict(t *testing.T) {
	m := New("test", &config.Config{})
	m.conn = connState{state: vpn.CONNECTED, connected: &types.ConnectedResp{}}
	m.geo = geoState{v4: &geoResult{info: daemon.GeoInfo{IP: "198.44.133.198", IsIvpnServer: true}},
		v6: &geoResult{err: errors.New("no route")}}
	if m.leaking() {
		t.Fatal("IVPN address + no IPv6 is not a leak")
	}
	m.geo.v6 = &geoResult{info: daemon.GeoInfo{IP: "2001:db8::1", ISP: "Home ISP"}}
	if !m.leaking() {
		t.Fatal("non-IVPN IPv6 while connected is a leak")
	}
	m.conn = connState{state: vpn.DISCONNECTED}
	if m.leaking() {
		t.Fatal("real address while disconnected is expected, not a leak")
	}
}

func TestHideModeMasksDashboard(t *testing.T) {
	m := New("test", &config.Config{HideSensitive: true})
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m.daemonUp = true
	r := &types.ConnectedResp{}
	r.ServerIP, r.ClientIP = "198.44.133.198", "10.118.40.17"
	m.conn = connState{state: vpn.CONNECTED, connected: r}
	m.geo = geoState{v4: &geoResult{info: daemon.GeoInfo{IP: "203.0.113.9", City: "Phoenix"}}, v6: &geoResult{err: errors.New("x")}}
	m.active = tabDashboard
	v := m.View()
	for _, secret := range []string{"198.44.133.198", "10.118.40.17", "203.0.113.9", "Phoenix"} {
		if strings.Contains(v, secret) {
			t.Errorf("hide mode shows %s", secret)
		}
	}
	m.cfg.HideSensitive = false
	if !strings.Contains(m.View(), "198.44.133.198") {
		t.Fatal("expected server IP when not hidden")
	}
}

func TestEnterNeverConfirms(t *testing.T) {
	m := New("test", &config.Config{})
	ran := false
	m.ask("Disconnect?", func() tea.Cmd { ran = true; return nil })
	m.handleKey(tea.KeyMsg{Type: tea.KeyEnter})
	m.handleKey(tea.KeyMsg{Type: tea.KeyEnter})
	if ran || m.confirm == nil {
		t.Fatal("enter must not confirm")
	}
	m.handleKey(runes("y"))
	if !ran {
		t.Fatal("y should confirm")
	}
}

func TestHideModeMessages(t *testing.T) {
	m := New("test", &config.Config{HideSensitive: true})
	m.conn = connState{state: vpn.CONNECTED}
	m.handleEvent(daemon.DisconnectedEvent{DisconnectedResp: disconnected("handshake with 198.44.133.198 failed")})
	if strings.Contains(m.toast, "198.44") {
		t.Fatalf("toast leaks the reason: %q", m.toast)
	}
	if got := m.privName("Phoenix"); strings.Contains(got, "Phoenix") {
		t.Fatal("privName leaks")
	}
	if strings.Contains(maskID("i-GY2N-ABCD-EFGH"), "GY2N") {
		t.Fatal("account id prefix shown")
	}
}

func TestDNSLine(t *testing.T) {
	m := New("test", &config.Config{})
	m.conn = connState{state: vpn.CONNECTED, connected: &types.ConnectedResp{}}
	m.geo.dns = &dnscheck.Result{OK: true, VPN: []string{"10.0.254.18"}}
	if !strings.Contains(m.dnsLine(), "all lookups via the VPN") || m.leaking() {
		t.Fatal("safe DNS misreported")
	}
	m.geo.dns = &dnscheck.Result{Leaks: []string{"lookups can go via wlp4s0"}}
	if !m.leaking() || !strings.Contains(m.viewExposureFor(), "LEAK") {
		t.Fatal("DNS leak should raise the leak banner")
	}
}

func disconnected(reason string) ivpnclient.DisconnectedResp {
	return ivpnclient.DisconnectedResp{Failure: true, ReasonDescription: reason}
}

// viewExposureFor renders the banner with the state a test set up.
func (m *Model) viewExposureFor() string {
	m.daemonUp, m.haveFW, m.width = true, true, 120
	return m.viewExposure()
}
