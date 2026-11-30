package ui

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/charmbracelet/bubbles/cursor"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// ---- color math ----------------------------------------------------------------

// rgb is a color with channels in 0..1.
type rgb struct{ r, g, b float64 }

func hexRGB(s string) (rgb, bool) {
	if !hexColor.MatchString(s) {
		return rgb{}, false
	}
	s, _ = parseColor(s) // normalizes #rgb
	n, err := strconv.ParseUint(s[1:], 16, 32)
	if err != nil {
		return rgb{}, false
	}
	return rgb{float64(n>>16&0xff) / 255, float64(n>>8&0xff) / 255, float64(n&0xff) / 255}, true
}

func (c rgb) hex() string {
	ch := func(v float64) int { return int(math.Round(math.Max(0, math.Min(1, v)) * 255)) }
	return fmt.Sprintf("#%02X%02X%02X", ch(c.r), ch(c.g), ch(c.b))
}

// hslRGB converts hue (degrees), saturation and lightness (0..1).
func hslRGB(h, s, l float64) rgb {
	h = math.Mod(math.Mod(h, 360)+360, 360) / 360
	if s == 0 {
		return rgb{l, l, l}
	}
	q := l * (1 + s)
	if l >= 0.5 {
		q = l + s - l*s
	}
	p := 2*l - q
	f := func(t float64) float64 {
		t = math.Mod(t+1, 1)
		switch {
		case t < 1.0/6:
			return p + (q-p)*6*t
		case t < 0.5:
			return q
		case t < 2.0/3:
			return p + (q-p)*(2.0/3-t)*6
		}
		return p
	}
	return rgb{f(h + 1.0/3), f(h), f(h - 1.0/3)}
}

func (c rgb) hsl() (h, s, l float64) {
	mx := math.Max(c.r, math.Max(c.g, c.b))
	mn := math.Min(c.r, math.Min(c.g, c.b))
	l = (mx + mn) / 2
	d := mx - mn
	if d == 0 {
		return 0, 0, l
	}
	s = d / (1 - math.Abs(2*l-1))
	switch mx {
	case c.r:
		h = math.Mod((c.g-c.b)/d, 6)
	case c.g:
		h = (c.b-c.r)/d + 2
	default:
		h = (c.r-c.g)/d + 4
	}
	h = math.Mod(h*60+360, 360)
	return h, math.Min(s, 1), l
}

// xterm's default colors for the 16 terminal colors. The real ones depend
// on the terminal's theme; these are only used as a starting point.
var ansi16 = [16]string{
	"#000000", "#CD0000", "#00CD00", "#CDCD00", "#0000EE", "#CD00CD", "#00CDCD", "#E5E5E5",
	"#7F7F7F", "#FF0000", "#00FF00", "#FFFF00", "#5C5CFF", "#FF00FF", "#00FFFF", "#FFFFFF",
}

func ansiRGB(n int) rgb {
	switch {
	case n < 16:
		c, _ := hexRGB(ansi16[n])
		return c
	case n < 232:
		lv := [6]float64{0, 95, 135, 175, 215, 255}
		n -= 16
		return rgb{lv[n/36] / 255, lv[n/6%6] / 255, lv[n%6] / 255}
	}
	g := float64(8+10*(n-232)) / 255
	return rgb{g, g, g}
}

// colorRGB approximates how a palette color looks on this terminal.
func colorRGB(c lipgloss.TerminalColor) (rgb, bool) {
	switch v := c.(type) {
	case lipgloss.AdaptiveColor:
		if lipgloss.HasDarkBackground() {
			return colorRGB(lipgloss.Color(v.Dark))
		}
		return colorRGB(lipgloss.Color(v.Light))
	case lipgloss.Color:
		if x, ok := hexRGB(string(v)); ok {
			return x, true
		}
		if n, err := strconv.Atoi(string(v)); err == nil && n >= 0 && n <= 255 {
			return ansiRGB(n), true
		}
	}
	return rgb{}, false
}

// ---- swatches ------------------------------------------------------------------

type swatchRow struct {
	name   string
	colors []string
}

