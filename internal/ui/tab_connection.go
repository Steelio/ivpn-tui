package ui

import (
	"fmt"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	apitypes "github.com/ivpn/desktop-app/daemon/api/types"
	"github.com/ivpn/desktop-app/daemon/obfsproxy"
	service_types "github.com/ivpn/desktop-app/daemon/service/types"
	"github.com/ivpn/desktop-app/daemon/v2r"
	"github.com/ivpn/desktop-app/daemon/vpn"

	"github.com/swooski/ivpn-tui/internal/connect"
	"github.com/swooski/ivpn-tui/internal/daemon"
)

// saveParams stores p as the daemon's default connection settings.
//
// While connected the daemon parks new params and applies them only after
// the connection ends, still reporting the old ones meanwhile. So in that
// case we keep p as pending and show it locally; the next connect (or
// "Reconnect now") uses it.
func (m *Model) saveParams(label string, p service_types.ConnectionParams) tea.Cmd {
	if m.isConnected() || m.isBusyConnecting() {
		pp := p
		m.pending, m.defaults = &pp, p
		return m.op(label, func(c *daemon.Client) error { return c.SaveDefaultParams(p) }).
			okMsg(label + " saved; applies on next connect").cmd()
	}
	return m.op(label, func(c *daemon.Client) error { return c.SaveDefaultParams(p) }).
		okMsg(label + " saved").refetch().cmd()
}

// needDefaults guards edits that would otherwise overwrite settings we have
// not loaded yet.
func (m *Model) needDefaults() tea.Cmd {
	if !m.haveDefaults {
		return m.flash("Still loading settings from the daemon", true)
	}
	return nil
}

// ---- ports ------------------------------------------------------------------------

type portChoice struct {
	tcp  bool
	port int
}

func (p portChoice) String() string {
	proto := "UDP"
	if p.tcp {
		proto = "TCP"
	}
	return fmt.Sprintf("%s %d", proto, p.port)
}

func portList(info apitypes.ServersInfoResponse, t vpn.Type) (fixed []portChoice, ranges []apitypes.PortInfo) {
	src := info.Config.Ports.OpenVPN
	if t == vpn.WireGuard {
		src = info.Config.Ports.WireGuard
	}
	for _, p := range src {
		switch {
		case p.Port > 0:
			fixed = append(fixed, portChoice{tcp: strings.EqualFold(p.Type, "TCP"), port: p.Port})
		case p.Range.Min > 0:
			ranges = append(ranges, p)
		}
	}
	return
}

func currentPort(p service_types.ConnectionParams) portChoice {
	port, tcp := p.Port()
	return portChoice{tcp: tcp, port: port}
}

func setPort(p *service_types.ConnectionParams, c portChoice) {
	proto := 0
	if c.tcp {
		proto = 1
	}
	if p.VpnType == vpn.WireGuard {
		p.WireGuardParameters.Port.Port, p.WireGuardParameters.Port.Protocol = c.port, proto
	} else {
		p.OpenVpnParameters.Port.Port, p.OpenVpnParameters.Port.Protocol = c.port, proto
	}
}

// parsePort accepts "2049", "udp 2049", "tcp:443".
func parsePort(s string, defTCP bool) (portChoice, error) {
	s = strings.ToLower(strings.NewReplacer(":", " ", "/", " ").Replace(s))
	f := strings.Fields(s)
	c := portChoice{tcp: defTCP}
	if len(f) == 2 {
		switch f[0] {
		case "tcp":
			c.tcp = true
		case "udp":
			c.tcp = false
		default:
			return c, fmt.Errorf("use UDP or TCP, e.g. \"udp 2049\"")
		}
		f = f[1:]
	}
	if len(f) != 1 {
		return c, fmt.Errorf("enter a port such as \"udp 2049\"")
	}
	n, err := strconv.Atoi(f[0])
	if err != nil || n < 1 || n > 65535 {
		return c, fmt.Errorf("%q is not a valid port", f[0])
	}
	c.port = n
	return c, nil
}

func portAllowed(c portChoice, fixed []portChoice, ranges []apitypes.PortInfo) bool {
	for _, f := range fixed {
		if f == c {
			return true
		}
	}
	for _, r := range ranges {
		if strings.EqualFold(r.Type, "TCP") == c.tcp && c.port >= r.Range.Min && c.port <= r.Range.Max {
			return true
		}
	}
	return false
}

// ---- obfuscation ----------------------------------------------------------------

type obfsChoice struct {
	name  string
	v2ray v2r.V2RayTransportType
	obfs  obfsproxy.Config
}

