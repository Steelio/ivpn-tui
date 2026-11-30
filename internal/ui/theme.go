package ui

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/swooski/ivpn-tui/internal/config"
)

// palette holds one color per role. Styles are built from it by applyTheme,
// so every screen follows the chosen theme and the user's overrides.
type palette struct {
	accent, good, warn, bad, muted, text, subtle, selBg, fav, barBg, onAccent lipgloss.TerminalColor
	// mono: no colors at all; selection and buttons use reverse video.
	mono bool
}

type themeDef struct {
	id, name, help string
	p              palette
}

func ad(light, dark string) lipgloss.AdaptiveColor {
	return lipgloss.AdaptiveColor{Light: light, Dark: dark}
}

var themes = []themeDef{
	{"default", "Default", "Soft colors that follow your terminal's light or dark background.", palette{
		accent: ad("#3B5BDB", "#7AA2F7"), good: ad("#2B8A3E", "#9ECE6A"), warn: ad("#C77C02", "#E0AF68"),
		bad: ad("#C92A2A", "#F7768E"), muted: ad("#868E96", "#565F89"), text: ad("#212529", "#C0CAF5"),
		subtle: ad("#DEE2E6", "#2F334D"), selBg: ad("#DBE4FF", "#283457"), fav: ad("#E67700", "#FF9E64"),
		barBg: ad("#F1F3F5", "#1F2335"), onAccent: ad("#FFFFFF", "#1A1B26"),
	}},
	{"high-contrast", "High contrast", "Brighter text and strong colors for easier reading.", palette{
		accent: ad("#0033CC", "#82AAFF"), good: ad("#006400", "#5AF78E"), warn: ad("#8A4B00", "#FFD75F"),
		bad: ad("#B00000", "#FF5F5F"), muted: ad("#3C3C3C", "#D0D0D0"), text: ad("#000000", "#FFFFFF"),
		subtle: ad("#555555", "#9E9E9E"), selBg: ad("#FFE066", "#005FAF"), fav: ad("#A04000", "#FFAF00"),
		barBg: ad("#E0E0E0", "#262626"), onAccent: ad("#FFFFFF", "#000000"),
	}},
	{"colorblind", "Color-blind friendly", "Blue for good and orange for bad instead of green and red (Okabe-Ito colors).", palette{
		accent: ad("#5A3E9B", "#CC99FF"), good: ad("#0060A0", "#56B4E9"), warn: ad("#7A6000", "#F0E442"),
		bad: ad("#B34700", "#FF8C42"), muted: ad("#6E6E6E", "#8A8A8A"), text: ad("#1A1A1A", "#E8E8E8"),
		subtle: ad("#CCCCCC", "#3A3A3A"), selBg: ad("#D6E9F8", "#1F3A55"), fav: ad("#CC79A7", "#E69FC8"),
		barBg: ad("#EEEEEE", "#202020"), onAccent: ad("#FFFFFF", "#000000"),
	}},
	{"terminal", "Terminal colors", "Uses your terminal's own 16-color palette, so your terminal theme decides the colors.", palette{
		accent: lipgloss.Color("12"), good: lipgloss.Color("10"), warn: lipgloss.Color("11"),
		bad: lipgloss.Color("9"), muted: lipgloss.Color("8"), text: lipgloss.NoColor{},
		subtle: lipgloss.Color("8"), selBg: lipgloss.Color("4"), fav: lipgloss.Color("3"),
		barBg: lipgloss.NoColor{}, onAccent: lipgloss.Color("0"),
	}},
	{"mono", "No color", "Plain text with bold and reverse video only.", palette{
		accent: lipgloss.NoColor{}, good: lipgloss.NoColor{}, warn: lipgloss.NoColor{}, bad: lipgloss.NoColor{},
		muted: lipgloss.NoColor{}, text: lipgloss.NoColor{}, subtle: lipgloss.NoColor{}, selBg: lipgloss.NoColor{},
		fav: lipgloss.NoColor{}, barBg: lipgloss.NoColor{}, onAccent: lipgloss.NoColor{}, mono: true,
	}},
}