var swatchRows = func() []swatchRow {
	shades := []struct {
		name string
		s, l float64
	}{{"pastel", .70, .85}, {"light", .75, .72}, {"bright", .80, .60}, {"vivid", .85, .50}, {"deep", .80, .38}, {"dark", .70, .25}}
	var rows []swatchRow
	for _, sh := range shades {
		r := swatchRow{name: sh.name}
		for h := 0; h < 360; h += 30 {
			r.colors = append(r.colors, hslRGB(float64(h), sh.s, sh.l).hex())
		}
		rows = append(rows, r)
	}
	grays := swatchRow{name: "grays"}
	for i := 0; i < 12; i++ {
		grays.colors = append(grays.colors, hslRGB(0, 0, float64(i)/11).hex())
	}
	term1, term2 := swatchRow{name: "terminal"}, swatchRow{name: ""}
	for i := 0; i < 8; i++ {
		term1.colors = append(term1.colors, strconv.Itoa(i))
		term2.colors = append(term2.colors, strconv.Itoa(i+8))
	}
	return append(rows, grays, term1, term2)
}()

// ---- picker --------------------------------------------------------------------

const (
	sliderHue = iota
	sliderSat
	sliderLight
	numSliders
)

// colorPicker edits one color role with swatches, HSL sliders or typed
// input. Every change previews live across the whole UI; enter keeps it,
// esc puts the old color back.
type colorPicker struct {
	role    colorRole
	orig    string // saved override, "" = theme color
	value   string // current pick, "" = theme color
	h, s, l float64
	row     int // swatch rows first, then the sliders
	col     int
	typing  bool
	input   textinput.Model
}

func newColorPicker(m *Model, r colorRole) *colorPicker {
	ti := textinput.New()
	ti.Cursor.SetMode(cursor.CursorStatic)
	ti.Prompt = "› "
	ti.Placeholder = "#RRGGBB or 0-255"
	ti.CharLimit = 7
	p := &colorPicker{role: r, input: ti}
	p.orig, _ = parseColor(m.cfg.Colors[r.key])
	p.value = p.orig
	p.syncHSL(m)
	// start on the swatch closest to the current color
	cur := p.rgbNow(m)
	best := math.Inf(1)
	for ri, sr := range swatchRows {
		for ci, c := range sr.colors {
			x, _ := colorRGB(lipgloss.Color(c))
			d := sq(x.r-cur.r) + sq(x.g-cur.g) + sq(x.b-cur.b)
			if c == p.value {
				d = -1
			}
			if d < best {
				best, p.row, p.col = d, ri, ci
			}
		}
	}
	return p
}

func sq(v float64) float64 { return v * v }

// themeColor is the theme's own color for the role.
func (p *colorPicker) themeColor(m *Model) lipgloss.TerminalColor {
	pal := themeByID(m.cfg.Theme).p
	return *p.role.ptr(&pal)
}

func (p *colorPicker) rgbNow(m *Model) rgb {
	var c lipgloss.TerminalColor = lipgloss.Color(p.value)
	if p.value == "" {
		c = p.themeColor(m)
	}
	if x, ok := colorRGB(c); ok {
		return x
	}
	return rgb{.75, .75, .75} // the terminal's default color: unknown
}

// syncHSL points the sliders at the current pick, keeping the hue of grays.
func (p *colorPicker) syncHSL(m *Model) {
	h, s, l := p.rgbNow(m).hsl()
	if s > 0.001 {
		p.h = h
	}
	p.s, p.l = s, l
}

func (p *colorPicker) set(m *Model, v string, fromSliders bool) {
	p.value = v
	if !fromSliders {
		p.syncHSL(m)
	}
	m.previewColor(p.role.key, v)
}

func (p *colorPicker) onSlider() bool { return p.row >= len(swatchRows) }

func (p *colorPicker) hints() []string {
	if p.typing {
		return []string{keyHint("enter", "use"), keyHint("esc", "back")}
	}
	move := keyHint("←→↑↓", "pick")
	if p.onSlider() {
		move = keyHint("←→", "adjust") + " " + keyHint("shift", "faster")
	}
	return []string{move, keyHint("enter", "save"), keyHint("#", "type"), keyHint("t", "theme color"), keyHint("esc", "cancel")}
}