func obfsChoices(t vpn.Type) []obfsChoice {
	c := []obfsChoice{{name: "none"}}
	if t == vpn.OpenVPN {
		c = append(c,
			obfsChoice{name: "obfs4", obfs: obfsproxy.Config{Version: obfsproxy.OBFS4}},
			obfsChoice{name: "obfs4 IAT1", obfs: obfsproxy.Config{Version: obfsproxy.OBFS4, Obfs4Iat: obfsproxy.Obfs4IatOn}},
			obfsChoice{name: "obfs4 IAT2 (paranoid)", obfs: obfsproxy.Config{Version: obfsproxy.OBFS4, Obfs4Iat: obfsproxy.Obfs4IatOnParanoid}},
			obfsChoice{name: "obfs3", obfs: obfsproxy.Config{Version: obfsproxy.OBFS3}},
		)
	}
	return append(c,
		obfsChoice{name: "V2Ray (VMess/QUIC)", v2ray: v2r.QUIC},
		obfsChoice{name: "V2Ray (VMess/TCP)", v2ray: v2r.TCP})
}

func currentObfs(p service_types.ConnectionParams) int {
	for i, c := range obfsChoices(p.VpnType) {
		if p.VpnType == vpn.WireGuard {
			if c.v2ray == p.WireGuardParameters.V2RayProxy {
				return i
			}
		} else if c.v2ray == p.OpenVpnParameters.V2RayProxy &&
			(c.v2ray != v2r.None || c.obfs == p.OpenVpnParameters.Obfs4proxy) {
			return i
		}
	}
	return 0
}

func setObfs(p *service_types.ConnectionParams, c obfsChoice) {
	if p.VpnType == vpn.WireGuard {
		p.WireGuardParameters.V2RayProxy = c.v2ray
		return
	}
	p.OpenVpnParameters.V2RayProxy = c.v2ray
	p.OpenVpnParameters.Obfs4proxy = c.obfs
}

// ---- tab --------------------------------------------------------------------------

func newConnectionTab() *form {
	return newForm("Connection", connectionRows)
}

