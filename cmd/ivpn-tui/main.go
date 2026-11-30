// ivpn-tui is a lightweight front-end for the IVPN daemon (ivpn-service),
// replacing the Electron UI.
//
//	ivpn-tui        full UI in the terminal (opens a terminal if started without one)
//	ivpn-tui tray   background tray icon with status and quick actions
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/swooski/ivpn-tui/internal/config"
	"github.com/swooski/ivpn-tui/internal/desktop"
	"github.com/swooski/ivpn-tui/internal/instance"
	"github.com/swooski/ivpn-tui/internal/tray"
	"github.com/swooski/ivpn-tui/internal/ui"
)

var version = "0.1.0" // overridden with -ldflags "-X main.version=..."

var ownWindow bool

func main() {
	showVersion := flag.Bool("version", false, "print version and exit")
	flag.BoolVar(&ownWindow, desktop.OwnWindowFlag[1:], false, "(internal) running in a terminal window ivpn-tui opened")
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "usage: ivpn-tui [tray]\n\n  (no command)  full UI in the terminal\n  tray          tray icon with status and quick actions\n\n")
		flag.PrintDefaults()
	}
	flag.Parse()
	if *showVersion {
		fmt.Println("ivpn-tui", version)
		return
	}
	switch flag.Arg(0) {
	case "":
		runTUI()
	case "tray":
		if err := tray.Run(version); err != nil {
			fail(err.Error())
		}
	default:
		flag.Usage()
		os.Exit(2)
	}
}

func hasTTY() bool {
	tty, err := os.Open("/dev/tty")
	if err != nil {
		return false
	}
	tty.Close()
	return true
}

// fail reports an error on stderr, or as a notification when there is no
// terminal to read it.
func fail(msg string) {
	if hasTTY() {
		fmt.Fprintln(os.Stderr, "ivpn-tui:", msg)
	} else {
		desktop.NewNotifier().Notify("ivpn-tui", msg, false)
	}
	os.Exit(1)
}

func runTUI() {
	if instance.Running(instance.TUI) {
		fail("ivpn-tui is already open in another window")
	}
	if !hasTTY() {
		// started from the app menu or a file manager: open a terminal for ourselves
		exe, err := desktop.Executable()
		if err == nil {
			err = desktop.OpenInTerminal(config.Load().FontSize, exe, desktop.OwnWindowFlag)
		}
		if err != nil {
			fail("needs a terminal and could not open one: " + err.Error())
		}
		return
	}
	release, err := instance.Acquire(instance.TUI)
	if errors.Is(err, instance.ErrRunning) {
		fail("ivpn-tui is already open in another window")
	}
	if err != nil {
		fail(err.Error())
	}
	defer release()

	m := ui.New(version, config.Load())
	m.SetOwnWindow(ownWindow)
	if _, err := tea.NewProgram(m, tea.WithAltScreen()).Run(); err != nil {
		release()
		fail(err.Error())
	}
}