// update handles a key; done reports that the picker closed.
func (p *colorPicker) update(m *Model, k tea.KeyMsg) (done bool, cmd tea.Cmd) {
	if p.typing {
		switch k.String() {
		case "esc":
			p.typing = false
			p.input.Blur()
			return false, nil
		case "enter":
			v := strings.TrimSpace(p.input.Value())
			c, ok := parseColor(v)
			if !ok {
				return false, m.flash("Not a color: use #RRGGBB, #RGB or 0-255", true)
			}
			p.typing = false
			p.input.Blur()
			p.set(m, c, false)
			return false, nil
		}
		p.input, cmd = p.input.Update(k)
		return false, cmd
	}

	last := len(swatchRows) + numSliders - 1
	switch k.String() {
	case "esc", "q":
		m.applyTheme()
		return true, nil
	case "enter", " ":
		return true, m.saveColor(p.role, p.value)
	case "#":
		p.typing = true
		p.input.SetValue(p.value)
		p.input.CursorEnd()
		p.input.Focus()
		return false, nil
	case "t", "delete":
		p.set(m, "", false)
		return false, nil
	case "up", "k":
		if p.row > 0 {
			p.row--
			p.pickSwatch(m)
		}
	case "down", "j", "tab":
		if p.row < last {
			p.row++
			p.pickSwatch(m)
		}
	case "shift+tab":
		if p.row > 0 {
			p.row--
			p.pickSwatch(m)
		}
	case "home", "g":
		p.row, p.col = 0, 0
		p.pickSwatch(m)
	case "end", "G":
		p.row = last
	case "left", "h":
		p.horizontal(m, -1, false)
	case "right", "l":
		p.horizontal(m, 1, false)
	case "shift+left", "H":
		p.horizontal(m, -1, true)
	case "shift+right", "L":
		p.horizontal(m, 1, true)
	}
	return false, nil
}

func (p *colorPicker) pickSwatch(m *Model) {
	if p.onSlider() {
		return
	}
	cs := swatchRows[p.row].colors
	if p.col >= len(cs) {
		p.col = len(cs) - 1
	}
	p.set(m, cs[p.col], false)
}

func (p *colorPicker) horizontal(m *Model, d int, fast bool) {
	if !p.onSlider() {
		n := len(swatchRows[p.row].colors)
		if fast {
			d *= 3
		}
		p.col = ((p.col+d)%n + n) % n
		p.pickSwatch(m)
		return
	}
	step := map[bool][numSliders]float64{false: {5, .02, .02}, true: {30, .10, .10}}[fast]
	switch p.row - len(swatchRows) {
	case sliderHue:
		p.h = math.Mod(p.h+float64(d)*step[sliderHue]+360, 360)
	case sliderSat:
		p.s = clamp01(p.s + float64(d)*step[sliderSat])
	case sliderLight:
		p.l = clamp01(p.l + float64(d)*step[sliderLight])
	}
	p.set(m, hslRGB(p.h, p.s, p.l).hex(), true)
}

func clamp01(v float64) float64 { return math.Max(0, math.Min(1, v)) }

// ---- view ----------------------------------------------------------------------

