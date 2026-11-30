package daemon

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"os"
	"strings"
	"testing"

	"golang.org/x/crypto/pbkdf2"
)

// The daemon compares against IVPN's own derivation (ivpnclient uses
// x/crypto pbkdf2); ours uses the standard library and must match.
func TestHashEAAPasswordMatchesIVPN(t *testing.T) {
	want := base64.StdEncoding.EncodeToString(pbkdf2.Key([]byte("correct horse"), []byte(""), 4096, 64, sha256.New))
	if got := HashEAAPassword("correct horse"); got != want {
		t.Fatalf("hash mismatch:\n got %s\nwant %s", got, want)
	}
	if HashEAAPassword("") != "" {
		t.Fatal("empty password must give empty secret (turns EAA off)")
	}
}

func TestRootOnly(t *testing.T) {
	if err := rootOnly("/usr/bin"); err != nil {
		t.Fatalf("/usr/bin should be root-only: %v", err)
	}
	dir := t.TempDir()
	if os.Getuid() != 0 && rootOnly(dir) == nil {
		t.Fatal("a user-owned directory must be rejected")
	}
}

func TestDecodeSanitizes(t *testing.T) {
	ev := decode("SplitTunnelStatus", `{"IsEnabled":true,"RunningApps":[{"Pid":7,"Cmdline":"evil \u001b]52;c;cGFzdGU=\u0007"}]}`)
	st, ok := ev.(SplitTunnelEvent)
	if !ok || len(st.RunningApps) != 1 {
		t.Fatalf("decode: %#v", ev)
	}
	if c := st.RunningApps[0].Cmdline; c != "evil ]52;c;cGFzdGU=" {
		t.Fatalf("cmdline not sanitized: %q", c)
	}
}

const procTCP = `  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode
   0: 0100007F:B7D0 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 900 1 0
   1: 0100007F:C350 0100007F:B7D0 01 00000000:00000000 00:00000000 00000000  1000        0 111 1 0
   2: 0100007F:B7D0 0100007F:C350 01 00000000:00000000 00:00000000 00000000  %s        0 222 1 0
`

func TestCheckPeer(t *testing.T) {
	ours := map[string]bool{"111": true}
	const port = 0xB7D0
	if err := checkPeer(strings.NewReader(fmt.Sprintf(procTCP, "0")), port, ours); err != nil {
		t.Fatalf("root daemon rejected: %v", err)
	}
	err := checkPeer(strings.NewReader(fmt.Sprintf(procTCP, "1000")), port, ours)
	if err == nil || !strings.Contains(err.Error(), "not owned by root") {
		t.Fatalf("impostor accepted: %v", err)
	}
	if checkPeer(strings.NewReader(fmt.Sprintf(procTCP, "0")), port, map[string]bool{"999": true}) == nil {
		t.Fatal("must fail when our connection is not found")
	}
	lines := strings.Split(fmt.Sprintf(procTCP, "0"), "\n")
	if checkPeer(strings.NewReader(strings.Join(lines[:3], "\n")), port, ours) == nil {
		t.Fatal("must fail when the daemon side is not visible")
	}
}
