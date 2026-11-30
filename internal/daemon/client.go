// Package daemon is a thin typed layer over IVPN's own ivpnclient library.
//
// It is modelled on cli/protocol/client.go from github.com/ivpn/desktop-app
// (v3.15.15). Every message the daemon sends (replies and unsolicited
// notifications alike) is decoded and published on Events(), so the UI state
// is driven entirely by the event stream; request methods only report errors.
package daemon

import (
	"crypto/pbkdf2"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	apitypes "github.com/ivpn/desktop-app/daemon/api/types"
	"github.com/ivpn/desktop-app/daemon/protocol/ivpnclient"
	"github.com/ivpn/desktop-app/daemon/protocol/types"
	"github.com/ivpn/desktop-app/daemon/service/dns"
	"github.com/ivpn/desktop-app/daemon/service/preferences"
	service_types "github.com/ivpn/desktop-app/daemon/service/types"
	"github.com/ivpn/desktop-app/daemon/vpn"

	"github.com/swooski/ivpn-tui/internal/textsafe"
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
	// EAAPasswordEvent asks the UI for the Enhanced App Authentication
	// password. The UI must answer on Reply exactly once.
	EAAPasswordEvent struct{ Reply chan<- EAAReply }
)

// EAAReply answers an EAAPasswordEvent; Cancel aborts the pending request.
type EAAReply struct {
	Password string
	Cancel   bool
}

// ErrEAACancelled is returned by a request when the user dismissed the
// EAA password prompt.
var ErrEAACancelled = errors.New("Enhanced App Authentication password required")

// eaaReuseWindow lets requests that failed together share one prompt.
const eaaReuseWindow = 3 * time.Second

// Client is one live connection to ivpn-service.
type Client struct {
	c      *ivpnclient.Client
	events chan any

	// EAA: only the PBKDF2 hash of the password is ever kept, never the
	// password itself (same derivation as the official clients).
	// eaaMu guards the hash and is only held briefly (the UI reads it).
	// promptMu serializes password prompts and is held while the user types.
	eaaMu     sync.Mutex
	eaaHash   string
	eaaHashAt time.Time
	promptMu  sync.Mutex
}

// HashEAAPassword derives the secret the daemon expects for an EAA password.
func HashEAAPassword(password string) string {
	if password == "" {
		return ""
	}
	key, err := pbkdf2.Key(sha256.New, password, []byte(""), 4096, 64)
	if err != nil {
		return ""
	}
	return base64.StdEncoding.EncodeToString(key)
}

// EAASecret returns the current EAA secret hash (for re-dialling).
func (cl *Client) EAASecret() string {
	cl.eaaMu.Lock()
	defer cl.eaaMu.Unlock()
	return cl.eaaHash
}

func (cl *Client) setEAASecret(hash string) {
	cl.eaaMu.Lock()
	cl.eaaHash, cl.eaaHashAt = hash, time.Now()
	cl.eaaMu.Unlock()
	cl.c.SetParanoidModeSecret(hash)
}

// ForgetEAA drops the remembered EAA secret; the next protected request
// asks for the password again.
func (cl *Client) ForgetEAA() {
	cl.eaaMu.Lock()
	cl.eaaHash, cl.eaaHashAt = "", time.Time{}
	cl.eaaMu.Unlock()
	cl.c.SetParanoidModeSecret("")
}

// askEAA is ivpnclient's callback for a rejected EAA secret. It runs on the
// goroutine of the failing request, so blocking here until the user answers
// is fine; ivpnclient retries the request once with the new secret.
func (cl *Client) askEAA() (string, bool, error) {
	cl.promptMu.Lock()
	defer cl.promptMu.Unlock()
	cl.eaaMu.Lock()
	recent, at := cl.eaaHash, cl.eaaHashAt
	cl.eaaMu.Unlock()
	if recent != "" && time.Since(at) < eaaReuseWindow {
		return recent, false, nil // just entered for a parallel request
	}
	reply := make(chan EAAReply, 1)
	select {
	case cl.events <- EAAPasswordEvent{Reply: reply}:
	case <-cl.c.Disconnected():
		return "", false, ErrEAACancelled
	}
	var r EAAReply
	select {
	case r = <-reply:
	case <-cl.c.Disconnected():
		return "", false, ErrEAACancelled
	}
	if r.Cancel || r.Password == "" {
		return "", false, ErrEAACancelled
	}
	hash := HashEAAPassword(r.Password)
	cl.eaaMu.Lock()
	cl.eaaHash, cl.eaaHashAt = hash, time.Now()
	cl.eaaMu.Unlock()
	return hash, false, nil
}

