package ui

import (
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	apitypes "github.com/ivpn/desktop-app/daemon/api/types"
	"github.com/ivpn/desktop-app/daemon/vpn"

	"github.com/Steelio/ivpn-tui/internal/daemon"
)

var rotationDays = []int64{1, 3, 7, 14, 30}

func newAccountTab() *form {
	f := newForm("Account", nil)
	f.rows = func(m *Model) []row { return accountRows(m, f) }
	return f
}

// maskID hides the account ID completely: it is the only login credential,
// so even a few characters shown would weaken it. Only the format remains.
func maskID(id string) string {
	if strings.HasPrefix(id, "i-") {
		return "i-••••-••••-••••"
	}
	return "••••••••••••"
}

func refreshHello(m *Model) tea.Cmd {
	c := m.client
	if c == nil {
		return nil
	}
	return func() tea.Msg { _ = c.RefreshHello(); return nil }
}

// login runs SessionNew and follows up on 2FA and device-limit answers.
func login(m *Model, f *form, id string, force bool, totp string) tea.Cmd {
	c := m.client
	if c == nil {
		return m.flash("Not connected to the IVPN daemon", true)
	}
	m.busy = "Logging in"
	return func() tea.Msg {
		res, err := c.Login(id, force, totp)
		return funcMsg(func(m *Model) tea.Cmd {
			m.busy = ""
			if err != nil {
				return m.flash("Login failed: "+cleanErr(err), true)
			}
			switch res.APIStatus {
			case apitypes.CodeSuccess:
				return tea.Batch(m.flash("Logged in", false), refreshHello(m), m.fetchDefaults())
			case apitypes.The2FARequired:
				f.startEdit(&editSpec{
					prompt:      "Two-factor authentication: enter the 6-digit code from your app",
					placeholder: "123456",
					submit: func(code string) tea.Cmd {
						if code == "" {
							return nil
						}
						return login(m, f, id, force, code)
					},
				})
				return nil
			case apitypes.CodeSessionsLimitReached:
				return m.ask("Device limit reached. Log out the oldest device and log in here?",
					func() tea.Cmd { return login(m, f, id, true, totp) })
			}
			msg := res.Message
			if msg == "" {
				msg = fmt.Sprintf("API status %d", res.APIStatus)
			}
			return m.flash("Login failed: "+msg, true)
		})
	}
}

func accountRows(m *Model, f *form) []row {
	if !m.haveHello {
		return []row{section("Account"), {label: "Loading…", disabled: "Waiting for the daemon"}}
	}
	if !m.loggedIn() {
		return []row{
			section("Account"),
			{
				label: "Log in",
				value: sMuted.Render("enter your account ID"),
				help:  "Your IVPN account ID looks like i-XXXX-XXXX-XXXX.",
				edit: &editSpec{
					prompt:      "Account ID (hidden as you type)",
					placeholder: "i-XXXX-XXXX-XXXX",
					secret:      true,
					submit: func(v string) tea.Cmd {
						if v == "" {
							return nil
						}
						return login(m, f, v, false, "")
					},
				},
			},
		}
	}

	s, a := m.hello.Session, m.hello.Account
	rows := []row{section("Account"), {label: "Account ID", value: maskID(s.AccountID), help: "Shown masked: the account ID is your password."}}
	if a.CurrentPlan != "" {
		rows = append(rows, row{label: "Plan", value: a.CurrentPlan})
	}
	if a.ActiveUntil > 0 {
		until := time.Unix(a.ActiveUntil, 0)
		v := until.Format("2 Jan 2006")
		switch left := time.Until(until); {
		case !a.Active || left <= 0:
			v = sBad.Render(v + "  expired")
		case left < 7*24*time.Hour:
			v = sWarn.Render(fmt.Sprintf("%s  (%d days left)", v, int(left.Hours()/24)))
		}
		rows = append(rows, row{label: "Active until", value: v})
	}
	if s.DeviceName != "" {
		rows = append(rows, row{label: "Device name", value: m.priv(s.DeviceName)})
	}

	rows = append(rows, section("WireGuard keys"))
	if s.WgLocalIP != "" {
		rows = append(rows, row{label: "Tunnel IP", value: m.priv(s.WgLocalIP)})
	}
	pq := sWarn.Render("○ off") + sMuted.Render("  regenerate keys to enable")
	if s.WgUsePresharedKey {
		pq = sGood.Render("● on")
	}
	rows = append(rows, row{label: "Post-quantum key", value: pq,
		help: "IVPN adds a quantum-resistant pre-shared key to WireGuard. New keys get one automatically."})
	if s.WgKeyGenerated > 0 {
		gen := time.Unix(s.WgKeyGenerated, 0)
		rows = append(rows, row{label: "Key generated", value: gen.Format("2 Jan 2006 15:04")})
	}
	curDays := s.WgKeysRegenInerval / 86400
	rotate := func(d int) func() tea.Cmd {
		return func() tea.Cmd {
			n := cycle(rotationDays, curDays, d)
			return m.op("Key rotation", func(c *daemon.Client) error {
				return c.SetWGKeyRotation(time.Duration(n) * 24 * time.Hour)
			}).okMsg("Keys rotate every " + plural(n, "day")).after(refreshHello(m)).cmd()
		}
	}
	rows = append(rows,
		row{
			label: "Rotate keys every", value: plural(curDays, "day"),
			help:     "How often a new WireGuard key pair is generated. ←→ to change.",
			activate: rotate(1), left: rotate(-1), right: rotate(1),
		},
		row{
			label: "Regenerate keys now",
			help:  "Create a new WireGuard key pair. Reconnects if WireGuard is in use.",
			activate: func() tea.Cmd {
				do := func() tea.Cmd {
					return m.op("Regenerate keys", func(c *daemon.Client) error { return c.RegenerateWGKeys() }).
						okMsg("New WireGuard keys generated").after(refreshHello(m)).cmd()
				}
				if m.isConnected() && vpn.Type(m.conn.connected.VpnType) == vpn.WireGuard {
					return m.ask("Regenerate WireGuard keys?\nThe VPN reconnects to use the new keys.", do)
				}
				return do()
			},
		},
		section("Session"),
		row{
			label: "Log out",
			help:  "Ends this device's session. Disconnects the VPN and turns off the firewall.",
			activate: func() tea.Cmd {
				return m.ask("Log out of IVPN on this device?\nThis disconnects the VPN.", func() tea.Cmd {
					return m.op("Log out", func(c *daemon.Client) error { return c.Logout(true) }).
						okMsg("Logged out").after(refreshHello(m)).cmd()
				})
			},
		},
	)
	return rows
}

func plural(n int64, unit string) string {
	if n == 1 {
		return "1 " + unit
	}
	return fmt.Sprintf("%d %ss", n, unit)
}
