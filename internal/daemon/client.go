// Package daemon is a thin typed layer over IVPN's own ivpnclient library.
//
// It is modelled on cli/protocol/client.go from github.com/ivpn/desktop-app
// (v3.15.15). Every message the daemon sends (replies and unsolicited
// notifications alike) is decoded and published on Events(), so the UI state
// is driven entirely by the event stream; request methods only report errors.
package daemon

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"

	apitypes "github.com/ivpn/desktop-app/daemon/api/types"
	"github.com/ivpn/desktop-app/daemon/protocol/ivpnclient"
	"github.com/ivpn/desktop-app/daemon/protocol/types"
	"github.com/ivpn/desktop-app/daemon/service/dns"
	"github.com/ivpn/desktop-app/daemon/service/preferences"
	service_types "github.com/ivpn/desktop-app/daemon/service/types"
	"github.com/ivpn/desktop-app/daemon/vpn"
)

const defaultTimeout = 30 * time.Second

// Events published on Client.Events(). Each wraps the daemon's own type.
type (
	HelloEvent        struct{ types.HelloResp }
	ServersEvent      struct{ types.ServerListResp }
	ConnectedEvent    struct{ types.ConnectedResp }
	DisconnectedEvent struct{ ivpnclient.DisconnectedResp }
	VpnStateEvent     struct{ types.VpnStateResp }
	FirewallEvent     struct{ types.KillSwitchStatusResp }
	SplitTunnelEvent  struct{ types.SplitTunnelStatus }
	SettingsEvent     struct{ types.SettingsResp }
	PingEvent         struct{ types.PingServersResp }
	DnsEvent          struct{ types.SetAlternateDNSResp }
	DelayedErrorEvent struct{ ivpnclient.ErrorRespDelayed }
	ServiceExitEvent  struct{}
	// DaemonGoneEvent is published once when the socket to the daemon closes.
	DaemonGoneEvent struct{}
)

// Client is one live connection to ivpn-service.
type Client struct {
	c      *ivpnclient.Client
	events chan any
}

// Dial connects to the daemon, subscribes to every message and sends Hello.
// The connection identifies itself as a CLI-type client: unlike the "UI"
// type, its disconnect never makes the daemon tear down a paused VPN.
func Dial(appVersion string) (*Client, error) {
	ic, err := ivpnclient.NewClient(nil, nil, defaultTimeout,
		ivpnclient.ClientInfo{Type: ivpnclient.ClientCli, Name: "ivpn-tui", Version: appVersion})
	if err != nil {
		return nil, err
	}
	if err := ic.Connect(5 * time.Second); err != nil {
		return nil, fmt.Errorf("cannot reach IVPN daemon (is ivpn-service running?): %w", err)
	}
	cl := &Client{c: ic, events: make(chan any, 512)}

	// Called on ivpnclient's receive goroutine with its lock held: never block.
	ic.SetMessageEventHandler("", func(name, data string) {
		if ev := decode(name, data); ev != nil {
			select {
			case cl.events <- ev:
			default: // UI is badly behind; drop rather than stall the socket
			}
		}
	})
	go func() {
		<-ic.Disconnected()
		cl.events <- DaemonGoneEvent{}
	}()

	hello := ic.InitHelloRequest()
	hello.GetServersList = true
	hello.GetStatus = true
	hello.GetSplitTunnelStatus = true
	hello.GetAlternateDnsStatus = true
	var resp types.HelloResp
	if err := ic.SendRecvTimeOut(&hello, &resp, 7*time.Second); err != nil {
		ic.Disconnect()
		return nil, fmt.Errorf("hello: %w", err)
	}
	return cl, nil
}

// Events delivers decoded daemon messages; DaemonGoneEvent is the last one.
func (cl *Client) Events() <-chan any { return cl.events }

// Close drops the socket. The VPN and firewall are left exactly as they are.
func (cl *Client) Close() { cl.c.Disconnect() }

func decode(name, data string) any {
	var target any
	switch name {
	case "HelloResp":
		target = &HelloEvent{}
	case "ServerListResp":
		target = &ServersEvent{}
	case "ConnectedResp":
		target = &ConnectedEvent{}
	case "DisconnectedResp":
		target = &DisconnectedEvent{}
	case "VpnStateResp":
		target = &VpnStateEvent{}
	case "KillSwitchStatusResp":
		target = &FirewallEvent{}
	case "SplitTunnelStatus":
		target = &SplitTunnelEvent{}
	case "SettingsResp":
		target = &SettingsEvent{}
	case "PingServersResp":
		target = &PingEvent{}
	case "SetAlternateDNSResp":
		target = &DnsEvent{}
	case "ErrorRespDelayed":
		target = &DelayedErrorEvent{}
	case "ServiceExitingResp":
		return ServiceExitEvent{}
	default:
		return nil
	}
	// Each event struct embeds the daemon type, so its JSON decodes straight in.
	if err := json.Unmarshal([]byte(data), target); err != nil {
		return nil
	}
	// Dereference so the UI type-switches on values.
	switch t := target.(type) {
	case *HelloEvent:
		return *t
	case *ServersEvent:
		return *t
	case *ConnectedEvent:
		return *t
	case *DisconnectedEvent:
		return *t
	case *VpnStateEvent:
		return *t
	case *FirewallEvent:
		return *t
	case *SplitTunnelEvent:
		return *t
	case *SettingsEvent:
		return *t
	case *PingEvent:
		return *t
	case *DnsEvent:
		return *t
	case *DelayedErrorEvent:
		return *t
	}
	return nil
}

