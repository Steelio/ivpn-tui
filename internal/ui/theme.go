package ui

import "github.com/charmbracelet/lipgloss"

// Adaptive palette: first value for light terminals, second for dark.
var (
	cAccent  = lipgloss.AdaptiveColor{Light: "#3B5BDB", Dark: "#7AA2F7"}
	cGood    = lipgloss.AdaptiveColor{Light: "#2B8A3E", Dark: "#9ECE6A"}
	cWarn    = lipgloss.AdaptiveColor{Light: "#C77C02", Dark: "#E0AF68"}
	cBad     = lipgloss.AdaptiveColor{Light: "#C92A2A", Dark: "#F7768E"}
	cMuted   = lipgloss.AdaptiveColor{Light: "#868E96", Dark: "#565F89"}
	cText    = lipgloss.AdaptiveColor{Light: "#212529", Dark: "#C0CAF5"}
	cSubtle  = lipgloss.AdaptiveColor{Light: "#DEE2E6", Dark: "#2F334D"}
	cSelBg   = lipgloss.AdaptiveColor{Light: "#DBE4FF", Dark: "#283457"}
	cFav     = lipgloss.AdaptiveColor{Light: "#E67700", Dark: "#FF9E64"}
	cBarBg   = lipgloss.AdaptiveColor{Light: "#F1F3F5", Dark: "#1F2335"}
	cTabActv = lipgloss.AdaptiveColor{Light: "#FFFFFF", Dark: "#1A1B26"}
)

var (
	sTitle    = lipgloss.NewStyle().Bold(true).Foreground(cAccent)
	sMuted    = lipgloss.NewStyle().Foreground(cMuted)
	sText     = lipgloss.NewStyle().Foreground(cText)
	sGood     = lipgloss.NewStyle().Foreground(cGood)
	sWarn     = lipgloss.NewStyle().Foreground(cWarn)
	sBad      = lipgloss.NewStyle().Foreground(cBad)
	sFav      = lipgloss.NewStyle().Foreground(cFav)
	sBold     = lipgloss.NewStyle().Bold(true)
	sSelected = lipgloss.NewStyle().Background(cSelBg).Foreground(cText).Bold(true)
	sKey      = lipgloss.NewStyle().Foreground(cAccent).Bold(true)

	sTab       = lipgloss.NewStyle().Padding(0, 1).Foreground(cMuted)
	sTabActive = lipgloss.NewStyle().Padding(0, 1).Bold(true).Foreground(cAccent).
			Background(cTabActv).Underline(true)
	sStatusBar = lipgloss.NewStyle().Background(cBarBg).Foreground(cText)

	sPanel = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(cSubtle).Padding(0, 1)
	sCard  = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).Padding(1, 3)
	sModal = lipgloss.NewStyle().Border(lipgloss.DoubleBorder()).BorderForeground(cAccent).Padding(1, 3)

	sToastErr = lipgloss.NewStyle().Foreground(cBad).Bold(true)
	sToastOK  = lipgloss.NewStyle().Foreground(cGood)
)

func onOff(on bool) string {
	if on {
		return sGood.Render("● on")
	}
	return sMuted.Render("○ off")
}

func keyHint(k, desc string) string { return sKey.Render(k) + " " + sMuted.Render(desc) }
