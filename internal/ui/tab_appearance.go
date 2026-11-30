package ui

import (
	"fmt"
	"os"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/swooski/ivpn-tui/internal/desktop"
)

// Font sizes offered in Settings (points); 0 = the terminal's own size.
var fontSizes = []int{0, 9, 10, 11, 12, 13, 14, 16, 18, 20, 24, 28}

// appearanceRows control the theme, colors, text and layout. Every change
// applies immediately.
func appearanceRows(m *Model) []row {
	save := func() tea.Cmd {
		_ = m.cfg.Save()
		m.applyTheme()
		return nil
	}
	cur := themeByID(m.cfg.Theme)
	cycleTheme := func(d int) func() tea.Cmd {
		return func() tea.Cmd {
			m.cfg.Theme = cycle(themeIDs(), cur.id, d)
			return save()
		}
	}

	size := m.cfg.FontSize
	sizeName := sMuted.Render("terminal default")
	if size > 0 {
		sizeName = fmt.Sprintf("%d pt", size)
	}
	cycleSize := func(d int) func() tea.Cmd {
		return func() tea.Cmd {
			m.cfg.FontSize = cycle(fontSizes, size, d)
			_ = m.cfg.Save()
			if m.liveFont() {
				// a single write; Konsole then resizes the grid and we redraw
				_, _ = os.Stdout.WriteString(desktop.KonsoleFontSequence(m.cfg.FontSize))
			}
			return nil
		}
	}
	fontHelp := "Font size for the terminal window ivpn-tui opens itself (from the app menu or the tray). "
	switch {
	case m.liveFont():
		fontHelp = "Font size of this window; applies now and to every window ivpn-tui opens."
	case !desktop.TerminalSetsFontSize():
		fontHelp = "Your terminal can't be given a font size by ivpn-tui. Use its own zoom (usually Ctrl + and Ctrl −)."
	default:
		fontHelp += "For this terminal, use its own zoom (usually Ctrl + and Ctrl −)."
	}

	width := m.cfg.DashboardWidth
	cycleWidth := func(d int) func() tea.Cmd {
		return func() tea.Cmd {
			m.cfg.DashboardWidth = cycle(dashWidths, width, d)
			return save()
		}
	}

	rows := []row{
		section("Appearance"),
		{label: "Theme", value: cur.name, help: cur.help + " ←→ to change.",
			activate: cycleTheme(1), left: cycleTheme(-1), right: cycleTheme(1)},
		{label: "Bold text", value: onOff(m.cfg.BoldText), help: "Draws all text in bold, which is easier to read on some screens.",
			activate: func() tea.Cmd { m.cfg.BoldText = !m.cfg.BoldText; return save() }},
		{label: "Font size", value: sizeName, help: fontHelp + " ←→ to change.",
			activate: cycleSize(1), left: cycleSize(-1), right: cycleSize(1)},
		{label: "Dashboard width", value: dashWidthName(width),
			help:     "Width of the Dashboard card. Fit content grows it so lines don't wrap (up to the window width). ←→ to change.",
			activate: cycleWidth(1), left: cycleWidth(-1), right: cycleWidth(1)},
		section("Colors"),
	}
	return append(rows, colorRows(m, save)...)
}

func colorRows(m *Model, save func() tea.Cmd) []row {
	var rows []row
	custom := 0
	for _, r := range colorRoles {
		r := r
		p := paletteNow()
		cur := *r.ptr(&p)
		val, ok := parseColor(m.cfg.Colors[r.key])
		label := sMuted.Render("theme")
		if ok {
			custom++
			label = val + sMuted.Render("  custom")
		}
		row := row{
			label: r.label, value: swatch(cur, label),
			help: r.help + " Enter sets a color; empty input goes back to the theme's.",
			edit: &editSpec{
				prompt:      r.label + ": #RRGGBB, #RGB or a terminal color number 0-255 (empty = theme color)",
				initial:     val,
				placeholder: "#RRGGBB",
				submit: func(v string) tea.Cmd {
					if v == "" {
						delete(m.cfg.Colors, r.key)
						return save()
					}
					c, ok := parseColor(v)
					if !ok {
						return m.flash("Not a color: use #RRGGBB, #RGB or 0-255", true)
					}
					if m.cfg.Colors == nil {
						m.cfg.Colors = map[string]string{}
					}
					m.cfg.Colors[r.key] = c
					return save()
				},
			},
		}
		if monoMode {
			row.disabled = "The No color theme uses no colors; pick another theme first"
		}
		rows = append(rows, row)
	}
	reset := row{
		label: "Reset colors", value: sMuted.Render(fmt.Sprintf("%d custom", custom)),
		help: "Go back to the theme's colors for every role.",
		activate: func() tea.Cmd {
			m.cfg.Colors = nil
			_ = save()
			return m.flash("Colors reset to the theme", false)
		},
	}
	if custom == 0 {
		reset.disabled = "No custom colors set"
	}
	return append(rows, reset)
}

// paletteNow is the palette in effect (theme plus overrides).
func paletteNow() palette {
	return palette{accent: cAccent, good: cGood, warn: cWarn, bad: cBad, muted: cMuted, text: cText,
		subtle: cSubtle, selBg: cSelBg, fav: cFav, barBg: cBarBg, onAccent: cTabActv, mono: monoMode}
}
