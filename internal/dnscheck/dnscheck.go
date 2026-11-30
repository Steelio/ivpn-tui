// Package dnscheck verifies, locally and without any network request, that
// the system resolver sends DNS lookups through the VPN interface.
package dnscheck

import (
	"bufio"
	"context"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

// Link is one interface (or the Global section) in `resolvectl status`.
type Link struct {
	Name         string
	Servers      []string
	Domains      []string
	DefaultRoute bool
}

// Result of a check. OK means every lookup that isn't for a local-only
// domain goes through the VPN.
type Result struct {
	OK      bool
	VPN     []string // VPN DNS servers in use
	Leaks   []string // human-readable problems
	Notes   []string // harmless observations (local domains)
	Unknown string   // set when the setup can't be verified
}

// IsVPNLink matches IVPN's tunnel interfaces (WireGuard "wgivpn", OpenVPN "tun*").
func IsVPNLink(name string) bool {
	return name == "wgivpn" || strings.HasPrefix(name, "tun")
}

var (
	linkHdr = regexp.MustCompile(`^Link \d+ \((.+)\)$`)
	keyVal  = regexp.MustCompile(`^\s*([A-Za-z][A-Za-z ]*[A-Za-z]): ?(.*)$`)
)

// Parse reads `resolvectl status` output (LC_ALL=C).
func Parse(out string) []Link {
	var links []Link
	var cur *Link
	lastKey := ""
	sc := bufio.NewScanner(strings.NewReader(out))
	for sc.Scan() {
		line := sc.Text()
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if m := linkHdr.FindStringSubmatch(trimmed); m != nil || trimmed == "Global" {
			name := "Global"
			if m != nil {
				name = m[1]
			}
			links = append(links, Link{Name: name})
			cur, lastKey = &links[len(links)-1], ""
			continue
		}
		if cur == nil {
			continue
		}
		key, val := lastKey, trimmed
		if m := keyVal.FindStringSubmatch(line); m != nil {
			key, val = m[1], m[2]
			lastKey = key
		}
		switch key {
		case "DNS Servers":
			cur.Servers = append(cur.Servers, strings.Fields(val)...)
		case "DNS Domain":
			cur.Domains = append(cur.Domains, strings.Fields(val)...)
		case "Default Route":
			cur.DefaultRoute = val == "yes"
		case "Protocols":
			if strings.Contains(val, "+DefaultRoute") {
				cur.DefaultRoute = true
			}
		default:
			lastKey = key // ignore other keys and their continuation lines
		}
	}
	return links
}

func has(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// Analyze applies systemd-resolved's routing rules: a query goes to the links
// whose routing domains match best ("~." matches everything); with no match
// it goes to every default-route link with DNS servers, plus Global servers.
func Analyze(links []Link) Result {
	var r Result
	vpnCatchAll := false
	for _, l := range links {
		if IsVPNLink(l.Name) && len(l.Servers) > 0 {
			r.VPN = append(r.VPN, l.Servers...)
			if has(l.Domains, "~.") {
				vpnCatchAll = true
			}
		}
	}
	if len(r.VPN) == 0 {
		r.Leaks = append(r.Leaks, "the VPN interface has no DNS servers")
	}
	for _, l := range links {
		if IsVPNLink(l.Name) || len(l.Servers) == 0 {
			continue
		}
		srv := strings.Join(l.Servers, " ")
		where := l.Name + " (" + srv + ")"
		switch {
		case has(l.Domains, "~."):
			r.Leaks = append(r.Leaks, "all lookups can also go via "+where)
		case l.Name == "Global" && !vpnCatchAll:
			r.Leaks = append(r.Leaks, "global DNS "+srv+" is used for lookups")
		case l.DefaultRoute && !vpnCatchAll:
			r.Leaks = append(r.Leaks, "lookups can go via "+where)
		}
		for _, d := range l.Domains {
			if d != "~." && l.Name != "Global" {
				r.Notes = append(r.Notes, "names ending in ."+strings.TrimPrefix(d, "~")+" use "+where)
			}
		}
	}
	r.OK = len(r.Leaks) == 0
	return r
}

// Check inspects the running system.
func Check() Result {
	conf, err := os.ReadFile("/etc/resolv.conf")
	if err != nil {
		return Result{Unknown: "cannot read /etc/resolv.conf"}
	}
	if !strings.Contains(string(conf), "127.0.0.53") {
		var ns []string
		for _, line := range strings.Split(string(conf), "\n") {
			if f := strings.Fields(line); len(f) >= 2 && f[0] == "nameserver" {
				ns = append(ns, f[1])
			}
		}
		return Result{Unknown: "not using systemd-resolved; resolv.conf lists " + strings.Join(ns, ", ")}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/usr/bin/resolvectl", "status", "--no-pager")
	cmd.Env = []string{"LC_ALL=C", "SYSTEMD_COLORS=0"}
	out, err := cmd.Output()
	if err != nil {
		return Result{Unknown: "resolvectl failed: " + err.Error()}
	}
	return Analyze(Parse(string(out)))
}
