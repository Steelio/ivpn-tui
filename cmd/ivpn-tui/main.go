// ivpn-tui is a lightweight terminal front-end for the IVPN daemon
// (ivpn-service), replacing the Electron UI.
package main

import (
	"flag"
	"fmt"
	"os"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/swooski/ivpn-tui/internal/config"
	"github.com/swooski/ivpn-tui/internal/ui"
)

var version = "0.1.0" // overridden with -ldflags "-X main.version=..."

func main() {
	showVersion := flag.Bool("version", false, "print version and exit")
	flag.Parse()
	if *showVersion {
		fmt.Println("ivpn-tui", version)
		return
	}

	// Bubble Tea falls back to /dev/tty when stdin is not a terminal; without
	// one (cron, IDE run panes, piped shells) say so plainly.
	if tty, err := os.Open("/dev/tty"); err != nil {
		fmt.Fprintln(os.Stderr, "ivpn-tui needs an interactive terminal; run it from a terminal window.")
		os.Exit(1)
	} else {
		tty.Close()
	}

	m := ui.New(version, config.Load())
	if _, err := tea.NewProgram(m, tea.WithAltScreen()).Run(); err != nil {
		fmt.Fprintln(os.Stderr, "ivpn-tui:", err)
		os.Exit(1)
	}
}
