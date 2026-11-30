// Package instance enforces one running copy per role (TUI, tray) per user,
// using flock(2) on files in the user's private runtime directory. The kernel
// releases a lock when its process dies, so stale locks cannot happen.
package instance

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

const (
	TUI  = "tui"
	Tray = "tray"
)

// ErrRunning means another process holds the lock.
var ErrRunning = errors.New("already running")

func dir() (string, error) {
	base := os.Getenv("XDG_RUNTIME_DIR")
	if base == "" {
		base = filepath.Join(os.TempDir(), fmt.Sprintf("ivpn-tui-%d", os.Getuid()))
	}
	d := filepath.Join(base, "ivpn-tui")
	if err := os.MkdirAll(d, 0o700); err != nil {
		return "", err
	}
	// refuse a directory someone else could have planted or opened up
	fi, err := os.Lstat(d)
	if err != nil {
		return "", err
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !fi.IsDir() || !ok || int(st.Uid) != os.Getuid() || fi.Mode().Perm()&0o077 != 0 {
		return "", fmt.Errorf("%s is not a private directory owned by you", d)
	}
	return d, nil
}

// Acquire takes the lock for role and holds it until release (or exit).
// It retries briefly so a concurrent Running probe can't make it fail.
func Acquire(role string) (release func(), err error) {
	for i := 0; ; i++ {
		release, err = tryLock(role)
		if !errors.Is(err, ErrRunning) || i == 4 {
			return release, err
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func tryLock(role string) (func(), error) {
	d, err := dir()
	if err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(d, role+".lock"), os.O_RDWR|os.O_CREATE|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, ErrRunning
		}
		return nil, err
	}
	return func() { _ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN); f.Close() }, nil
}

// Running reports whether another process holds the lock for role
// (one quick attempt, cheap enough to call on every render).
func Running(role string) bool {
	release, err := tryLock(role)
	if err != nil {
		return errors.Is(err, ErrRunning)
	}
	release()
	return false
}
