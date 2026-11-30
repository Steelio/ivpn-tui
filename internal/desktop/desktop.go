// Package desktop integrates with the Linux desktop: opening a terminal,
// autostart and app-menu entries, notifications and password dialogs.
//
// External programs are only run from fixed system paths, never looked up
// in PATH.
package desktop

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"github.com/godbus/dbus/v5"

	"github.com/swooski/ivpn-tui/internal/textsafe"
)

// Executable returns this program's resolved absolute path.
func Executable() (string, error) {
	p, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(p)
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

// ---- terminal ---------------------------------------------------------------------

type terminal struct {
	path string
	args []string // placed before the command
	// font returns options that set the font size (placed first), or nil
	// when the terminal has no such option.
	font func(size int) []string
}

func terminals() []terminal {
	sz := func(n int) string { return strconv.Itoa(n) }
	kde := []terminal{{"/usr/bin/konsole", []string{"-e"},
		func(n int) []string { return []string{"-p", "Font=" + KonsoleFontFamily() + "," + sz(n)} }}}
	gnome := []terminal{{"/usr/bin/ptyxis", []string{"--"}, nil}, {"/usr/bin/gnome-terminal", []string{"--"}, nil}, {"/usr/bin/kgx", []string{"--"}, nil}}
	rest := []terminal{
		{"/usr/bin/xdg-terminal-exec", nil, nil},
		{"/usr/bin/xfce4-terminal", []string{"-x"}, func(n int) []string { return []string{"--font=Monospace " + sz(n)} }},
		{"/usr/bin/alacritty", []string{"-e"}, func(n int) []string { return []string{"-o", "font.size=" + sz(n)} }},
		{"/usr/bin/kitty", nil, func(n int) []string { return []string{"-o", "font_size=" + sz(n)} }},
		{"/usr/bin/foot", nil, func(n int) []string { return []string{"--font=monospace:size=" + sz(n)} }},
		{"/usr/bin/wezterm", []string{"start", "--"}, func(n int) []string { return []string{"--config", "font_size=" + sz(n)} }},
		{"/usr/bin/xterm", []string{"-e"}, func(n int) []string { return []string{"-fa", "Monospace", "-fs", sz(n)} }},
		{"/usr/bin/x-terminal-emulator", []string{"-e"}, nil},
	}
	de := strings.ToUpper(os.Getenv("XDG_CURRENT_DESKTOP"))
	switch {
	case strings.Contains(de, "KDE"):
		return append(append(kde, gnome...), rest...)
	case strings.Contains(de, "GNOME"):
		return append(append(gnome, kde...), rest...)
	}
	return append(append(rest, kde...), gnome...)
}

// OwnWindowFlag tells ivpn-tui that it runs in a terminal window it opened
// itself, so it may change that window's font size while running.
const OwnWindowFlag = "-own-window"

// OpenInTerminal runs argv in a new terminal window, detached from us.
// fontSize > 0 sets the window's font size where the terminal supports it.
func OpenInTerminal(fontSize int, argv ...string) error {
	for _, t := range terminals() {
		if !exists(t.path) {
			continue
		}
		var args []string
		if fontSize > 0 && t.font != nil {
			args = append(args, t.font(fontSize)...)
		}
		args = append(append(args, t.args...), argv...)
		return startDetached(exec.Command(t.path, args...))
	}
	return errors.New("no terminal emulator found")
}

// TerminalSetsFontSize reports whether the terminal OpenInTerminal would use
// accepts a font size.
func TerminalSetsFontSize() bool {
	for _, t := range terminals() {
		if exists(t.path) {
			return t.font != nil
		}
	}
	return false
}

// ---- Konsole font ------------------------------------------------------------------

// iniValue returns key's value from an ini file (first match, any section).
func iniValue(path, key string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	for _, l := range strings.Split(string(b), "\n") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(l), key+"="); ok {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// konsoleFont is the font of Konsole's default profile, so a size change
// keeps the user's font. Falls back to the KDE fixed font, then fontconfig's
// "Monospace" at 10 pt.
func konsoleFont() (family string, size int) {
	var font string
	if p := iniValue(filepath.Join(configHome(), "konsolerc"), "DefaultProfile"); p != "" && !strings.ContainsAny(p, "/\\") {
		font = iniValue(filepath.Join(dataHome(), "konsole", p), "Font")
	}
	if font == "" {
		font = iniValue(filepath.Join(configHome(), "kdeglobals"), "fixed")
	}
	family, rest, _ := strings.Cut(font, ",")
	sizeStr, _, _ := strings.Cut(rest, ",")
	size, err := strconv.Atoi(strings.TrimSpace(sizeStr))
	if err != nil || size < 4 || size > 96 {
		size = 10
	}
	// the family ends up in a terminal control sequence: keep it plain
	family = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || r == ';' || r == '=' || r == ',' || (r >= 0x80 && r < 0xa0) {
			return -1
		}
		return r
	}, family)
	if family = strings.TrimSpace(family); family == "" || len(family) > 64 {
		family = "Monospace"
	}
	return family, size
}

// KonsoleFontFamily is the font family of Konsole's default profile.
func KonsoleFontFamily() string { f, _ := konsoleFont(); return f }

// KonsoleFontSequence is the control sequence that changes the font size of
// the Konsole session it is written to (a temporary profile change that
// ends with the session). size 0 restores the profile's own size.
func KonsoleFontSequence(size int) string {
	family, def := konsoleFont()
	if size <= 0 {
		size = def
	}
	return "\x1b]50;Font=" + family + "," + strconv.Itoa(size) + "\x07"
}

// InKonsole reports whether we run inside Konsole.
func InKonsole() bool { return os.Getenv("KONSOLE_VERSION") != "" }

