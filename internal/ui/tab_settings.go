package ui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ivpn/desktop-app/daemon/service/preferences"

	"github.com/swooski/ivpn-tui/internal/daemon"
	"github.com/swooski/ivpn-tui/internal/desktop"
	"github.com/swooski/ivpn-tui/internal/instance"
)

func newSettingsTab() *form {
	f := newForm("Settings", nil)
	f.rows = func(m *Model) []row {
		return append(append(securityRows(m, f), appearanceRows(m)...), settingsRows(m)...)
	}
	f.extra = func(m *Model, w int) string {
		s := sMuted.Render("ivpn-tui " + m.version)
		if m.haveHello && m.hello.Version != "" {
			s += sMuted.Render("  ·  daemon " + m.hello.Version)
		}
		return s
	}
	return f
}

// eaaWarnings lists features that stop working in the background once EAA
// is on (the daemon cannot act without the password).
func eaaWarnings(m *Model) []string {
	var w []string
	st := m.settings
	if st.IsAutoconnectOnLaunch && st.IsAutoconnectOnLaunchDaemon {
		w = append(w, "connect on startup won't run")
	}
	if st.WiFi.CanApplyInBackground && (st.WiFi.TrustedNetworksControl || st.WiFi.ConnectVPNOnInsecureNetwork) {
		w = append(w, "Wi-Fi rules won't apply")
	}
	return w
}

func securityRows(m *Model, f *form) []row {
	on := m.hello.ParanoidMode.IsEnabled
	enable := func(first string) tea.Cmd {
		f.startEdit(&editSpec{
			prompt: "Type the password again to confirm",
			secret: true,
			submit: func(second string) tea.Cmd {
				if second != first {
					return m.flash("Passwords do not match", true)
				}
				return m.op("Enhanced App Authentication", func(c *daemon.Client) error { return c.SetEAAPassword(first) }).
					okMsg("EAA on: other apps can no longer control the VPN without the password").cmd()
			},
		})
		return nil
	}
	eaa := row{
		label: "App authentication (EAA)",
		value: onOff(on),
		help: "Requires a password before any app (including this one) can change the VPN or firewall. " +
			"Stops other programs on this computer from turning your protection off.",
	}
	if on {
		eaa.activate = func() tea.Cmd {
			return m.ask("Turn off Enhanced App Authentication?\nAny local program will be able to control the VPN again.", func() tea.Cmd {
				return m.op("Enhanced App Authentication", func(c *daemon.Client) error { return c.SetEAAPassword("") }).
					okMsg("EAA off").cmd()
			})
		}
	} else {
		prompt := "New EAA password (you will need it for every change)"
		if w := eaaWarnings(m); len(w) > 0 {
			prompt += ". Note: " + strings.Join(w, ", ") + " while EAA is on"
		}
		eaa.edit = &editSpec{
			prompt: prompt,
			secret: true,
			submit: func(v string) tea.Cmd {
				if v == "" {
					return nil
				}
				if len(v) < 8 {
					return m.flash("Use at least 8 characters", true)
				}
				return enable(v)
			},
		}
	}

	lockOpts := []int{5, 10, 30, -1}
	lockName := func(n int) string {
		if n < 0 {
			return "never"
		}
		return fmt.Sprintf("%d minutes", n)
	}
	cur := m.cfg.EAALockAfter()
	cycleLock := func(d int) func() tea.Cmd {
		return func() tea.Cmd {
			m.cfg.EAALockMinutes = cycle(lockOpts, cur, d)
			_ = m.cfg.Save()
			return nil
		}
	}
	lock := row{
		label:    "Forget EAA password after",
		value:    lockName(cur) + sMuted.Render(" idle"),
		help:     "How long this app remembers your EAA password without a key press. L locks immediately.",
		activate: cycleLock(1), left: cycleLock(-1), right: cycleLock(1),
	}
	if !on {
		lock.disabled = "Only applies when app authentication is on"
	}

	ping := row{
		label: "Ping servers at startup",
		value: onOff(!m.cfg.NoAutoPing),
		help:  "Measures latency to every server when the app starts (from your real IP while disconnected). Off: press p on the Servers screen when you want it.",
		activate: func() tea.Cmd {
			m.cfg.NoAutoPing = !m.cfg.NoAutoPing
			_ = m.cfg.Save()
			return nil
		},
	}
	hide := row{
		label:    "Hide IPs and locations",
		value:    onOff(m.cfg.HideSensitive),
		help:     "Masks addresses, locations and server names on screen, for screen sharing. Shortcut: H on any screen.",
		activate: m.toggleHidden,
	}
	return append([]row{section("Security"), eaa, lock, section("This app"), hide, ping}, desktopRows(m)...)
}

// desktopRows manage the tray icon and app-menu entry.
func desktopRows(m *Model) []row {
	autostart := desktop.AutostartEnabled()
	trayUp := instance.Running(instance.Tray)
	startTray := func() tea.Cmd {
		if instance.Running(instance.Tray) {
			return nil
		}
		if err := desktop.StartDetached("tray"); err != nil {
			return m.flash("Could not start the tray: "+err.Error(), true)
		}
		return m.flash("Tray icon started", false)
	}
	trayVal := sMuted.Render("not running")
	if trayUp {
		trayVal = sGood.Render("● running")
	}
	trayRow := row{
		label: "Tray icon", value: trayVal,
		help:     "A shield in the system tray with status and quick actions. Left-click opens this app. Enter starts it now.",
		activate: startTray,
	}
	if trayUp {
		trayRow.help = "Running. Quit it from its own menu (the VPN stays as it is)."
		trayRow.activate = nil
	}
	menuOn := desktop.MenuEntryEnabled()
	return []row{
		trayRow,
		{
			label: "Tray icon at login", value: onOff(autostart),
			help: "Start the tray icon when you log in (" + desktop.AutostartPath() + ").",
			activate: func() tea.Cmd {
				if err := desktop.SetAutostart(!autostart); err != nil {
					return m.flash(err.Error(), true)
				}
				if !autostart {
					return tea.Batch(m.flash("Tray icon will start at login", false), startTray())
				}
				return m.flash("Tray icon won't start at login", false)
			},
		},
		{
			label: "App menu entry", value: onOff(menuOn),
			help: "Show ivpn-tui in your application menu; it opens in a terminal by itself.",
			activate: func() tea.Cmd {
				if err := desktop.SetMenuEntry(!menuOn); err != nil {
					return m.flash(err.Error(), true)
				}
				if !menuOn {
					return m.flash("Added to the application menu", false)
				}
				return m.flash("Removed from the application menu", false)
			},
		},
	}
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
		val, label := m.priv(cur), "Untrusted networks"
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
