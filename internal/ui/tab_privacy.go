package ui

import (
	"fmt"
	"net"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ivpn/desktop-app/daemon/service/dns"
	service_types "github.com/ivpn/desktop-app/daemon/service/types"

	"github.com/Steelio/ivpn-tui/internal/daemon"
)

const maxDNS = 4

func newPrivacyTab() *form {
	f := newForm("Privacy", privacyRows)
	f.extra = func(m *Model, w int) string {
		if !m.isConnected() {
			return ""
		}
		// same precedence as the official CLI's status output
		label := sMuted.Render("DNS in use: ")
		if prio := m.dns.TempPrioritizedDns; !prio.IsEmpty() {
			return label + dnsAddrs(prio.Dns) + sMuted.Render("  set by "+prio.Description)
		}
		if at := m.dns.AntiTrackerStatus; at.Enabled {
			v := "IVPN AntiTracker"
			if at.Hardcore {
				v += " (hardcore)"
			}
			if at.AntiTrackerBlockListName != "" {
				v += sMuted.Render("  " + at.AntiTrackerBlockListName)
			}
			return label + v
		}
		if len(m.dns.Dns.Servers) == 0 {
			return label + "IVPN"
		}
		return label + dnsAddrs(m.dns.Dns)
	}
	return f
}

func dnsAddrs(d dns.DnsSettings) string {
	var addrs []string
	for _, s := range d.Servers {
		addrs = append(addrs, s.Address)
	}
	return strings.Join(addrs, ", ")
}

// applyDNS stores DNS + AntiTracker (and applies them to a live connection).
func (m *Model) applyDNS(label string, d dns.DnsSettings, at service_types.AntiTrackerMetadata) tea.Cmd {
	if c := m.needDefaults(); c != nil {
		return c
	}
	return m.op(label, func(c *daemon.Client) error { return c.SetDNS(d, at) }).
		okMsg(label + " saved").refetch().cmd()
}

func encName(e dns.DnsEncryption) string {
	switch e {
	case dns.EncryptionDnsOverHttps:
		return "DoH"
	case dns.EncryptionDnsOverTls:
		return "DoT"
	}
	return ""
}

func dnsString(s dns.DnsServerConfig) string {
	switch s.Encryption {
	case dns.EncryptionDnsOverHttps:
		return s.Address + " doh " + s.Template
	case dns.EncryptionDnsOverTls:
		return s.Address + " dot " + s.Template
	}
	return s.Address
}

// parseDNS reads "1.1.1.1", "1.1.1.1 doh https://…/dns-query" or "1.1.1.1 dot host".
func parseDNS(v string, ab struct{ doh, dot bool }) (dns.DnsServerConfig, error) {
	f := strings.Fields(v)
	var s dns.DnsServerConfig
	if len(f) == 0 {
		return s, fmt.Errorf("empty")
	}
	if net.ParseIP(f[0]) == nil {
		return s, fmt.Errorf("%q is not an IP address", f[0])
	}
	s.Address = f[0]
	switch {
	case len(f) == 1:
	case len(f) == 3 && strings.EqualFold(f[1], "doh"):
		if !ab.doh {
			return s, fmt.Errorf("DNS over HTTPS is not available on this system")
		}
		if !strings.HasPrefix(f[2], "https://") {
			return s, fmt.Errorf("DoH template must start with https://")
		}
		s.Encryption, s.Template = dns.EncryptionDnsOverHttps, f[2]
	case len(f) == 3 && strings.EqualFold(f[1], "dot"):
		if !ab.dot {
			return s, fmt.Errorf("DNS over TLS is not available on this system")
		}
		s.Encryption, s.Template = dns.EncryptionDnsOverTls, f[2]
	default:
		return s, fmt.Errorf(`use "IP", "IP doh https://…" or "IP dot hostname"`)
	}
	return s, nil
}

