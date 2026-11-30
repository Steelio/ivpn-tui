package ui

import (
	"net"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/swooski/ivpn-tui/internal/daemon"
)

func newFirewallTab() *form {
	f := newForm("Firewall", firewallRows)
	f.extra = func(m *Model, w int) string {
		if m.fw.IsEnabled && !m.isConnected() {
			return sWarn.Render("Firewall is on and the VPN is off: only allowed traffic gets through.")
		}
		return ""
	}
	return f
}

// validExceptions checks a comma separated list of x.x.x.x[/xx] entries.
func validExceptions(s string) error {
	for _, e := range strings.Split(s, ",") {
		e = strings.TrimSpace(e)
		if e == "" {
			continue
		}
		if strings.Contains(e, "/") {
			if _, _, err := net.ParseCIDR(e); err != nil {
				return err
			}
		} else if net.ParseIP(e) == nil {
			return &net.ParseError{Type: "IP address", Text: e}
		}
	}
	return nil
}

func firewallRows(m *Model) []row {
	fw := m.fw
	set := func(label string, f func(c *daemon.Client) error) tea.Cmd {
		return m.op(label, f).cmd()
	}

	enabled := row{
		label: "Firewall (kill switch)",
		value: onOff(fw.IsEnabled),
		help:  "Blocks all traffic outside the VPN tunnel.",
		activate: func() tea.Cmd {
			on := !fw.IsEnabled
			return set("Firewall", func(c *daemon.Client) error { return c.SetFirewall(on) })
		},
	}
	if fw.IsPersistent && fw.IsEnabled {
		enabled.disabled = "Firewall is always-on; turn that off first"
	}

	rows := []row{
		section("Firewall"),
		enabled,
		{
			label: "Always-on",
			value: onOff(fw.IsPersistent),
			help:  "Keep the firewall on at all times, even before the daemon connects or after a reboot.",
			activate: func() tea.Cmd {
				on := !fw.IsPersistent
				do := func() tea.Cmd {
					return set("Always-on firewall", func(c *daemon.Client) error { return c.SetFirewallPersistent(on) })
				}
				if on {
					return m.ask("Block all non-VPN traffic at all times, including at boot?", do)
				}
				return do()
			},
		},
		section("Exceptions"),
		{
			label: "Allow LAN",
			value: onOff(fw.IsAllowLAN),
			help:  "Let local network devices (printers, NAS) through while the firewall is on.",
			activate: func() tea.Cmd {
				on := !fw.IsAllowLAN
				return set("Allow LAN", func(c *daemon.Client) error { return c.SetAllowLAN(on) })
			},
		},
	}
	mc := row{
		label: "Allow LAN multicast",
		value: onOff(fw.IsAllowMulticast),
		help:  "Needed for some local discovery (mDNS, casting).",
		activate: func() tea.Cmd {
			on := !fw.IsAllowMulticast
			return set("Allow multicast", func(c *daemon.Client) error { return c.SetAllowMulticast(on) })
		},
	}
	if !fw.IsAllowLAN {
		mc.disabled = "Turn on Allow LAN first"
	}
	exc := fw.UserExceptions
	excVal := m.priv(exc)
	if excVal == "" {
		excVal = sMuted.Render("none")
	}
	rows = append(rows, mc,
		row{
			label: "Allow IVPN servers",
			value: onOff(fw.IsAllowApiServers),
			help:  "Allow access to IVPN servers (login, server list) while the firewall blocks everything else.",
			activate: func() tea.Cmd {
				on := !fw.IsAllowApiServers
				return set("Allow IVPN servers", func(c *daemon.Client) error { return c.SetAllowAPIServers(on) })
			},
		},
		row{
			label: "Allowed IPs / subnets",
			value: excVal,
			help:  "Addresses always reachable outside the tunnel. Enter edits; empty clears.",
			edit: &editSpec{
				prompt:      "Comma separated IPs or subnets, e.g. 192.168.1.10, 10.0.0.0/8",
				initial:     exc,
				placeholder: "192.168.1.10, 10.0.0.0/8",
				submit: func(v string) tea.Cmd {
					if err := validExceptions(v); err != nil {
						return m.flash("Invalid entry: "+err.Error(), true)
					}
					return m.op("Firewall exceptions", func(c *daemon.Client) error { return c.SetFirewallExceptions(v) }).
						okMsg("Exceptions saved").cmd()
				},
			},
		})
	return rows
}
