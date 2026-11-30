package ui

import (
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/ivpn/desktop-app/daemon/vpn"

	"github.com/Steelio/ivpn-tui/internal/connect"
	"github.com/Steelio/ivpn-tui/internal/daemon"
)

type dashboard struct{}

func newDashboard() *dashboard { return &dashboard{} }

func (d *dashboard) title() string   { return "Dashboard" }
func (d *dashboard) capturing() bool { return false }

func (d *dashboard) hints(m *Model) []string {
	h := []string{keyHint("enter", connectVerb(m)), keyHint("s", "servers")}
	if m.isConnected() {
		if m.conn.connected.IsPaused {
			h = append(h, keyHint("r", "resume"))
		} else {
			h = append(h, keyHint("p/P", "pause 5m/1h"))
		}
	}
	h = append(h, keyHint("f", "firewall"), keyHint("i", "leak check"))
	return h
}

func (d *dashboard) update(m *Model, k tea.KeyMsg) tea.Cmd {
	switch k.String() {
	case "enter", " ":
		return m.toggleConnection()
	case "s":
		m.active = tabServers
	case "f":
		on := !m.fw.IsEnabled
		if !on && m.fw.IsPersistent {
			return m.flash("Firewall is always-on; change it on the Firewall screen", true)
		}
		return m.op("Firewall", func(c *daemon.Client) error { return c.SetFirewall(on) }).cmd()
	case "p", "P":
		if !m.isConnected() || m.conn.connected.IsPaused {
			return nil
		}
		dur := 5 * time.Minute
		if k.String() == "P" {
			dur = time.Hour
		}
		return m.ask(fmt.Sprintf("Pause the VPN for %s?\nTraffic is not protected by the VPN until it resumes.", shortDur(dur)), func() tea.Cmd {
			return m.op("Pause", func(c *daemon.Client) error { return c.Pause(dur) }).
				okMsg(fmt.Sprintf("Paused for %s", shortDur(dur))).cmd()
		})
	case "i":
		return m.leakCheck()
	case "r":
		if m.isConnected() && m.conn.connected.IsPaused {
			return m.op("Resume", func(c *daemon.Client) error { return c.Pause(0) }).okMsg("Resumed").cmd()
		}
	}
	return nil
}

func shortDur(d time.Duration) string {
	d = d.Round(time.Second)
	h, mnt, s := int(d.Hours()), int(d.Minutes())%60, int(d.Seconds())%60
	switch {
	case h > 0:
		return fmt.Sprintf("%dh %02dm", h, mnt)
	case mnt > 0:
		return fmt.Sprintf("%dm %02ds", mnt, s)
	default:
		return fmt.Sprintf("%ds", s)
	}
}

func kv(k, v string) string {
	return sMuted.Render(fmt.Sprintf("%-14s", k)) + v
}

