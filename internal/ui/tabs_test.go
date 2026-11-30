package ui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	apitypes "github.com/ivpn/desktop-app/daemon/api/types"
	"github.com/ivpn/desktop-app/daemon/protocol/types"
	"github.com/ivpn/desktop-app/daemon/service/dns"
	"github.com/ivpn/desktop-app/daemon/service/preferences"
	service_types "github.com/ivpn/desktop-app/daemon/service/types"
	"github.com/ivpn/desktop-app/daemon/vpn"

	"github.com/swooski/ivpn-tui/internal/config"
	"github.com/swooski/ivpn-tui/internal/connect"
	"github.com/swooski/ivpn-tui/internal/daemon"
)

func TestParsePort(t *testing.T) {
	cases := map[string]portChoice{
		"2049":     {port: 2049},
		"udp 2049": {port: 2049},
		"TCP:443":  {tcp: true, port: 443},
		"tcp/80":   {tcp: true, port: 80},
	}
	for in, want := range cases {
		got, err := parsePort(in, false)
		if err != nil || got != want {
			t.Errorf("parsePort(%q) = %v, %v; want %v", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "x 1", "udp", "70000", "udp 0", "a b c"} {
		if _, err := parsePort(bad, false); err == nil {
			t.Errorf("parsePort(%q) should fail", bad)
		}
	}
}

func TestPortAllowed(t *testing.T) {
	fixed := []portChoice{{port: 2049}}
	ranges := []apitypes.PortInfo{{PortInfoBase: apitypes.PortInfoBase{Type: "UDP"}, Range: apitypes.PortRange{Min: 30000, Max: 65000}}}
	if !portAllowed(portChoice{port: 2049}, fixed, ranges) || !portAllowed(portChoice{port: 40000}, fixed, ranges) {
		t.Fatal("expected allowed")
	}
	if portAllowed(portChoice{tcp: true, port: 40000}, fixed, ranges) || portAllowed(portChoice{port: 81}, fixed, ranges) {
		t.Fatal("expected rejected")
	}
}

func TestObfsRoundTrip(t *testing.T) {
	for _, vt := range []vpn.Type{vpn.WireGuard, vpn.OpenVPN} {
		for i, c := range obfsChoices(vt) {
			p := service_types.ConnectionParams{VpnType: vt}
			setObfs(&p, c)
			if got := currentObfs(p); got != i {
				t.Errorf("%v %s: currentObfs = %d, want %d", vt, c.name, got, i)
			}
		}
	}
}

func TestParseDNS(t *testing.T) {
	ab := struct{ doh, dot bool }{true, true}
	s, err := parseDNS("1.1.1.1 doh https://cloudflare-dns.com/dns-query", ab)
	if err != nil || s.Encryption != dns.EncryptionDnsOverHttps || s.Template == "" {
		t.Fatalf("doh: %+v %v", s, err)
	}
	if s, err := parseDNS("9.9.9.9", ab); err != nil || s.Encryption != dns.EncryptionNone {
		t.Fatalf("plain: %+v %v", s, err)
	}
	for _, bad := range []string{"nope", "1.1.1.1 doh http://x", "1.1.1.1 foo bar", "1.1.1.1 doh"} {
		if _, err := parseDNS(bad, ab); err == nil {
			t.Errorf("parseDNS(%q) should fail", bad)
		}
	}
	if _, err := parseDNS("1.1.1.1 dot x", struct{ doh, dot bool }{}); err == nil {
		t.Error("DoT should be refused when unsupported")
	}
	if got := dnsString(s); got != "1.1.1.1 doh https://cloudflare-dns.com/dns-query" {
		t.Errorf("dnsString = %q", got)
	}
}

func TestValidExceptions(t *testing.T) {
	if err := validExceptions("192.168.1.1, 10.0.0.0/8,,"); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"1.2.3", "10.0.0.0/99", "host.lan"} {
		if validExceptions(bad) == nil {
			t.Errorf("%q should be invalid", bad)
		}
	}
}

func TestWithSSIDs(t *testing.T) {
	nets := []preferences.WiFiNetwork{{SSID: "Home", IsTrusted: true}, {SSID: "Cafe"}}
	got := withSSIDs(nets, true, "Office, Office, Cafe")
	// Office (trusted, deduped), Cafe moved to trusted; Home dropped from trusted list
	if len(got) != 2 || !got[0].IsTrusted || got[0].SSID != "Office" || got[1].SSID != "Cafe" || !got[1].IsTrusted {
		t.Fatalf("got %+v", got)
	}
}

func TestMaskID(t *testing.T) {
	if strings.Contains(maskID("i-ABCD-EFGH-IJKL"), "EFGH") {
		t.Fatal("account id leaked")
	}
}

// TestRenderAllTabs draws every screen in a few states and sizes and drives
// the cursor through every form; it must never panic.
func TestRenderAllTabs(t *testing.T) {
	m := New("test", &config.Config{})
	m.daemonUp = true
	states := []func(){
		func() {}, // nothing loaded yet
		func() {
			m.haveHello, m.haveDefaults = true, true
			m.hello.Session.AccountID = "i-ABCD-EFGH-IJKL"
			m.hello.Session.WgKeysRegenInerval = 7 * 86400
			m.defaults.VpnType = vpn.WireGuard
			m.defaults.ManualDNS.Servers = []dns.DnsServerConfig{{Address: "1.1.1.1"}}
			m.st = types.SplitTunnelStatus{IsEnabled: true, IsInversed: true}
			m.fw.IsEnabled = true
			m.multihop = true
		},
		func() {
			m.defaults.VpnType = vpn.OpenVPN
			m.hello.Session.AccountID = ""
			m.st.NoFuncReason = "no cgroups"
			m.settings.WiFi.TrustedNetworksControl = true
		},
	}
	for _, apply := range states {
		apply()
		for _, sz := range [][2]int{{40, 10}, {80, 24}, {160, 50}} {
			m.Update(tea.WindowSizeMsg{Width: sz[0], Height: sz[1]})
			for i := range m.tabs {
				m.active = i
				_ = m.View()
				f, ok := m.tabs[i].(*form)
				if a, isA := m.tabs[i].(*appearanceTab); isA {
					f, ok = a.form, true
				}
				if ok {
					rows := f.rows(m)
					for range rows {
						f.update(m, tea.KeyMsg{Type: tea.KeyDown})
						_ = m.View()
					}
				}
			}
		}
	}
}

// While connected the daemon keeps reporting the old params after a save;
// the TUI must keep showing (and later connect with) the new ones.
func TestPendingParamsSurviveStaleRefetch(t *testing.T) {
	m := New("test", &config.Config{})
	m.haveDefaults = true
	m.defaults.VpnType = vpn.OpenVPN
	old := m.defaults
	m.conn = connState{state: vpn.CONNECTED, connected: &types.ConnectedResp{}}
	// zero VpnType is OpenVPN

	np := m.defaults
	setObfs(&np, obfsChoices(vpn.OpenVPN)[1]) // obfs4
	m.saveParams("Obfuscation", np)

	m.Update(defaultsMsg{p: old}) // stale answer from the daemon
	if currentObfs(m.defaults) != 1 || m.pending == nil {
		t.Fatalf("obfuscation reverted: %d pending=%v", currentObfs(m.defaults), m.pending != nil)
	}
	// DNS changes are applied live by the daemon and must still come through
	withDNS := old
	withDNS.ManualDNS.Servers = []dns.DnsServerConfig{{Address: "9.9.9.9"}}
	m.Update(defaultsMsg{p: withDNS})
	if len(m.defaults.ManualDNS.Servers) != 1 || currentObfs(m.defaults) != 1 {
		t.Fatal("live DNS change lost or pending overwritten")
	}

	// after disconnect the daemon has stored them; a fresh read replaces pending
	m.handleEvent(daemonDisconnected())
	m.Update(defaultsMsg{p: np})
	if m.pending != nil || currentObfs(m.defaults) != 1 {
		t.Fatal("pending not resolved after disconnect")
	}
}

func daemonDisconnected() any { return daemon.DisconnectedEvent{} }

func TestConfirmBeforeDroppingConnection(t *testing.T) {
	key := func(s string) tea.KeyMsg {
		if s == "enter" {
			return tea.KeyMsg{Type: tea.KeyEnter}
		}
		return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
	}
	connected := func() *Model {
		m := New("test", &config.Config{})
		m.daemonUp, m.haveHello, m.haveDefaults = true, true, true
		m.hello.Session.AccountID = "i-ABCD-EFGH-IJKL"
		m.conn = connState{state: vpn.CONNECTED, connected: &types.ConnectedResp{}}
		return m
	}

	// disconnect: asks, "n" cancels with nothing started
	m := connected()
	m.toggleConnection()
	if m.confirm == nil || m.busy != "" {
		t.Fatal("disconnect should ask first and not start yet")
	}
	m.handleKey(key("n"))
	if m.confirm != nil || m.busy != "" {
		t.Fatal("declining must leave nothing running")
	}
	// "y" runs it (no daemon client here, so it ends in a flash)
	m.toggleConnection()
	m.handleKey(key("y"))
	if m.confirm != nil || m.toast == "" {
		t.Fatal("confirming should run the disconnect")
	}

	// cancelling an in-progress connect does not ask
	m = connected()
	m.conn = connState{state: vpn.CONNECTING}
	m.toggleConnection()
	if m.confirm != nil {
		t.Fatal("cancelling a connect attempt should not ask")
	}

	// pause asks
	m = connected()
	m.active = tabDashboard
	m.handleKey(key("p"))
	if m.confirm == nil {
		t.Fatal("pause should ask")
	}

	// reconnecting keeps pending params until confirmed
	m = connected()
	srv := apitypes.OpenvpnServerInfo{}
	srv.Gateway, srv.CountryCode = "us-az.gw.ivpn.net", "US"
	host := apitypes.OpenVPNServerHostInfo{}
	host.Hostname = "us-az2.gw.ivpn.net"
	srv.Hosts = []apitypes.OpenVPNServerHostInfo{host}
	m.info.OpenvpnServers = []apitypes.OpenvpnServerInfo{srv}
	pp := m.defaults
	m.pending = &pp
	m.connectTo(connect.Target{Gateway: "us-az"})
	if m.confirm == nil {
		t.Fatalf("reconnect should ask first (toast: %q)", m.toast)
	}
	m.handleKey(key("n"))
	if m.pending == nil || m.busy != "" {
		t.Fatal("declined reconnect dropped the pending changes or started work")
	}

	// disconnected: connecting needs no confirmation
	m = connected()
	m.conn = connState{state: vpn.DISCONNECTED}
	m.toggleConnection()
	if m.confirm != nil {
		t.Fatal("connecting from disconnected should not ask")
	}
}
