// Package connect builds daemon ConnectionParams from a picker selection,
// starting from the daemon's stored defaults so protocol, port, AntiTracker,
// DNS, MTU and obfuscation choices carry over untouched.
package connect

import (
	"fmt"

	apitypes "github.com/ivpn/desktop-app/daemon/api/types"
	service_types "github.com/ivpn/desktop-app/daemon/service/types"
	"github.com/ivpn/desktop-app/daemon/vpn"

	"github.com/swooski/ivpn-tui/internal/servers"
)

// Target is a location, optionally pinned to one host.
type Target struct {
	Gateway  string // any form: "us-ca", "us-ca.wg.ivpn.net"
	Hostname string // empty = let the daemon choose within the location
}

func (t Target) IsZero() bool { return t.Gateway == "" }

func wgServer(info apitypes.ServersInfoResponse, gw string) *apitypes.WireGuardServerInfo {
	id := servers.GatewayID(gw)
	for i := range info.WireguardServers {
		if servers.GatewayID(info.WireguardServers[i].Gateway) == id {
			return &info.WireguardServers[i]
		}
	}
	return nil
}

func ovpnServer(info apitypes.ServersInfoResponse, gw string) *apitypes.OpenvpnServerInfo {
	id := servers.GatewayID(gw)
	for i := range info.OpenvpnServers {
		if servers.GatewayID(info.OpenvpnServers[i].Gateway) == id {
			return &info.OpenvpnServers[i]
		}
	}
	return nil
}

func pickWG(hosts []apitypes.WireGuardServerHostInfo, hostname string) ([]apitypes.WireGuardServerHostInfo, error) {
	if hostname == "" {
		return hosts, nil
	}
	for _, h := range hosts {
		if h.Hostname == hostname {
			return []apitypes.WireGuardServerHostInfo{h}, nil
		}
	}
	return nil, fmt.Errorf("host %s not found", hostname)
}

func pickOVPN(hosts []apitypes.OpenVPNServerHostInfo, hostname string) ([]apitypes.OpenVPNServerHostInfo, error) {
	if hostname == "" {
		return hosts, nil
	}
	for _, h := range hosts {
		if h.Hostname == hostname {
			return []apitypes.OpenVPNServerHostInfo{h}, nil
		}
	}
	return nil, fmt.Errorf("host %s not found", hostname)
}

// Build returns params for connecting to entry (and exit, when multi-hop)
// using protocol t. exit.IsZero() means single-hop.
func Build(defaults service_types.ConnectionParams, info apitypes.ServersInfoResponse,
	t vpn.Type, entry, exit Target) (service_types.ConnectionParams, error) {

	p := defaults
	p.VpnType = t
	p.FirewallOnDuringConnection = true // same as official CLI
	p.Metadata.ServerSelectionEntry = service_types.Default
	p.Metadata.ServerSelectionExit = service_types.Default

	if !exit.IsZero() && servers.GatewayID(exit.Gateway) == servers.GatewayID(entry.Gateway) {
		return p, fmt.Errorf("multi-hop entry and exit must be different locations")
	}

	switch t {
	case vpn.WireGuard:
		s := wgServer(info, entry.Gateway)
		if s == nil {
			return p, fmt.Errorf("location %s has no WireGuard servers", entry.Gateway)
		}
		hosts, err := pickWG(s.Hosts, entry.Hostname)
		if err != nil {
			return p, err
		}
		p.WireGuardParameters.EntryVpnServer.Hosts = hosts
		p.WireGuardParameters.MultihopExitServer = service_types.MultiHopExitServer_WireGuard{}
		if !exit.IsZero() {
			x := wgServer(info, exit.Gateway)
			if x == nil {
				return p, fmt.Errorf("exit location %s has no WireGuard servers", exit.Gateway)
			}
			if x.CountryCode == s.CountryCode {
				return p, fmt.Errorf("multi-hop exit must be in a different country than entry")
			}
			xh, err := pickWG(x.Hosts, exit.Hostname)
			if err != nil {
				return p, err
			}
			p.WireGuardParameters.MultihopExitServer.ExitSrvID = servers.GatewayID(x.Gateway)
			p.WireGuardParameters.MultihopExitServer.Hosts = xh
		}
	default:
		s := ovpnServer(info, entry.Gateway)
		if s == nil {
			return p, fmt.Errorf("location %s has no OpenVPN servers", entry.Gateway)
		}
		hosts, err := pickOVPN(s.Hosts, entry.Hostname)
		if err != nil {
			return p, err
		}
		p.OpenVpnParameters.EntryVpnServer.Hosts = hosts
		p.OpenVpnParameters.MultihopExitServer = service_types.MultiHopExitServer_OpenVpn{}
		if !exit.IsZero() {
			x := ovpnServer(info, exit.Gateway)
			if x == nil {
				return p, fmt.Errorf("exit location %s has no OpenVPN servers", exit.Gateway)
			}
			if x.CountryCode == s.CountryCode {
				return p, fmt.Errorf("multi-hop exit must be in a different country than entry")
			}
			xh, err := pickOVPN(x.Hosts, exit.Hostname)
			if err != nil {
				return p, err
			}
			p.OpenVpnParameters.MultihopExitServer.ExitSrvID = servers.GatewayID(x.Gateway)
			p.OpenVpnParameters.MultihopExitServer.Hosts = xh
		}
	}
	return p, nil
}