func themeIDs() []string {
	ids := make([]string, len(themes))
	for i, t := range themes {
		ids[i] = t.id
	}
	return ids
}

func themeByID(id string) themeDef {
	for _, t := range themes {
		if t.id == id {
			return t
		}
	}
	return themes[0]
}

// colorRole is one user-overridable color.
type colorRole struct {
	key, label, help string
	ptr              func(p *palette) *lipgloss.TerminalColor
}

var colorRoles = []colorRole{
	{"text", "Text", "Normal text.", func(p *palette) *lipgloss.TerminalColor { return &p.text }},
	{"muted", "Secondary text", "Labels, hints and details. Make it brighter if it is hard to read.", func(p *palette) *lipgloss.TerminalColor { return &p.muted }},
	{"accent", "Accent", "Titles, keys and the active tab.", func(p *palette) *lipgloss.TerminalColor { return &p.accent }},
	{"good", "Good / on", "Connected, protections on.", func(p *palette) *lipgloss.TerminalColor { return &p.good }},
	{"warn", "Warning", "Paused, connecting, cautions.", func(p *palette) *lipgloss.TerminalColor { return &p.warn }},
	{"bad", "Bad / off", "Disconnected, errors, leaks.", func(p *palette) *lipgloss.TerminalColor { return &p.bad }},
	{"selection", "Selection", "Background of the selected row.", func(p *palette) *lipgloss.TerminalColor { return &p.selBg }},
	{"border", "Borders", "Panel borders and list highlights.", func(p *palette) *lipgloss.TerminalColor { return &p.subtle }},
	{"favorite", "Favorites", "Favorite star on the Servers screen.", func(p *palette) *lipgloss.TerminalColor { return &p.fav }},
	{"bar", "Status bar", "Background of the bottom status bar.", func(p *palette) *lipgloss.TerminalColor { return &p.barBg }},
	{"on-accent", "Text on color", "Text on colored buttons, badges and banners.", func(p *palette) *lipgloss.TerminalColor { return &p.onAccent }},
}

var hexColor = regexp.MustCompile(`^#([0-9a-fA-F]{3}|[0-9a-fA-F]{6})$`)

// parseColor accepts "#rgb", "#rrggbb" or an ANSI color number 0-255.
func parseColor(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if hexColor.MatchString(s) {
		if len(s) == 4 { // #rgb → #rrggbb
			s = "#" + strings.Repeat(s[1:2], 2) + strings.Repeat(s[2:3], 2) + strings.Repeat(s[3:4], 2)
		}
		return strings.ToUpper(s), true
	}
	if n, err := strconv.Atoi(s); err == nil && n >= 0 && n <= 255 {
		return strconv.Itoa(n), true
	}
	return "", false
}

// Color roles and the styles built from them. applyTheme rebuilds all of these.
var (
	cAccent, cGood, cWarn, cBad, cMuted, cText, cSubtle, cSelBg, cFav, cBarBg, cTabActv lipgloss.TerminalColor

	sTitle, sMuted, sText, sGood, sWarn, sBad, sFav, sBold, sSelected, sKey  lipgloss.Style
	sTab, sTabActive, sStatusBar, sPanel, sCard, sModal, sToastErr, sToastOK lipgloss.Style
	sAlert, sCaution, sBrand, sButton                                        lipgloss.Style

	// boldText makes all text bold (see emboldenAll).
	boldText bool
	monoMode bool
)

func init() { applyTheme(&config.Config{}) }