func connectionRows(m *Model) []row {
	p := m.defaults
	t := p.VpnType
	dis := m.hello.DisabledFunctions
	var rows []row

	if m.pending != nil && m.isConnected() {
		rows = append(rows, section("Pending changes"), row{
			label: "Reconnect now to apply",
			value: sWarn.Render("● changes not active yet"),
			help:  "Settings changed while connected take effect on the next connection.",
			activate: func() tea.Cmd {
				return m.reconnectWithExit()
			},
		})
	}

	rows = append(rows, section("Protocol"))
	protoRow := row{
		label: "VPN protocol",
		value: sBold.Render(protoName(t)),
		help:  "WireGuard is faster and recommended. Switching keeps your location.",
		activate: func() tea.Cmd {
			if c := m.needDefaults(); c != nil {
				return c
			}
			next := vpn.OpenVPN
			if t == vpn.OpenVPN {
				next = vpn.WireGuard
			}
			if next == vpn.WireGuard && dis.WireGuardError != "" {
				return m.flash(dis.WireGuardError, true)
			}
			if next == vpn.OpenVPN && dis.OpenVPNError != "" {
				return m.flash(dis.OpenVPNError, true)
			}
			np, err := connect.SwitchProtocol(p, m.info, next)
			if err != nil {
				return m.flash(err.Error(), true)
			}
			return m.saveParams("Protocol", np)
		},
	}
	rows = append(rows, protoRow)

	// port
	fixed, ranges := portList(m.info, t)
	cur := currentPort(p)
	portVal := cur.String()
	if cur.port == 0 {
		portVal = "default"
	}
	if m.multihop {
		portVal += sMuted.Render("  (multi-hop uses its own ports)")
	}
	cyclePort := func(d int) func() tea.Cmd {
		return func() tea.Cmd {
			if c := m.needDefaults(); c != nil {
				return c
			}
			if len(fixed) == 0 {
				return m.flash("No port list from the daemon yet", true)
			}
			np := p
			setPort(&np, cycle(fixed, cur, d))
			return m.saveParams("Port", np)
		}
	}
	rangeHelp := ""
	for _, r := range ranges {
		rangeHelp += fmt.Sprintf(" %s %d-%d", r.Type, r.Range.Min, r.Range.Max)
	}
	help := "←→ cycles the standard ports; enter types any allowed port."
	if rangeHelp != "" {
		help += " Custom ranges:" + rangeHelp
	}
	rows = append(rows, row{
		label: "Port",
		value: portVal,
		help:  help,
		left:  cyclePort(-1),
		right: cyclePort(1),
		edit: &editSpec{
			prompt:      "Port, e.g. \"udp 2049\" or \"tcp 443\"." + rangeHelp,
			initial:     strings.ToLower(cur.String()),
			placeholder: "udp 2049",
			submit: func(v string) tea.Cmd {
				if v == "" {
					return nil
				}
				c, err := parsePort(v, cur.tcp)
				if err != nil {
					return m.flash(err.Error(), true)
				}
				if t == vpn.WireGuard && c.tcp {
					return m.flash("WireGuard ports are UDP (use V2Ray/TCP obfuscation for TCP)", true)
				}
				if !portAllowed(c, fixed, ranges) {
					return m.flash(c.String()+" is not an allowed port", true)
				}
				np := p
				setPort(&np, c)
				return m.saveParams("Port", np)
			},
		},
	})

	// obfuscation
	choices := obfsChoices(t)
	oi := currentObfs(p)
	cycleObfs := func(d int) func() tea.Cmd {
		return func() tea.Cmd {
			if c := m.needDefaults(); c != nil {
				return c
			}
			next := choices[(oi+d+len(choices))%len(choices)]
			np := p
			setObfs(&np, next)
			return m.saveParams("Obfuscation", np)
		}
	}
	obfsRow := row{
		label:    "Obfuscation",
		value:    choices[oi].name,
		help:     "Disguises VPN traffic on networks that block it. Slower; use only when needed.",
		activate: cycleObfs(1),
		left:     cycleObfs(-1),
		right:    cycleObfs(1),
	}
	if dis.V2RayError != "" && (t == vpn.WireGuard || dis.ObfsproxyError != "") {
		obfsRow.disabled = dis.V2RayError
	}
	rows = append(rows, obfsRow)

	if t == vpn.WireGuard {
		mtu := p.WireGuardParameters.Mtu
		mtuVal := "default"
		if mtu > 0 {
			mtuVal = strconv.Itoa(mtu)
		}
		rows = append(rows, row{
			label: "MTU",
			value: mtuVal,
			help:  "Leave at default unless you have connection problems. Range 1280-65535; empty = default.",
			edit: &editSpec{
				prompt:      "MTU (1280-65535), empty for default",
				initial:     map[bool]string{true: strconv.Itoa(mtu), false: ""}[mtu > 0],
				placeholder: "default",
				submit: func(v string) tea.Cmd {
					if c := m.needDefaults(); c != nil {
						return c
					}
					n := 0
					if v != "" {
						var err error
						n, err = strconv.Atoi(v)
						if err != nil || n < 1280 || n > 65535 {
							return m.flash("MTU must be between 1280 and 65535", true)
						}
					}
					np := p
					np.WireGuardParameters.Mtu = n
					return m.saveParams("MTU", np)
				},
			},
		})
	}

	rows = append(rows, section("Multi-hop"))
	rows = append(rows, row{
		label: "Multi-hop",
		value: onOff(m.multihop),
		help:  "Route traffic through two servers in different countries.",
		activate: func() tea.Cmd {
			if !m.multihop {
				m.multihop = true
				return m.flash("Multi-hop on: pick an exit on the Servers screen (press x)", false)
			}
			m.multihop, m.exit = false, connect.Target{}
			if !p.IsMultiHop() {
				return nil
			}
			// store single-hop params so the choice survives a restart
			entry, _ := connect.Current(p, m.info)
			if entry.IsZero() {
				return nil
			}
			np, err := connect.Build(p, m.info, t, entry, connect.Target{})
			if err != nil {
				return m.flash(err.Error(), true)
			}
			return m.saveParams("Multi-hop", np)
		},
	})
	exitVal := sMuted.Render("not chosen")
	if !m.exit.IsZero() {
		exitVal = m.exit.Gateway
		if tr := m.trees[t]; tr != nil {
			if c := tr.City(m.exit.Gateway); c != nil {
				exitVal = c.Name + sMuted.Render(", "+c.Country.Name)
			}
		}
		if m.exit.Hostname != "" {
			exitVal += sMuted.Render("  (" + m.exit.Hostname + ")")
		}
	}
	exitRow := row{
		label: "Exit server",
		value: m.priv(exitVal),
		help:  "Enter opens the server list in exit-picking mode.",
		activate: func() tea.Cmd {
			m.active = tabServers
			if sp, ok := m.tabs[tabServers].(*serverPicker); ok {
				sp.pickExit = true
			}
			return nil
		},
	}
	if !m.multihop {
		exitRow.disabled = "Turn on multi-hop first"
	}
	rows = append(rows, exitRow)

	rows = append(rows, section("IPv6"))
	rows = append(rows, row{
		label: "IPv6 inside tunnel",
		value: onOff(p.IPv6),
		help:  "Prefer servers that give the tunnel an IPv6 address.",
		activate: func() tea.Cmd {
			if c := m.needDefaults(); c != nil {
				return c
			}
			np := p
			np.IPv6 = !p.IPv6
			if !np.IPv6 {
				np.IPv6Only = false
			}
			return m.saveParams("IPv6", np)
		},
	})
	v6only := row{
		label: "IPv6-only servers",
		value: onOff(p.IPv6Only),
		help:  "Use only servers that support IPv6.",
		activate: func() tea.Cmd {
			if c := m.needDefaults(); c != nil {
				return c
			}
			np := p
			np.IPv6Only = !p.IPv6Only
			return m.saveParams("IPv6-only", np)
		},
	}
	if !p.IPv6 {
		v6only.disabled = "Turn on IPv6 inside tunnel first"
	}
	rows = append(rows, v6only)
	return rows
}
