package daemon

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// verifyDaemonPeer checks that the TCP connection we just opened to the
// daemon's port is accepted by a root-owned socket.
//
// The daemon listens on an unprivileged localhost port. If ivpn-service
// stops, any local program could bind that port and pose as the daemon,
// collecting the EAA secret (which works like the password) or an account
// ID typed at login. Checking the established connection itself, after
// connecting and before sending anything, leaves no check-then-use gap.
func verifyDaemonPeer(daemonPort int) error {
	inodes, err := ownSocketInodes()
	if err != nil {
		return fmt.Errorf("cannot verify the IVPN daemon: %w", err)
	}
	f, err := os.Open("/proc/net/tcp")
	if err != nil {
		return fmt.Errorf("cannot verify the IVPN daemon: %w", err)
	}
	defer f.Close()
	return checkPeer(f, daemonPort, inodes)
}

// ownSocketInodes lists the socket inodes this process holds open.
func ownSocketInodes() (map[string]bool, error) {
	fds, err := os.ReadDir("/proc/self/fd")
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, fd := range fds {
		link, err := os.Readlink(filepath.Join("/proc/self/fd", fd.Name()))
		if err == nil && strings.HasPrefix(link, "socket:[") {
			out[strings.TrimSuffix(strings.TrimPrefix(link, "socket:["), "]")] = true
		}
	}
	return out, nil
}

type tcpEntry struct {
	localPort, remotePort int
	established           bool
	uid, inode            string
}

// parseTCP reads /proc/net/tcp lines:
// sl local_address rem_address st tx:rx tr:when retrnsmt uid timeout inode ...
func parseTCP(r io.Reader) []tcpEntry {
	var out []tcpEntry
	sc := bufio.NewScanner(r)
	sc.Scan() // header
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) < 10 {
			continue
		}
		lp, err1 := hexPort(f[1])
		rp, err2 := hexPort(f[2])
		if err1 != nil || err2 != nil {
			continue
		}
		out = append(out, tcpEntry{localPort: lp, remotePort: rp, established: f[3] == "01", uid: f[7], inode: f[9]})
	}
	return out
}

func hexPort(addr string) (int, error) {
	i := strings.LastIndexByte(addr, ':')
	if i < 0 {
		return 0, fmt.Errorf("bad address %q", addr)
	}
	p, err := strconv.ParseUint(addr[i+1:], 16, 16)
	return int(p), err
}

func checkPeer(r io.Reader, daemonPort int, ours map[string]bool) error {
	entries := parseTCP(r)
	var ourPorts []int
	for _, e := range entries {
		if e.established && e.remotePort == daemonPort && ours[e.inode] {
			ourPorts = append(ourPorts, e.localPort)
		}
	}
	if len(ourPorts) == 0 {
		return fmt.Errorf("cannot verify the IVPN daemon: connection not found")
	}
	for _, op := range ourPorts {
		found := false
		for _, e := range entries {
			if e.established && e.localPort == daemonPort && e.remotePort == op {
				found = true
				if e.uid != "0" {
					return fmt.Errorf("refusing to talk to port %d: it is not owned by root (uid %s), so it is not the IVPN daemon", daemonPort, e.uid)
				}
			}
		}
		if !found {
			return fmt.Errorf("cannot verify the IVPN daemon: its end of the connection is not visible")
		}
	}
	return nil
}
