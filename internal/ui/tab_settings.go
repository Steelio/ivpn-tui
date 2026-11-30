package ui

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ivpn/desktop-app/daemon/service/preferences"

	"github.com/swooski/ivpn-tui/internal/daemon"
)

func newSettingsTab() *form {
	f := newForm("Settings", settingsRows)
	f.extra = func(m *Model, w int) string {
		s := sMuted.Render("ivpn-tui " + m.version)
		if m.haveHello && m.hello.Version != "" {
			s += sMuted.Render("  ·  daemon " + m.hello.Version)
		}
		return s
	}
	return f
}

func ssids(nets []preferences.WiFiNetwork, trusted bool) []string {
	var out []string
	for _, n := range nets {
		if n.IsTrusted == trusted {
			out = append(out, n.SSID)
		}
	}
	return out
}

// withSSIDs replaces the trusted (or untrusted) networks with list.
func withSSIDs(nets []preferences.WiFiNetwork, trusted bool, list string) []preferences.WiFiNetwork {
	var out []preferences.WiFiNetwork
	seen := map[string]bool{}
	for _, s := range strings.Split(list, ",") {
		if s = strings.TrimSpace(s); s != "" && !seen[s] {
			seen[s] = true
			out = append(out, preferences.WiFiNetwork{SSID: s, IsTrusted: trusted})
		}
	}
	for _, n := range nets {
		if n.IsTrusted != trusted && !seen[n.SSID] {
			out = append(out, n)
		}
	}
	return out
}

func settingsRows(m *Model) []row {
	st := m.settings
	w := st.WiFi
	setWiFi := func(label string, mod func(p *preferences.WiFiParams)) func() tea.Cmd {
		return func() tea.Cmd {
			p := w
			p.Networks = append([]preferences.WiFiNetwork(nil), w.Networks...)
			mod(&p)
			return m.op(label, func(c *daemon.Client) error { return c.SetWiFi(p) }).cmd()
		}
	}
	toggle := func(label, help string, cur bool, mod func(p *preferences.WiFiParams, v bool)) row {
		return row{label: label, value: onOff(cur), help: help,
			activate: setWiFi(label, func(p *preferences.WiFiParams) { mod(p, !cur) })}
	}

	auto := st.IsAutoconnectOnLaunch || st.IsAutoconnectOnLaunchDaemon
	rows := []row{
		section("General"),
		{
			label: "Connect on startup",
			value: onOff(auto),
			help:  "Connect to the last server when the IVPN service starts (e.g. at boot).",
			activate: func() tea.Cmd {
				return m.op("Connect on startup", func(c *daemon.Client) error { return c.SetAutoconnect(!auto) }).cmd()
			},
		},
		{
			label: "Daemon logging",
			value: onOff(st.IsLogging),
			help:  "Write diagnostic logs (useful for IVPN support).",
			activate: func() tea.Cmd {
				return m.op("Logging", func(c *daemon.Client) error { return c.SetLogging(!st.IsLogging) }).cmd()
			},
		},
		section("Wi-Fi"),
		toggle("Connect on insecure Wi-Fi", "Connect automatically when joining an open (unencrypted) network.",
			w.ConnectVPNOnInsecureNetwork, func(p *preferences.WiFiParams, v bool) { p.ConnectVPNOnInsecureNetwork = v }),
		toggle("Trusted network rules", "Act automatically when joining trusted or untrusted networks (rules below).",
			w.TrustedNetworksControl, func(p *preferences.WiFiParams, v bool) { p.TrustedNetworksControl = v }),
	}

	trust := "no action"
	if w.DefaultTrustStatusTrusted != nil {
		trust = map[bool]string{true: "trusted", false: "untrusted"}[*w.DefaultTrustStatusTrusted]
	}
	cycleTrust := func(d int) func() tea.Cmd {
		return func() tea.Cmd {
			next := cycle([]string{"no action", "trusted", "untrusted"}, trust, d)
			return setWiFi("Default trust", func(p *preferences.WiFiParams) {
				switch next {
				case "trusted":
					t := true
					p.DefaultTrustStatusTrusted = &t
				case "untrusted":
					f := false
					p.DefaultTrustStatusTrusted = &f
				default:
					p.DefaultTrustStatusTrusted = nil
				}
			})()
		}
	}
	listRow := func(trusted bool) row {
		cur := strings.Join(ssids(w.Networks, trusted), ", ")
		val, label := cur, "Untrusted networks"
		if trusted {
			label = "Trusted networks"
		}
		if val == "" {
			val = sMuted.Render("none")
		}
		return row{
			label: label, value: val,
			help: "Enter edits the list of network names (SSIDs).",
			edit: &editSpec{
				prompt:      "Comma separated network names (SSIDs)",
				initial:     cur,
				placeholder: "HomeWiFi, Office",
				submit: func(v string) tea.Cmd {
					return setWiFi(label, func(p *preferences.WiFiParams) { p.Networks = withSSIDs(p.Networks, trusted, v) })()
				},
			},
		}
	}
	rules := []row{
		{label: "Unknown networks are", value: trust, help: "How networks not in either list are treated. ←→ to change.",
			activate: cycleTrust(1), left: cycleTrust(-1), right: cycleTrust(1)},
		listRow(true),
		listRow(false),
		section("On untrusted networks"),
		toggle("Connect VPN", "", w.Actions.UnTrustedConnectVpn, func(p *preferences.WiFiParams, v bool) { p.Actions.UnTrustedConnectVpn = v }),
		toggle("Enable firewall", "", w.Actions.UnTrustedEnableFirewall, func(p *preferences.WiFiParams, v bool) { p.Actions.UnTrustedEnableFirewall = v }),
		toggle("Block LAN", "", w.Actions.UnTrustedBlockLan, func(p *preferences.WiFiParams, v bool) { p.Actions.UnTrustedBlockLan = v }),
		section("On trusted networks"),
		toggle("Disconnect VPN", "", w.Actions.TrustedDisconnectVpn, func(p *preferences.WiFiParams, v bool) { p.Actions.TrustedDisconnectVpn = v }),
		toggle("Disable firewall", "", w.Actions.TrustedDisableFirewall, func(p *preferences.WiFiParams, v bool) { p.Actions.TrustedDisableFirewall = v }),
	}
	if !w.TrustedNetworksControl {
		for i := range rules {
			if rules[i].header == "" {
				rules[i].disabled = "Turn on trusted network rules first"
			}
		}
	}
	return append(rows, rules...)
}
