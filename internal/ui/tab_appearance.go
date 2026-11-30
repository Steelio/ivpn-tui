package ui

import (
	"fmt"
	"maps"
	"os"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/Steelio/ivpn-tui/internal/desktop"
)

// Font sizes offered in Settings (points); 0 = the terminal's own size.
var fontSizes = []int{0, 9, 10, 11, 12, 13, 14, 16, 18, 20, 24, 28}

// overlay takes over the Appearance screen while a theme or a color is
// being chosen; it previews live and reports done when closed.
type overlay interface {
	update(m *Model, k tea.KeyMsg) (done bool, cmd tea.Cmd)
	view(m *Model, w, h int) string
	hints() []string
}

// appearanceTab is a settings form plus the theme and color choosers.
type appearanceTab struct {
	*form
	open overlay
}

func newAppearanceTab() *appearanceTab {
	t := &appearanceTab{}
	t.form = newForm("Appearance", func(m *Model) []row { return appearanceRows(m, t) })
	return t
}

func (t *appearanceTab) capturing() bool { return t.open != nil || t.form.capturing() }

func (t *appearanceTab) hints(m *Model) []string {
	if t.open != nil {
		return t.open.hints()
	}
	return t.form.hints(m)
}

func (t *appearanceTab) update(m *Model, k tea.KeyMsg) tea.Cmd {
	if t.open != nil {
		done, cmd := t.open.update(m, k)
		if done {
			t.open = nil
		}
		return cmd
	}
	return t.form.update(m, k)
}

func (t *appearanceTab) view(m *Model, w, h int) string {
	if t.open != nil {
		return t.open.view(m, w, h)
	}
	return t.form.view(m, w, h)
}

// themeChooser lists the themes with their colors; moving previews.
type themeChooser struct {
	orig string
	cur  int
}

func newThemeChooser(m *Model) *themeChooser {
	c := &themeChooser{orig: themeByID(m.cfg.Theme).id}
	for i, th := range themes {
		if th.id == c.orig {
			c.cur = i
		}
	}
	return c
}

func (c *themeChooser) hints() []string {
	return []string{keyHint("↑↓", "preview"), keyHint("enter", "use"), keyHint("esc", "cancel")}
}

func (c *themeChooser) update(m *Model, k tea.KeyMsg) (bool, tea.Cmd) {
	switch k.String() {
	case "esc", "q":
		m.applyTheme()
		return true, nil
	case "enter", " ":
		m.cfg.Theme = themes[c.cur].id
		_ = m.cfg.Save()
		m.applyTheme()
		return true, m.flash("Theme: "+themes[c.cur].name, false)
	case "up", "k", "left", "h", "shift+tab":
		c.cur = (c.cur + len(themes) - 1) % len(themes)
	case "down", "j", "right", "l", "tab":
		c.cur = (c.cur + 1) % len(themes)
	case "home", "g":
		c.cur = 0
	case "end", "G":
		c.cur = len(themes) - 1
	default:
		return false, nil
	}
	tmp := *m.cfg
	tmp.Theme = themes[c.cur].id
	applyTheme(&tmp)
	m.spin.Style = lipgloss.NewStyle().Foreground(cAccent)
	return false, nil
}

func (c *themeChooser) view(m *Model, w, h int) string {
	nameW := 0
	for _, th := range themes {
		nameW = max(nameW, lipgloss.Width(th.name))
	}
	var lines []string
	for i, th := range themes {
		marker, name := "  ", lipgloss.NewStyle().Width(nameW).Render(th.name)
		if i == c.cur {
			marker, name = sKey.Render("▸ "), sBold.Width(nameW).Render(th.name)
		}
		cur := "  "
		if th.id == c.orig {
			cur = sMuted.Render(" ✓")
		}
		lines = append(lines, marker+name+cur+"  "+themeStrip(th))
	}
	list := strings.Join(lines, "\n")
	help := themes[c.cur].help
	if n := len(m.cfg.Colors); n > 0 && !themes[c.cur].p.mono {
		help += fmt.Sprintf(" Your %d custom color(s) stay on top of any theme.", n)
	}
	prev := samplePanel()
	body := list
	if w-4 >= lipgloss.Width(list)+lipgloss.Width(prev)+4 {
		body = lipgloss.JoinHorizontal(lipgloss.Top, list, "    ", prev)
	}
	out := sTitle.Render("Theme") + "\n\n" + body + "\n\n" + sMuted.Width(min(w-4, 100)).Render(help)
	return lipgloss.NewStyle().Padding(1, 2).MaxHeight(h).Render(out)
}