// ---- requests ---------------------------------------------------------------

func (cl *Client) empty(req ivpnclient.IRequestBase) error {
	var resp ivpnclient.EmptyResp
	return cl.c.SendRecv(req, &resp)
}

// RefreshServers asks the daemon to re-download the server list.
func (cl *Client) RefreshServers() error {
	var resp types.ServerListResp
	return cl.c.SendRecv(&types.GetServers{RequestServersUpdate: true}, &resp)
}

// Connect establishes a VPN connection and waits until it is up or failed.
func (cl *Client) Connect(params service_types.ConnectionParams) error {
	req := types.Connect{Params: params}
	var connected types.ConnectedResp
	var disconnected ivpnclient.DisconnectedResp
	if err := cl.c.SendRecvAny(&req, &connected, &disconnected); err != nil {
		return err
	}
	if connected.Command == "" && disconnected.Command != "" {
		return fmt.Errorf("%s", disconnected.ReasonDescription)
	}
	return nil
}

func (cl *Client) Disconnect() error {
	var empty ivpnclient.EmptyResp
	var disconnected ivpnclient.DisconnectedResp
	return cl.c.SendRecvAny(&types.Disconnect{}, &disconnected, &empty)
}

// Pause pauses the connection for d; d == 0 resumes.
func (cl *Client) Pause(d time.Duration) error {
	if d <= 0 {
		return cl.empty(&types.ResumeConnection{})
	}
	var resp types.ConnectedResp
	return cl.c.SendRecv(&types.PauseConnection{Duration: uint32(d.Seconds())}, &resp)
}

// DefaultParams returns the daemon's stored connection settings (protocol,
// port, multi-hop, AntiTracker, DNS, last servers).
func (cl *Client) DefaultParams() (service_types.ConnectionParams, error) {
	var resp types.ConnectSettings
	err := cl.c.SendRecvAny(&types.ConnectSettingsGet{}, &resp)
	return resp.Params, err
}

// SaveDefaultParams stores connection settings without connecting.
func (cl *Client) SaveDefaultParams(p service_types.ConnectionParams) error {
	return cl.empty(&types.ConnectSettings{Params: p})
}

// Ping pings all hosts; results arrive as a PingEvent.
func (cl *Client) Ping(prioritize vpn.Type) error {
	req := types.PingServers{TimeOutMs: 6000, SkipSecondPhase: true,
		VpnTypePrioritized: prioritize, VpnTypePrioritization: true}
	var resp types.PingServersResp
	return cl.c.SendRecvTimeOut(&req, &resp, 20*time.Second)
}

// ---- firewall ---------------------------------------------------------------

func (cl *Client) FirewallStatus() error {
	var resp types.KillSwitchStatusResp
	return cl.c.SendRecv(&types.KillSwitchGetStatus{}, &resp)
}
func (cl *Client) SetFirewall(on bool) error {
	if err := cl.empty(&types.KillSwitchSetEnabled{IsEnabled: on}); err != nil {
		return err
	}
	return cl.FirewallStatus()
}
func (cl *Client) SetFirewallPersistent(on bool) error {
	if err := cl.empty(&types.KillSwitchSetIsPersistent{IsPersistent: on}); err != nil {
		return err
	}
	return cl.FirewallStatus()
}
func (cl *Client) SetAllowLAN(on bool) error {
	if err := cl.empty(&types.KillSwitchSetAllowLAN{AllowLAN: on}); err != nil {
		return err
	}
	return cl.FirewallStatus()
}
func (cl *Client) SetAllowMulticast(on bool) error {
	if err := cl.empty(&types.KillSwitchSetAllowLANMulticast{AllowLANMulticast: on}); err != nil {
		return err
	}
	return cl.FirewallStatus()
}
func (cl *Client) SetAllowAPIServers(on bool) error {
	if err := cl.empty(&types.KillSwitchSetAllowApiServers{IsAllowApiServers: on}); err != nil {
		return err
	}
	return cl.FirewallStatus()
}

// SetFirewallExceptions takes a comma separated list of x.x.x.x[/xx].
func (cl *Client) SetFirewallExceptions(list string) error {
	if err := cl.empty(&types.KillSwitchSetUserExceptions{UserExceptions: list, FailOnParsingError: true}); err != nil {
		return err
	}
	return cl.FirewallStatus()
}

// ---- DNS / AntiTracker -------------------------------------------------------