// Dial connects to the daemon, subscribes to every message and sends Hello.
// The connection identifies itself as a CLI-type client: unlike the "UI"
// type, its disconnect never makes the daemon tear down a paused VPN.
//
// eaaSecret is a previously entered EAA secret hash (empty if none).
func Dial(appVersion, eaaSecret string) (*Client, error) {
	cl := &Client{events: make(chan any, 512)}
	ic, err := ivpnclient.NewClient(cl.askEAA, nil, defaultTimeout,
		ivpnclient.ClientInfo{Type: ivpnclient.ClientCli, Name: "ivpn-tui", Version: appVersion})
	if err != nil {
		return nil, err
	}
	cl.c = ic
	if eaaSecret != "" {
		cl.eaaHash = eaaSecret
		ic.SetParanoidModeSecret(eaaSecret)
	}
	if err := ic.Connect(5 * time.Second); err != nil {
		return nil, fmt.Errorf("cannot reach IVPN daemon (is ivpn-service running?): %w", err)
	}
	// nothing has been sent yet: make sure root is on the other end
	if err := verifyDaemonPeer(int(ic.GetLocalPort())); err != nil {
		ic.Disconnect()
		return nil, err
	}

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
	// Strip terminal control sequences from every string before the UI sees it.
	textsafe.CleanStruct(target)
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
	return LoginResult{APIStatus: resp.APIStatus, Message: textsafe.Clean(resp.APIErrorMessage)}, nil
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
	ivpnBin, err := trustedIvpnCLI()
	if err != nil {
		return err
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

// ivpnCLIPaths are where IVPN's packages install the CLI. PATH is never
// searched, so an `ivpn` planted earlier in PATH cannot be launched.
var ivpnCLIPaths = []string{"/usr/bin/ivpn", "/usr/local/bin/ivpn", "/opt/ivpn/cli/ivpn"}

// trustedIvpnCLI returns the first installed CLI that only root can modify.
func trustedIvpnCLI() (string, error) {
	var reasons []string
	for _, p := range ivpnCLIPaths {
		real, err := filepath.EvalSymlinks(p)
		if err != nil {
			continue
		}
		if err := rootOnly(real); err != nil {
			reasons = append(reasons, err.Error())
			continue
		}
		if err := rootOnly(filepath.Dir(real)); err != nil {
			reasons = append(reasons, err.Error())
			continue
		}
		return real, nil
	}
	if len(reasons) > 0 {
		return "", fmt.Errorf("refusing to run the ivpn CLI: %s", strings.Join(reasons, "; "))
	}
	return "", fmt.Errorf("ivpn CLI not found (looked in %s)", strings.Join(ivpnCLIPaths, ", "))
}

func rootOnly(path string) error {
	fi, err := os.Stat(path)
	if err != nil {
		return err
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok || st.Uid != 0 {
		return fmt.Errorf("%s is not owned by root", path)
	}
	if fi.Mode().Perm()&0o022 != 0 {
		return fmt.Errorf("%s is writable by non-root users", path)
	}
	return nil
}

// ---- Enhanced App Authentication -----------------------------------------------

// SetEAAPassword turns EAA on with password, or off when password is "".
// Turning it off needs the current password, which the daemon asks for
// through the usual EAAPasswordEvent.
func (cl *Client) SetEAAPassword(password string) error {
	hash := HashEAAPassword(password)
	if err := cl.empty(&types.ParanoidModeSetPasswordReq{NewSecret: hash}); err != nil {
		return err
	}
	cl.setEAASecret(hash)
	return nil
}

// ---- leak check ------------------------------------------------------------------

// GeoInfo is what IVPN's geo-lookup API reports for the address a request
// arrives from (i.e. what websites see).
type GeoInfo struct {
	IP           string `json:"ip_address"`
	ISP          string `json:"isp"`
	Country      string `json:"country"`
	CountryCode  string `json:"country_code"`
	City         string `json:"city"`
	IsIvpnServer bool   `json:"isIvpnServer"`
}

// GeoLookup asks IVPN's own API (through the daemon, never a third party)
// which public address our IPv4 or IPv6 traffic comes from.
func (cl *Client) GeoLookup(ipv6 bool) (GeoInfo, error) {
	proto := types.IPv4
	if ipv6 {
		proto = types.IPv6
	}
	var resp types.APIResponse
	if err := cl.c.SendRecvTimeOut(&types.APIRequest{APIPath: "geo-lookup", IPProtocolRequired: proto}, &resp, 20*time.Second); err != nil {
		return GeoInfo{}, err
	}
	if resp.Error != "" {
		return GeoInfo{}, errors.New(resp.Error)
	}
	var g GeoInfo
	if err := json.Unmarshal([]byte(resp.ResponseData), &g); err != nil {
		return GeoInfo{}, fmt.Errorf("unexpected geo-lookup answer: %w", err)
	}
	textsafe.CleanStruct(&g)
	return g, nil
}