// themeStrip shows a theme's main colors as small blocks.
func themeStrip(th themeDef) string {
	if th.p.mono {
		return sMuted.Render("plain text")
	}
	var b strings.Builder
	for _, c := range []lipgloss.TerminalColor{th.p.text, th.p.accent, th.p.good, th.p.warn, th.p.bad, th.p.fav, th.p.muted} {
		if _, none := c.(lipgloss.NoColor); none {
			c = lipgloss.Color("7")
		}
		b.WriteString(lipgloss.NewStyle().Foreground(c).Render("██"))
	}
	return b.String()
}

// appearanceRows control the theme, colors, text and layout. Every change
// applies immediately.
func appearanceRows(m *Model, t *appearanceTab) []row {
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
		section("Theme and text"),
		{label: "Theme", value: cur.name + "  " + themeStrip(cur),
			help:     cur.help + " Enter lists all themes; ←→ to cycle.",
			activate: func() tea.Cmd { t.open = newThemeChooser(m); return nil },
			left:     cycleTheme(-1), right: cycleTheme(1)},
		{label: "Bold text", value: onOff(m.cfg.BoldText), help: "Draws all text in bold, which is easier to read on some screens.",
			activate: func() tea.Cmd { m.cfg.BoldText = !m.cfg.BoldText; return save() }},
		{label: "Font size", value: sizeName, help: fontHelp + " ←→ to change.",
			activate: cycleSize(1), left: cycleSize(-1), right: cycleSize(1)},
		{label: "Dashboard width", value: dashWidthName(width),
			help:     "Width of the Dashboard card. Fit content grows it so lines don't wrap (up to the window width). ←→ to change.",
			activate: cycleWidth(1), left: cycleWidth(-1), right: cycleWidth(1)},
		section("Colors"),
	}
	return append(rows, colorRows(m, t, save)...)
}

func colorRows(m *Model, t *appearanceTab, save func() tea.Cmd) []row {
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
		noop := func() tea.Cmd { return nil }
		row := row{
			label: r.label, value: swatch(cur, label),
			help: r.help + " Enter opens the color picker.",
			activate: func() tea.Cmd {
				t.open = newColorPicker(m, r)
				return nil
			},
			left: noop, right: noop,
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

// saveColor stores a color override ("" = back to the theme's color).
func (m *Model) saveColor(r colorRole, v string) tea.Cmd {
	if v == "" {
		delete(m.cfg.Colors, r.key)
	} else {
		if m.cfg.Colors == nil {
			m.cfg.Colors = map[string]string{}
		}
		m.cfg.Colors[r.key] = v
	}
	_ = m.cfg.Save()
	m.applyTheme()
	return m.flash(r.label+" color saved", false)
}

// previewColor shows the UI with one color changed, without saving it.
func (m *Model) previewColor(key, v string) {
	tmp := *m.cfg
	tmp.Colors = maps.Clone(m.cfg.Colors)
	if tmp.Colors == nil {
		tmp.Colors = map[string]string{}
	}
	if v == "" {
		delete(tmp.Colors, key)
	} else {
		tmp.Colors[key] = v
	}
	applyTheme(&tmp)
	m.spin.Style = lipgloss.NewStyle().Foreground(cAccent)
}

// paletteNow is the palette in effect (theme plus overrides).
func paletteNow() palette {
	return palette{accent: cAccent, good: cGood, warn: cWarn, bad: cBad, muted: cMuted, text: cText,
		subtle: cSubtle, selBg: cSelBg, fav: cFav, barBg: cBarBg, onAccent: cTabActv, mono: monoMode}
}