func privacyRows(m *Model) []row {
	p := m.defaults
	at := p.Metadata.AntiTracker
	manual := p.ManualDNS
	setAT := func(label string, n service_types.AntiTrackerMetadata) func() tea.Cmd {
		return func() tea.Cmd { return m.applyDNS(label, manual, n) }
	}

	rows := []row{section("AntiTracker")}
	on := at
	on.Enabled = !at.Enabled
	if !on.Enabled {
		on.Hardcore = false
	}
	rows = append(rows, row{
		label:    "AntiTracker",
		value:    onOff(at.Enabled),
		help:     "Blocks ads, trackers and malicious sites with IVPN's DNS. Overrides custom DNS.",
		activate: setAT("AntiTracker", on),
	})

	hc := at
	hc.Hardcore = !at.Hardcore
	hcRow := row{
		label:    "Hardcore mode",
		value:    onOff(at.Hardcore),
		help:     "Also blocks all Google and Facebook domains. Some sites will break.",
		activate: setAT("Hardcore mode", hc),
	}
	if !at.Enabled {
		hcRow.disabled = "Turn on AntiTracker first"
	}
	rows = append(rows, hcRow)

	var lists []string
	for _, s := range m.info.Config.AntiTrackerPlus.DnsServers {
		lists = append(lists, s.Name)
	}
	listName := at.AntiTrackerBlockListName
	listVal := listName
	if listVal == "" {
		listVal = "default"
	}
	cycleList := func(d int) func() tea.Cmd {
		return func() tea.Cmd {
			if len(lists) == 0 {
				return m.flash("No block lists from the daemon yet", true)
			}
			n := at
			n.AntiTrackerBlockListName = cycle(lists, listName, d)
			return setAT("Block list", n)()
		}
	}
	listRow := row{
		label:    "Block list",
		value:    listVal,
		activate: cycleList(1),
		left:     cycleList(-1),
		right:    cycleList(1),
	}
	for _, s := range m.info.Config.AntiTrackerPlus.DnsServers {
		if s.Name == listName {
			listRow.help = s.Description
		}
	}
	if listRow.help == "" {
		listRow.help = "Which block list AntiTracker uses. ←→ to change."
	}
	if !at.Enabled {
		listRow.disabled = "Turn on AntiTracker first"
	}
	rows = append(rows, listRow)

	// custom DNS
	ab := struct{ doh, dot bool }{m.hello.Dns.CanUseDnsOverHttps, m.hello.Dns.CanUseDnsOverTls}
	rows = append(rows, section("Custom DNS"))
	note := ""
	if at.Enabled {
		note = " Ignored while AntiTracker is on."
	}
	encHint := ""
	if ab.doh || ab.dot {
		encHint = ` Add "doh https://…" or "dot hostname" after the IP for encrypted DNS.`
	}
	withServers := func(srv []dns.DnsServerConfig) dns.DnsSettings {
		return dns.DnsSettings{Servers: srv}
	}
	for i, s := range manual.Servers {
		i := i
		val := s.Address
		if e := encName(s.Encryption); e != "" {
			val += sMuted.Render("  " + e + " " + s.Template)
		}
		rows = append(rows, row{
			label: fmt.Sprintf("DNS server %d", i+1),
			value: val,
			help:  "Enter edits; clear the text to remove it." + note,
			edit: &editSpec{
				prompt:  "IP address, optionally with encryption." + encHint + " Empty removes.",
				initial: dnsString(s),
				submit: func(v string) tea.Cmd {
					srv := append([]dns.DnsServerConfig(nil), manual.Servers...)
					if v == "" {
						srv = append(srv[:i], srv[i+1:]...)
						return m.applyDNS("Custom DNS", withServers(srv), at)
					}
					ns, err := parseDNS(v, ab)
					if err != nil {
						return m.flash(err.Error(), true)
					}
					srv[i] = ns
					return m.applyDNS("Custom DNS", withServers(srv), at)
				},
			},
		})
	}
	if len(manual.Servers) < maxDNS {
		rows = append(rows, row{
			label: "Add DNS server",
			value: sMuted.Render("+"),
			help:  "Use your own DNS servers instead of IVPN's (up to 4)." + note,
			edit: &editSpec{
				prompt:      "IP address, e.g. 9.9.9.9." + encHint,
				placeholder: "9.9.9.9",
				submit: func(v string) tea.Cmd {
					if v == "" {
						return nil
					}
					ns, err := parseDNS(v, ab)
					if err != nil {
						return m.flash(err.Error(), true)
					}
					srv := append(append([]dns.DnsServerConfig(nil), manual.Servers...), ns)
					return m.applyDNS("Custom DNS", withServers(srv), at)
				},
			},
		})
	}
	if len(manual.Servers) > 0 {
		rows = append(rows, row{
			label: "Reset to IVPN DNS",
			help:  "Remove all custom DNS servers.",
			activate: func() tea.Cmd {
				return m.applyDNS("Custom DNS", dns.DnsSettings{}, at)
			},
		})
	}
	return rows
}