// Current extracts the entry/exit targets stored in params for its protocol,
// resolving hosts to their locations via info. A Hostname is only reported
// when exactly one host is pinned.
func Current(p service_types.ConnectionParams, info apitypes.ServersInfoResponse) (entry, exit Target) {
	var entryHosts, exitHosts []string
	var exitID string
	if p.VpnType == vpn.WireGuard {
		for _, h := range p.WireGuardParameters.EntryVpnServer.Hosts {
			entryHosts = append(entryHosts, h.Hostname)
		}
		for _, h := range p.WireGuardParameters.MultihopExitServer.Hosts {
			exitHosts = append(exitHosts, h.Hostname)
		}
		exitID = p.WireGuardParameters.MultihopExitServer.ExitSrvID
	} else {
		for _, h := range p.OpenVpnParameters.EntryVpnServer.Hosts {
			entryHosts = append(entryHosts, h.Hostname)
		}
		for _, h := range p.OpenVpnParameters.MultihopExitServer.Hosts {
			exitHosts = append(exitHosts, h.Hostname)
		}
		exitID = p.OpenVpnParameters.MultihopExitServer.ExitSrvID
	}
	resolve := func(hosts []string) (t Target) {
		if len(hosts) == 0 {
			return
		}
		t.Gateway = gatewayOfHost(info, hosts[0])
		if len(hosts) == 1 {
			t.Hostname = hosts[0]
		}
		return
	}
	entry = resolve(entryHosts)
	if exitID != "" {
		exit = resolve(exitHosts)
		if exit.Gateway == "" {
			exit.Gateway = exitID
		}
	}
	return
}

// gatewayOfHost finds the location id containing hostname, in either protocol.
func gatewayOfHost(info apitypes.ServersInfoResponse, hostname string) string {
	for _, s := range info.WireguardServers {
		for _, h := range s.Hosts {
			if h.Hostname == hostname {
				return servers.GatewayID(s.Gateway)
			}
		}
	}
	for _, s := range info.OpenvpnServers {
		for _, h := range s.Hosts {
			if h.Hostname == hostname {
				return servers.GatewayID(s.Gateway)
			}
		}
	}
	return ""
}

// SwitchProtocol rewrites the stored params to protocol t, mapping the
// current entry/exit locations onto the other protocol's servers. Pinned
// hosts cannot carry over (hostnames differ per protocol), so the location
// is kept and host choice is left to the daemon.
func SwitchProtocol(p service_types.ConnectionParams, info apitypes.ServersInfoResponse, t vpn.Type) (service_types.ConnectionParams, error) {
	if p.VpnType == t {
		return p, nil
	}
	entry, exit := Current(p, info)
	entry.Hostname, exit.Hostname = "", ""
	if entry.IsZero() {
		p.VpnType = t
		return p, nil
	}
	return Build(p, info, t, entry, exit)
}
