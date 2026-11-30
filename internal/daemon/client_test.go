package daemon

import (
	"crypto/sha256"
	"encoding/base64"
	"os"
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