// applyTheme rebuilds every color and style from the config's theme, color
// overrides and text options.
func applyTheme(cfg *config.Config) {
	p := themeByID(cfg.Theme).p
	for _, r := range colorRoles {
		if v, ok := parseColor(cfg.Colors[r.key]); ok && !p.mono {
			*r.ptr(&p) = lipgloss.Color(v)
		}
	}
	cAccent, cGood, cWarn, cBad, cMuted, cText = p.accent, p.good, p.warn, p.bad, p.muted, p.text
	cSubtle, cSelBg, cFav, cBarBg, cTabActv = p.subtle, p.selBg, p.fav, p.barBg, p.onAccent
	boldText, monoMode = cfg.BoldText, p.mono

	ns := lipgloss.NewStyle
	sTitle = ns().Bold(true).Foreground(cAccent)
	sMuted = ns().Foreground(cMuted)
	sText = ns().Foreground(cText)
	sGood = ns().Foreground(cGood)
	sWarn = ns().Foreground(cWarn)
	sBad = ns().Foreground(cBad)
	sFav = ns().Foreground(cFav)
	sBold = ns().Bold(true)
	sSelected = ns().Background(cSelBg).Foreground(cText).Bold(true)
	sKey = ns().Foreground(cAccent).Bold(true)

	sTab = ns().Padding(0, 1).Foreground(cMuted)
	sTabActive = ns().Padding(0, 1).Bold(true).Foreground(cAccent).Background(cTabActvBg(p)).Underline(true)
	sStatusBar = ns().Background(cBarBg).Foreground(cText)

	sPanel = ns().Border(lipgloss.RoundedBorder()).BorderForeground(cSubtle).Padding(0, 1)
	sCard = ns().Border(lipgloss.RoundedBorder()).Padding(1, 3)
	sModal = ns().Border(lipgloss.DoubleBorder()).BorderForeground(cAccent).Padding(1, 3)

	sToastErr = ns().Foreground(cBad).Bold(true)
	sToastOK = ns().Foreground(cGood)

	sAlert = ns().Bold(true).Foreground(cTabActv).Background(cBad)
	sCaution = ns().Bold(true).Foreground(cTabActv).Background(cWarn)
	sBrand = ns().Bold(true).Foreground(cTabActv).Background(cAccent).Padding(0, 1)
	sButton = ns().Padding(0, 3).Bold(true).Foreground(cTabActv)
	if p.mono {
		sSelected = sSelected.Reverse(true)
		sAlert = sAlert.Reverse(true)
		sCaution = sCaution.Reverse(true)
		sBrand = sBrand.Reverse(true)
		sButton = sButton.Reverse(true)
	}
}

// cTabActvBg is the active tab's background: the terminal's own background
// for the 16-color and mono themes, a near-white/near-black otherwise.
func cTabActvBg(p palette) lipgloss.TerminalColor {
	if _, ok := p.onAccent.(lipgloss.AdaptiveColor); ok {
		return p.onAccent
	}
	return lipgloss.NoColor{}
}

// button renders a solid button in color (ignored in the mono theme).
func button(color lipgloss.TerminalColor, label string) string {
	if monoMode {
		return sButton.Render(label)
	}
	return sButton.Background(color).Render(label)
}

// emboldenAll turns on bold for every character of a rendered frame,
// including text after an embedded style reset.
func emboldenAll(s string) string {
	s = strings.ReplaceAll(s, "\x1b[0m", "\x1b[0;1m")
	s = strings.ReplaceAll(s, "\x1b[m", "\x1b[0;1m")
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = "\x1b[1m" + l + "\x1b[0m"
	}
	return strings.Join(lines, "\n")
}

// swatch shows a color sample next to its value.
func swatch(c lipgloss.TerminalColor, label string) string {
	if _, none := c.(lipgloss.NoColor); none || monoMode {
		return label
	}
	return lipgloss.NewStyle().Foreground(c).Render("███") + " " + label
}

func onOff(on bool) string {
	if on {
		return sGood.Render("● on")
	}
	return sMuted.Render("○ off")
}

func keyHint(k, desc string) string { return sKey.Render(k) + " " + sMuted.Render(desc) }