func (d *dashboard) view(m *Model, w, h int) string {
	var big, border string
	var lines []string

	switch {
	case m.isConnected() && m.conn.connected.IsPaused:
		big, border = sWarn.Render("❚❚  PAUSED"), "warn"
	case m.isConnected():
		big, border = sGood.Render("●  CONNECTED"), "good"
	case m.isBusyConnecting():
		big, border = sWarn.Render(m.spin.View()+"  "+strings.ToUpper(m.conn.state.String())+"…"), "warn"
	default:
		big, border = sBad.Render("○  DISCONNECTED"), "bad"
	}
	big = lipgloss.NewStyle().Bold(true).Render(big)

	if m.isConnected() {
		r := m.conn.connected
		if host := m.connectedHost(); host != nil {
			lines = append(lines, kv("Location", m.priv(sBold.Render(host.City.Name)+sMuted.Render(", "+host.City.Country.Name))))
			lines = append(lines, kv("Server", m.priv(host.Hostname)))
		} else {
			lines = append(lines, kv("Server", m.priv(r.ServerIP)))
		}
		if r.ExitHostname != "" {
			exit := r.ExitHostname
			if t := m.trees[vpn.Type(r.VpnType)]; t != nil {
				if x := t.Host(r.ExitHostname); x != nil {
					exit = sBold.Render(x.City.Name) + sMuted.Render(", "+x.City.Country.Name+"  ("+x.Hostname+")")
				}
			}
			lines = append(lines, kv("Exit (multi-hop)", m.priv(exit)))
		}
		transport := "UDP"
		if r.IsTCP {
			transport = "TCP"
		}
		proto := fmt.Sprintf("%s · %s %d", protoName(vpn.Type(r.VpnType)), transport, r.ServerPort)
		if r.Mtu > 0 {
			proto += fmt.Sprintf(" · MTU %d", r.Mtu)
		}
		lines = append(lines, kv("Protocol", proto))
		if vpn.Type(r.VpnType) == vpn.WireGuard {
			pq := sWarn.Render("○ off") + sMuted.Render("  (regenerate keys on the Account screen)")
			if m.hello.Session.WgUsePresharedKey {
				pq = sGood.Render("● on") + sMuted.Render("  quantum-resistant key exchange")
			}
			lines = append(lines, kv("Post-quantum", pq))
		}
		lines = append(lines, kv("Server IP", m.priv(r.ServerIP)))
		ip := r.ClientIP
		if r.ClientIPv6 != "" {
			ip += sMuted.Render("  " + r.ClientIPv6)
		}
		lines = append(lines, kv("Tunnel IP", m.priv(ip)))
		if r.TimeSecFrom1970 > 0 {
			since := time.Unix(r.TimeSecFrom1970, 0)
			lines = append(lines, kv("Connected", shortDur(time.Since(since))+sMuted.Render("  since "+since.Format("15:04"))))
		}
		if r.IsPaused {
			if t, err := time.Parse(time.RFC3339, r.PausedTill); err == nil {
				lines = append(lines, kv("Resumes in", sWarn.Render(shortDur(time.Until(t)))))
			}
		}
	} else {
		if m.conn.lastErr != "" {
			lines = append(lines, kv("Last error", m.priv(sBad.Render(m.conn.lastErr))), "")
		}
		entry, exit := connect.Current(m.defaults, m.info)
		next := sMuted.Render("none yet: pick one on the Servers screen")
		if !entry.IsZero() {
			if t := m.trees[m.defaults.VpnType]; t != nil {
				if c := t.City(entry.Gateway); c != nil {
					next = sBold.Render(c.Name) + sMuted.Render(", "+c.Country.Name)
					if entry.Hostname != "" {
						next += sMuted.Render("  (" + entry.Hostname + ")")
					}
				}
			}
			if m.multihop && !exit.IsZero() {
				if c := m.trees[m.defaults.VpnType].City(exit.Gateway); c != nil {
					next += sMuted.Render("  →  ") + sBold.Render(c.Name)
				}
			}
		}
		lines = append(lines, kv("Next server", m.priv(next)))
		lines = append(lines, kv("Protocol", protoName(m.defaults.VpnType)))
	}

	lines = append(lines, "")
	if m.geo.checking > 0 || m.geo.v4 != nil || m.geo.v6 != nil {
		lines = append(lines, kv("Public IPv4", m.geoLine(m.geo.v4, false)), kv("Public IPv6", m.geoLine(m.geo.v6, true)),
			kv("DNS", m.dnsLine()), "")
	} else {
		lines = append(lines, kv("Leak check", sMuted.Render("press ")+sKey.Render("i")+sMuted.Render(" to see what websites see")), "")
	}
	fw := onOff(m.fw.IsEnabled)
	if m.fw.IsPersistent {
		fw += sMuted.Render("  always-on")
	}
	if m.fw.IsAllowLAN {
		fw += sMuted.Render("  LAN allowed")
	}
	lines = append(lines, kv("Firewall", fw))
	at := m.defaults.Metadata.AntiTracker
	atv := onOff(at.Enabled)
	if at.Enabled && at.AntiTrackerBlockListName != "" {
		atv += sMuted.Render("  " + at.AntiTrackerBlockListName)
	}
	lines = append(lines, kv("AntiTracker", atv))
	st := onOff(m.st.IsEnabled)
	if m.st.IsEnabled {
		mode := "excluded apps bypass VPN"
		if m.st.IsInversed {
			mode = "only listed apps use VPN"
		}
		st += sMuted.Render(fmt.Sprintf("  %s, %d running", mode, len(m.st.RunningApps)))
	}
	lines = append(lines, kv("Split tunnel", st))

	if m.haveHello && !m.loggedIn() {
		lines = append(lines, "", sWarn.Render("Not logged in.")+sMuted.Render(" Press ")+sKey.Render("7")+sMuted.Render(" to log in."))
	}

	color := map[string]lipgloss.TerminalColor{"good": cGood, "warn": cWarn, "bad": cBad}[border]
	content := big + "\n\n" + strings.Join(lines, "\n")
	cardW := dashCardWidth(m.cfg.DashboardWidth, lipgloss.Width(content)+sCard.GetHorizontalPadding(), w)
	card := sCard.BorderForeground(color).Width(cardW).Render(content)

	action := "enter  connect"
	if m.isConnected() || m.isBusyConnecting() {
		action = "enter  disconnect"
	}
	btn := button(color, action)

	return lipgloss.Place(w, h, lipgloss.Center, lipgloss.Center,
		lipgloss.JoinVertical(lipgloss.Center, card, "", btn))
}

// Dashboard card widths offered in Settings: 0 = fit the content, -1 = full.
var dashWidths = []int{0, 64, 80, 100, 120, -1}

func dashWidthName(n int) string {
	switch {
	case n == 0:
		return "fit content"
	case n < 0:
		return "full width"
	}
	return fmt.Sprintf("%d columns", n)
}

// dashCardWidth is the card's width (padding included, border excluded) for
// the configured setting, the content's natural width and the screen width.
func dashCardWidth(setting, natural, screenW int) int {
	const minAuto = 64
	maxW := screenW - 4 // border plus a one-column margin on each side
	w := setting
	switch {
	case setting < 0:
		w = maxW
	case setting == 0:
		w = max(natural, minAuto)
	}
	return max(min(w, maxW), 20)
}
