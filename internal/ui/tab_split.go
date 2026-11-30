package ui

import (
	"fmt"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/swooski/ivpn-tui/internal/daemon"
)

func newSplitTab() *form {
	f := newForm("Split tunnel", splitRows)
	f.extra = func(m *Model, w int) string {
		if !m.st.IsEnabled {
			return ""
		}
		if m.st.IsInversed {
			return sMuted.Render("Only apps launched below use the VPN; everything else goes direct.")
		}
		return sMuted.Render("Apps launched below bypass the VPN; everything else uses it.")
	}
	return f
}

func splitRows(m *Model) []row {
	st := m.st
	reason := st.NoFuncReason
	if reason == "" {
		reason = m.hello.DisabledFunctions.SplitTunnelError
	}
	if reason == "" && st.IsFunctionalityNotAvailable {
		reason = "Split tunneling is not available on this system"
	}
	set := func(label string, enabled, inv, anyDNS, noVPN bool) func() tea.Cmd {
		return func() tea.Cmd {
			return m.op(label, func(c *daemon.Client) error {
				return c.SetSplitTunnel(enabled, inv, anyDNS, noVPN)
			}).cmd()
		}
	}
	refresh := func() tea.Cmd {
		return m.op("Refresh", func(c *daemon.Client) error { return c.SplitTunnelStatus() }).cmd()
	}

	en := row{
		label:    "Split tunnel",
		value:    onOff(st.IsEnabled),
		help:     "Run chosen apps outside (or only inside) the VPN tunnel.",
		activate: set("Split tunnel", !st.IsEnabled, st.IsInversed, st.IsAnyDns, st.IsAllowWhenNoVpn),
	}
	mode := "apps bypass VPN"
	if st.IsInversed {
		mode = "only these apps use VPN"
	}
	inv := row{
		label:    "Mode",
		value:    mode,
		help:     "Exclude: listed apps skip the VPN. Inverse: only listed apps use the VPN.",
		activate: set("Split tunnel mode", st.IsEnabled, !st.IsInversed, st.IsAnyDns, st.IsAllowWhenNoVpn),
	}
	if e := m.hello.DisabledFunctions.SplitTunnelInverseError; e != "" {
		inv.disabled = e
	}
	anyDNS := row{
		label:    "Allow any DNS",
		value:    onOff(st.IsAnyDns),
		help:     "Inverse mode: let tunnelled apps use any DNS server, not only IVPN's.",
		activate: set("Allow any DNS", st.IsEnabled, st.IsInversed, !st.IsAnyDns, st.IsAllowWhenNoVpn),
	}
	noVPN := row{
		label:    "Allow when VPN is off",
		value:    onOff(st.IsAllowWhenNoVpn),
		help:     "Inverse mode: let these apps reach the internet directly while disconnected.",
		activate: set("Allow when VPN is off", st.IsEnabled, st.IsInversed, st.IsAnyDns, !st.IsAllowWhenNoVpn),
	}
	if !st.IsInversed {
		anyDNS.disabled = "Only applies in inverse mode"
		noVPN.disabled = anyDNS.disabled
	}

	launch := row{
		label: "Launch app",
		value: sMuted.Render("+"),
		help:  "Start a program inside the split tunnel (uses the `ivpn exclude` helper).",
		edit: &editSpec{
			prompt:      "Command to run, e.g. firefox or steam",
			placeholder: "firefox",
			submit: func(v string) tea.Cmd {
				if v == "" {
					return nil
				}
				later := tea.Tick(1500*time.Millisecond, func(time.Time) tea.Msg {
					return funcMsg(func(m *Model) tea.Cmd { return refresh() })
				})
				return m.op("Launch "+v, func(*daemon.Client) error { return daemon.SplitTunnelLaunch(v) }).
					okMsg("Launched " + v).after(later).cmd()
			},
		},
	}
	if !st.IsEnabled {
		launch.disabled = "Turn on split tunnel first"
	}

	rows := []row{section("Split tunnel"), en, inv, anyDNS, noVPN, section("Running apps"), launch}
	for _, a := range st.RunningApps {
		a := a
		name := a.ExtModifiedCmdLine
		if name == "" {
			name = a.Cmdline
		}
		if name == "" {
			name = a.Exe
		}
		rows = append(rows, row{
			label: fmt.Sprintf("pid %d", a.Pid),
			value: m.priv(name),
			help:  "Enter removes this process from the split tunnel (it keeps running, back in the VPN).",
			activate: func() tea.Cmd {
				return m.ask(fmt.Sprintf("Remove pid %d from the split tunnel?", a.Pid), func() tea.Cmd {
					return m.op("Remove app", func(c *daemon.Client) error { return c.SplitTunnelRemovePid(a.Pid) }).cmd()
				})
			},
		})
	}
	rows = append(rows, row{label: "Refresh list", activate: refresh})

	if reason != "" {
		for i := range rows {
			if rows[i].header == "" {
				rows[i].disabled = reason
			}
		}
	}
	return rows
}