// SetDNS applies DNS + AntiTracker to the live connection.
func (cl *Client) SetDNS(d dns.DnsSettings, at service_types.AntiTrackerMetadata) error {
	arg := ivpnclient.DnsSettings{Servers: make([]ivpnclient.DnsServerConfig, len(d.Servers))}
	for i, s := range d.Servers {
		arg.Servers[i] = ivpnclient.DnsServerConfig{Address: s.Address,
			Encryption: ivpnclient.DnsEncryption(s.Encryption), Template: s.Template}
	}
	req := ivpnclient.SetAlternateDns{Dns: arg, AntiTracker: ivpnclient.AntiTrackerMetadata{
		Enabled: at.Enabled, Hardcore: at.Hardcore, AntiTrackerBlockListName: at.AntiTrackerBlockListName}}
	return cl.empty(&req)
}

// ---- account -----------------------------------------------------------------

// LoginResult carries the API status so the UI can ask for 2FA or a forced login.
type LoginResult struct {
	APIStatus int
	Message   string
}

func (cl *Client) Login(accountID string, force bool, totp string) (LoginResult, error) {
	req := types.SessionNew{AccountID: strings.TrimSpace(accountID), ForceLogin: force, Confirmation2FA: totp}
	var resp types.SessionNewResp
	if err := cl.c.SendRecvTimeOut(&req, &resp, 60*time.Second); err != nil {
		return LoginResult{}, err
	}
	return LoginResult{APIStatus: resp.APIStatus, Message: resp.APIErrorMessage}, nil
}

func (cl *Client) Logout(disableFirewall bool) error {
	return cl.empty(&types.SessionDelete{NeedToDisableFirewall: disableFirewall, IsCanDeleteSessionLocally: true})
}

func (cl *Client) RegenerateWGKeys() error {
	return cl.c.SendRecvTimeOut(&types.WireGuardGenerateNewKeys{}, &ivpnclient.EmptyResp{}, 60*time.Second)
}

func (cl *Client) SetWGKeyRotation(every time.Duration) error {
	return cl.empty(&types.WireGuardSetKeysRotationInterval{Interval: int64(every.Seconds())})
}

// RefreshHello re-requests the Hello payload (account/session/settings).
func (cl *Client) RefreshHello() error {
	hello := cl.c.InitHelloRequest()
	var resp types.HelloResp
	return cl.c.SendRecv(&hello, &resp)
}

// ---- split tunnel ------------------------------------------------------------

func (cl *Client) SplitTunnelStatus() error {
	var resp types.SplitTunnelStatus
	return cl.c.SendRecv(&types.SplitTunnelGetStatus{}, &resp)
}

func (cl *Client) SetSplitTunnel(enabled, inversed, anyDNS, allowWhenNoVPN bool) error {
	if err := cl.empty(&types.SplitTunnelSetConfig{IsEnabled: enabled, IsInversed: inversed,
		IsAnyDns: anyDNS, IsAllowWhenNoVpn: allowWhenNoVPN}); err != nil {
		return err
	}
	return cl.SplitTunnelStatus()
}

func (cl *Client) SplitTunnelRemovePid(pid int) error {
	if err := cl.empty(&types.SplitTunnelRemoveApp{Pid: pid}); err != nil {
		return err
	}
	return cl.SplitTunnelStatus()
}

// SplitTunnelLaunch starts a command inside the split-tunnel environment via
// the installed `ivpn exclude` helper, detached from the TUI's terminal.
func SplitTunnelLaunch(command string) error {
	ivpnBin, err := exec.LookPath("ivpn")
	if err != nil {
		return fmt.Errorf("`ivpn` CLI not found in PATH")
	}
	fields := strings.Fields(command)
	if len(fields) == 0 {
		return fmt.Errorf("empty command")
	}
	cmd := exec.Command(ivpnBin, append([]string{"exclude"}, fields...)...)
	devnull, err := os.OpenFile(os.DevNull, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	defer devnull.Close()
	cmd.Stdin, cmd.Stdout, cmd.Stderr = devnull, devnull, devnull
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait() // reap
	return nil
}

// ---- preferences -------------------------------------------------------------

func (cl *Client) setPref(key types.ServicePreference, on bool) error {
	return cl.empty(&types.SetPreference{Key: string(key), Value: fmt.Sprint(on)})
}

// SetAutoconnect mirrors `ivpn autoconnect -on_launch`: both the launch and
// daemon-start flags follow one switch, so it works with no UI client running.
func (cl *Client) SetAutoconnect(on bool) error {
	if err := cl.setPref(types.Prefs_IsAutoconnectOnLaunch, on); err != nil {
		return err
	}
	return cl.setPref(types.Prefs_IsAutoconnectOnLaunch_Daemon, on)
}
func (cl *Client) SetLogging(on bool) error {
	return cl.setPref(types.Prefs_IsEnableLogging, on)
}

// SetWiFi stores WiFi rules. Like the CLI, rules are applied in the
// background (by the daemon) whenever any rule is on.
func (cl *Client) SetWiFi(p preferences.WiFiParams) error {
	p.CanApplyInBackground = p.ConnectVPNOnInsecureNetwork || p.TrustedNetworksControl
	return cl.empty(&types.WiFiSettings{Params: p})
}

// Re-exported so the UI does not need to import api/types just for this.
type ServersInfo = apitypes.ServersInfoResponse
