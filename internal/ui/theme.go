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
		bad: ad("#C92A2A", "#F7768E"), muted: ad("#868E96", "#6B739C"), text: ad("#212529", "#C0CAF5"),
		subtle: ad("#DEE2E6", "#2F334D"), selBg: ad("#DBE4FF", "#283457"), fav: ad("#D06A00", "#FF9E64"),
		barBg: ad("#F1F3F5", "#1F2335"), onAccent: ad("#FFFFFF", "#1A1B26"),
	}},
	{"high-contrast", "High contrast", "Brighter text and strong colors for easier reading.", palette{
		accent: ad("#0033CC", "#82AAFF"), good: ad("#006400", "#5AF78E"), warn: ad("#8A4B00", "#FFD75F"),
		bad: ad("#B00000", "#FF5F5F"), muted: ad("#3C3C3C", "#D0D0D0"), text: ad("#000000", "#FFFFFF"),
		subtle: ad("#767676", "#6E6E6E"), selBg: ad("#FFE066", "#005FAF"), fav: ad("#A04000", "#FFAF00"),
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
	// Popular color schemes. Like Default, each has a light and a dark
	// variant that follows the terminal's background; a few colors are
	// darkened or lightened from the originals so text stays readable.
	{"nord", "Nord", "Nord's cool arctic blues. Looks best with a Nord terminal background.", palette{
		accent: ad("#4C6A92", "#88C0D0"), good: ad("#4C7A34", "#A3BE8C"), warn: ad("#8F6400", "#EBCB8B"),
		bad: ad("#A8323E", "#BF616A"), muted: ad("#5F6B80", "#8892A6"), text: ad("#2E3440", "#D8DEE9"),
		subtle: ad("#C5CDDB", "#4C566A"), selBg: ad("#D8DEE9", "#434C5E"), fav: ad("#A6501F", "#D08770"),
		barBg: ad("#E5E9F0", "#3B4252"), onAccent: ad("#FFFFFF", "#2E3440"),
	}},
	{"dracula", "Dracula", "Dracula's vivid purple, pink and green. Looks best with a dark Dracula background.", palette{
		accent: ad("#644AC9", "#BD93F9"), good: ad("#14710A", "#50FA7B"), warn: ad("#7A6512", "#F1FA8C"),
		bad: ad("#C02A1F", "#FF5555"), muted: ad("#5F5A8F", "#8890BE"), text: ad("#1F1F1F", "#F8F8F2"),
		subtle: ad("#CFCFDE", "#44475A"), selBg: ad("#DCD8F5", "#44475A"), fav: ad("#A34D14", "#FFB86C"),
		barBg: ad("#EDEDF2", "#21222C"), onAccent: ad("#FFFFFF", "#282A36"),
	}},
	{"gruvbox", "Gruvbox", "Gruvbox's warm retro tones. Looks best with a Gruvbox background.", palette{
		accent: ad("#076678", "#83A598"), good: ad("#5F5C0A", "#B8BB26"), warn: ad("#8F5C0E", "#FABD2F"),
		bad: ad("#9D0006", "#FB4934"), muted: ad("#6E625A", "#A89984"), text: ad("#3C3836", "#EBDBB2"),
		subtle: ad("#D5C4A1", "#665C54"), selBg: ad("#EBDBB2", "#504945"), fav: ad("#AF3A03", "#FE8019"),
		barBg: ad("#F2E5BC", "#32302F"), onAccent: ad("#FBF1C7", "#282828"),
	}},
	{"solarized", "Solarized", "Solarized's calm low-glare colors. Looks best with a Solarized background.", palette{
		accent: ad("#1F6FA8", "#268BD2"), good: ad("#5E6D00", "#859900"), warn: ad("#8A6900", "#B58900"),
		bad: ad("#B52825", "#DC322F"), muted: ad("#5E7178", "#839496"), text: ad("#073642", "#EEE8D5"),
		subtle: ad("#D9D2BE", "#2F525C"), selBg: ad("#EEE8D5", "#0E4552"), fav: ad("#A83C12", "#CB4B16"),
		barBg: ad("#EEE8D5", "#073642"), onAccent: ad("#FDF6E3", "#002B36"),
	}},
	{"catppuccin", "Catppuccin", "Catppuccin's soft pastels (Latte on light, Mocha on dark).", palette{
		accent: ad("#1E56D6", "#89B4FA"), good: ad("#2E7A1F", "#A6E3A1"), warn: ad("#9A5B05", "#F9E2AF"),
		bad: ad("#C20E35", "#F38BA8"), muted: ad("#5C5F77", "#9399B2"), text: ad("#4C4F69", "#CDD6F4"),
		subtle: ad("#BCC0CC", "#585B70"), selBg: ad("#CCD0DA", "#45475A"), fav: ad("#B84A08", "#FAB387"),
		barBg: ad("#E6E9EF", "#181825"), onAccent: ad("#EFF1F5", "#1E1E2E"),
	}},
	{"rose-pine", "Rosé Pine", "Rosé Pine's muted rose and pine (Dawn on light, Main on dark).", palette{
		accent: ad("#6E5A8A", "#C4A7E7"), good: ad("#286983", "#9CCFD8"), warn: ad("#8F5A10", "#F6C177"),
		bad: ad("#A33E5C", "#EB6F92"), muted: ad("#6E6A86", "#908CAA"), text: ad("#575279", "#E0DEF4"),
		subtle: ad("#DFDAD9", "#403D52"), selBg: ad("#EFE5DC", "#403D52"), fav: ad("#B4554F", "#EBBCBA"),
		barBg: ad("#F2E9E1", "#1F1D2E"), onAccent: ad("#FAF4ED", "#191724"),
	}},
	{"ocean", "Ocean", "Deep blues and sea greens.", palette{
		accent: ad("#0B6FA4", "#4FC3F7"), good: ad("#0D7366", "#4DD0B8"), warn: ad("#8A5800", "#FFCA6B"),
		bad: ad("#B82E45", "#FF7A85"), muted: ad("#557086", "#7896AE"), text: ad("#13293D", "#D6E6F2"),
		subtle: ad("#C9DCEA", "#2A4459"), selBg: ad("#D4E8F7", "#1E3A52"), fav: ad("#A8481A", "#FFA36B"),
		barBg: ad("#E6F0F7", "#12273A"), onAccent: ad("#FFFFFF", "#0B1A26"),
	}},
	{"amber", "Amber", "Retro amber terminal. Status still uses distinct shapes (● ○ ❚❚) and a red-orange for problems.", palette{
		accent: ad("#7A4A00", "#FFC940"), good: ad("#5E4A00", "#FFD580"), warn: ad("#8F4600", "#FF9A1F"),
		bad: ad("#A82800", "#FF6A33"), muted: ad("#7F6038", "#B88A3A"), text: ad("#4A2F00", "#FFB000"),
		subtle: ad("#E0C9A0", "#5C3D00"), selBg: ad("#F5E3C0", "#3D2900"), fav: ad("#8F5800", "#FFE0A0"),
		barBg: ad("#F7EBD3", "#2A1C00"), onAccent: ad("#FFF8EC", "#1A1100"),
	}},
	{"phosphor", "Green phosphor", "Retro green terminal. Status still uses distinct shapes (● ○ ❚❚) and red-orange for problems.", palette{
		accent: ad("#0B6B2A", "#66FF99"), good: ad("#1A5E29", "#A6FFC0"), warn: ad("#5E5E00", "#D4FF4D"),
		bad: ad("#A8231C", "#FF6B4D"), muted: ad("#4A7056", "#2EB85A"), text: ad("#0B4D1E", "#33FF66"),
		subtle: ad("#C2E0CB", "#145C2A"), selBg: ad("#D6F0DC", "#0D3319"), fav: ad("#4F6B00", "#C4FF66"),
		barBg: ad("#E8F5EB", "#08220F"), onAccent: ad("#F5FFF7", "#001A08"),
	}},
	{"low-light", "Low light", "Dim, low-saturation colors for working at night.", palette{
		accent: ad("#4A6582", "#7F9AB8"), good: ad("#45704A", "#7FA37F"), warn: ad("#7A6330", "#B8A06B"),
		bad: ad("#8A4545", "#B87878"), muted: ad("#6E6E6E", "#6E6E6E"), text: ad("#3F3F3F", "#9A9A9A"),
		subtle: ad("#D5D5D5", "#383838"), selBg: ad("#E3E3E3", "#2C2C2C"), fav: ad("#7E5A33", "#B8916B"),
		barBg: ad("#EDEDED", "#1C1C1C"), onAccent: ad("#F7F7F7", "#141414"),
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