func startDetached(cmd *exec.Cmd) error {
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

// StartDetached runs this program with args in the background.
func StartDetached(args ...string) error {
	exe, err := Executable()
	if err != nil {
		return err
	}
	return startDetached(exec.Command(exe, args...))
}

// ---- desktop entries ---------------------------------------------------------------

const marker = "X-IVPN-TUI=true"

func dataHome() string {
	if d := os.Getenv("XDG_DATA_HOME"); d != "" {
		return d
	}
	return filepath.Join(os.Getenv("HOME"), ".local", "share")
}

func configHome() string {
	if d := os.Getenv("XDG_CONFIG_HOME"); d != "" {
		return d
	}
	return filepath.Join(os.Getenv("HOME"), ".config")
}

// AutostartPath is the tray's login autostart entry.
func AutostartPath() string { return filepath.Join(configHome(), "autostart", "ivpn-tui-tray.desktop") }

// MenuEntryPath is the TUI's application-menu entry.
func MenuEntryPath() string { return filepath.Join(dataHome(), "applications", "ivpn-tui.desktop") }

// quoteExec quotes a path for a desktop entry Exec key (freedesktop spec).
func quoteExec(p string) string {
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "`", "\\`", `$`, `\$`)
	return `"` + r.Replace(p) + `"`
}

func entry(name, comment, exec string, extra ...string) string {
	lines := []string{"[Desktop Entry]", "Type=Application", "Name=" + name, "Comment=" + comment,
		"Exec=" + exec, "Icon=network-vpn", "Terminal=false", marker}
	return strings.Join(append(lines, extra...), "\n") + "\n"
}

// ours reports whether path holds an entry we wrote (never touch others).
func ours(path string) bool {
	b, err := os.ReadFile(path)
	return err == nil && bytes.Contains(b, []byte(marker))
}

func writeEntry(path, content string) error {
	if exists(path) && !ours(path) {
		return fmt.Errorf("%s exists and was not created by ivpn-tui", path)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(content), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func removeEntry(path string) error {
	if !exists(path) {
		return nil
	}
	if !ours(path) {
		return fmt.Errorf("%s was not created by ivpn-tui", path)
	}
	return os.Remove(path)
}

// AutostartEnabled reports whether the tray starts at login.
func AutostartEnabled() bool { return ours(AutostartPath()) }

// SetAutostart adds or removes the tray's login autostart entry.
func SetAutostart(on bool) error {
	if !on {
		return removeEntry(AutostartPath())
	}
	exe, err := Executable()
	if err != nil {
		return err
	}
	return writeEntry(AutostartPath(), entry("IVPN tray (ivpn-tui)", "VPN status and quick actions",
		quoteExec(exe)+" tray", "X-GNOME-Autostart-enabled=true", "NoDisplay=true"))
}

// MenuEntryEnabled reports whether the TUI has an app-menu entry.
func MenuEntryEnabled() bool { return ours(MenuEntryPath()) }

// SetMenuEntry adds or removes the TUI's application-menu entry. It starts
// without a terminal; the program then opens one for itself.
func SetMenuEntry(on bool) error {
	if !on {
		return removeEntry(MenuEntryPath())
	}
	exe, err := Executable()
	if err != nil {
		return err
	}
	return writeEntry(MenuEntryPath(), entry("ivpn-tui", "IVPN VPN client (terminal UI)", quoteExec(exe),
		"Categories=Network;Security;", "Keywords=vpn;ivpn;privacy;", "Actions=tray;",
		"", "[Desktop Action tray]", "Name=Start tray icon", "Exec="+quoteExec(exe)+" tray"))
}

// ---- notifications -----------------------------------------------------------------

// Notifier shows desktop notifications, replacing its previous one so
// repeated events don't pile up.
type Notifier struct {
	conn   *dbus.Conn
	lastID uint32
}

func NewNotifier() *Notifier {
	conn, err := dbus.SessionBus()
	if err != nil {
		return &Notifier{}
	}
	return &Notifier{conn: conn}
}

// Notify shows summary/body; urgent ones stay until dismissed.
func (n *Notifier) Notify(summary, body string, urgent bool) {
	if n == nil || n.conn == nil {
		return
	}
	urgency := byte(1)
	timeout := int32(6000)
	if urgent {
		urgency, timeout = 2, 0
	}
	hints := map[string]dbus.Variant{"urgency": dbus.MakeVariant(urgency)}
	obj := n.conn.Object("org.freedesktop.Notifications", "/org/freedesktop/Notifications")
	call := obj.Call("org.freedesktop.Notifications.Notify", 0, "ivpn-tui", n.lastID, "network-vpn",
		textsafe.Clean(summary), textsafe.Clean(body), []string{}, hints, timeout)
	if call.Err == nil {
		_ = call.Store(&n.lastID)
	}
}

// ---- dialogs -----------------------------------------------------------------------

// ErrNoDialog means neither kdialog nor zenity is installed.
var ErrNoDialog = errors.New("no dialog program (kdialog or zenity) installed")

// AskPassword shows a password dialog. ok is false when the user cancels.
func AskPassword(title, text string) (pw string, ok bool, err error) {
	var cmd *exec.Cmd
	switch {
	case exists("/usr/bin/kdialog"):
		cmd = exec.Command("/usr/bin/kdialog", "--title", title, "--password", text)
	case exists("/usr/bin/zenity"):
		cmd = exec.Command("/usr/bin/zenity", "--password", "--title", title)
	default:
		return "", false, ErrNoDialog
	}
	out, err := cmd.Output()
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return "", false, nil // cancelled
		}
		return "", false, err
	}
	return strings.TrimRight(string(out), "\r\n"), true, nil
}