func (p *colorPicker) view(m *Model, w, h int) string {
	title := sTitle.Render(p.role.label+" color") + "  " + sMuted.Render(p.role.help)

	var grid []string
	for ri, sr := range swatchRows {
		marker := "  "
		if ri == p.row {
			marker = sKey.Render("▸ ")
		}
		line := marker + sMuted.Render(fmt.Sprintf("%-9s", sr.name))
		for ci, c := range sr.colors {
			cell := lipgloss.NewStyle().Foreground(lipgloss.Color(c)).Render("██")
			if ri == p.row && ci == p.col {
				line += sBold.Render("[") + cell + sBold.Render("]")
			} else {
				line += " " + cell + " "
			}
		}
		grid = append(grid, line)
	}

	const barW = 36
	sliders := []struct {
		name, val string
		pos       float64
		at        func(t float64) rgb
	}{
		{"Hue", fmt.Sprintf("%3.0f°", p.h), p.h / 360, func(t float64) rgb { return hslRGB(t*360, math.Max(p.s, .5), clampL(p.l)) }},
		{"Saturation", fmt.Sprintf("%3.0f%%", p.s*100), p.s, func(t float64) rgb { return hslRGB(p.h, t, clampL(p.l)) }},
		{"Lightness", fmt.Sprintf("%3.0f%%", p.l*100), p.l, func(t float64) rgb { return hslRGB(p.h, p.s, t) }},
	}
	var adj []string
	for i, sl := range sliders {
		marker := "  "
		if p.row == len(swatchRows)+i {
			marker = sKey.Render("▸ ")
		}
		knob := int(math.Round(sl.pos * (barW - 1)))
		var b strings.Builder
		for x := 0; x < barW; x++ {
			c := sl.at(float64(x) / (barW - 1)).hex()
			ch := "█"
			if x == knob {
				ch = "┃"
				b.WriteString(lipgloss.NewStyle().Foreground(cText).Background(lipgloss.Color(c)).Bold(true).Render(ch))
				continue
			}
			b.WriteString(lipgloss.NewStyle().Foreground(lipgloss.Color(c)).Render(ch))
		}
		adj = append(adj, marker+sMuted.Render(fmt.Sprintf("%-11s", sl.name))+b.String()+" "+sText.Render(sl.val))
	}

	newC := p.describe(m, p.value)
	oldC := p.describe(m, p.orig)
	result := sMuted.Render("New  ") + newC + sMuted.Render("    was  ") + oldC
	if p.typing {
		p.input.Width = 20
		result = sMuted.Render("Color ") + p.input.View() + sMuted.Render("  #RRGGBB, #RGB or a terminal color 0-255")
	}

	left := strings.Join([]string{
		sText.Render("Swatches"), strings.Join(grid, "\n"), "",
		sText.Render("Adjust"), strings.Join(adj, "\n"),
	}, "\n")
	// the whole UI previews live; the sample panel goes beside the controls
	// when there is room, below them when there is height, else nowhere
	prev := samplePanel()
	top := title + "\n\n"
	out := top + left + "\n\n" + result
	switch {
	case w-4 >= lipgloss.Width(left)+lipgloss.Width(prev)+4:
		out = top + lipgloss.JoinHorizontal(lipgloss.Top, left, "    ", prev) + "\n\n" + result
	case lipgloss.Height(out)+lipgloss.Height(prev)+3 <= h:
		out += "\n\n" + prev
	}
	return lipgloss.NewStyle().Padding(1, 2).MaxHeight(h).Render(out)
}

// clampL keeps hue and saturation bars visible at extreme lightness.
func clampL(l float64) float64 { return math.Max(.25, math.Min(.75, l)) }

func (p *colorPicker) describe(m *Model, v string) string {
	if v == "" {
		c := p.themeColor(m)
		name := "theme color"
		if x, ok := colorRGB(c); ok {
			name = x.hex() + sMuted.Render(" theme")
		}
		return swatch(c, name)
	}
	label := v
	if n, err := strconv.Atoi(v); err == nil {
		label = "terminal color " + strconv.Itoa(n)
	}
	return swatch(lipgloss.Color(v), label)
}

// samplePanel shows every role in use with the colors as they are now.
func samplePanel() string {
	const w = 26
	lines := []string{
		sTitle.Render("Title") + "  " + sKey.Render("k") + sMuted.Render(" key hint"),
		sText.Render("Normal text"),
		sMuted.Render("Secondary text"),
		sGood.Render("● on") + "  " + sWarn.Render("❚❚ paused") + "  " + sBad.Render("○ off"),
		sFav.Render("★") + sText.Render(" Favorite server"),
		sSelected.Width(w).Render("▸ Selected row"),
		sStatusBar.Width(w).Render(" Status bar"),
		button(cAccent, "Button") + " " + sAlert.Render(" alert "),
	}
	return sPanel.Render(sMuted.Render("Preview") + "\n" + strings.Join(lines, "\n"))
}
