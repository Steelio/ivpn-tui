package ui

import (
	"strings"

	"github.com/charmbracelet/bubbles/cursor"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// row is one line of a settings form. Rows are rebuilt from live state on
// every render, so values are never stale.
type row struct {
	header   string // non-empty: section header, not selectable
	label    string
	value    string // already styled
	help     string // shown under the form when selected
	disabled string // reason the row cannot be changed

	activate func() tea.Cmd // enter / space
	left     func() tea.Cmd // ← (defaults to activate)
	right    func() tea.Cmd // → (defaults to activate)
	edit     *editSpec      // enter opens a text input
}

type editSpec struct {
	prompt      string
	initial     string
	placeholder string
	secret      bool
	submit      func(v string) tea.Cmd
}

func section(title string) row { return row{header: title} }

// form is the reusable settings screen.
type form struct {
	name    string
	rows    func(m *Model) []row
	extra   func(m *Model, w int) string // optional block above the rows
	cursor  int
	input   textinput.Model
	editing *editSpec
}

func newForm(name string, rows func(m *Model) []row) *form {
	ti := textinput.New()
	ti.Cursor.SetMode(cursor.CursorStatic)
	ti.Prompt = "› "
	return &form{name: name, rows: rows, input: ti}
}

func (f *form) title() string   { return f.name }
func (f *form) capturing() bool { return f.editing != nil }

func (f *form) hints(m *Model) []string {
	if f.editing != nil {
		return []string{keyHint("enter", "save"), keyHint("esc", "cancel")}
	}
	return []string{keyHint("↑↓", "move"), keyHint("enter", "toggle/edit"), keyHint("←→", "cycle")}
}

func selectable(r row) bool { return r.header == "" }

func (f *form) clamp(rows []row) {
	if len(rows) == 0 {
		f.cursor = 0
		return
	}
	if f.cursor >= len(rows) {
		f.cursor = len(rows) - 1
	}
	if f.cursor < 0 {
		f.cursor = 0
	}
	// land on a selectable row, searching down then up
	for i := f.cursor; i < len(rows); i++ {
		if selectable(rows[i]) {
			f.cursor = i
			return
		}
	}
	for i := f.cursor; i >= 0; i-- {
		if selectable(rows[i]) {
			f.cursor = i
			return
		}
	}
}

func (f *form) move(rows []row, d int) {
	for i := f.cursor + d; i >= 0 && i < len(rows); i += d {
		if selectable(rows[i]) {
			f.cursor = i
			return
		}
	}
}

func (f *form) update(m *Model, k tea.KeyMsg) tea.Cmd {
	if f.editing != nil {
		switch k.String() {
		case "esc":
			f.editing = nil
			f.input.Blur()
			f.input.Reset() // don't keep typed secrets around
			return nil
		case "enter":
			spec := f.editing
			v := strings.TrimSpace(f.input.Value())
			f.editing = nil
			f.input.Blur()
			f.input.Reset()
			return spec.submit(v)
		}
		var cmd tea.Cmd
		f.input, cmd = f.input.Update(k)
		return cmd
	}

	rows := f.rows(m)
	f.clamp(rows)
	if len(rows) == 0 {
		return nil
	}
	switch k.String() {
	case "up", "k":
		f.move(rows, -1)
		return nil
	case "down", "j":
		f.move(rows, 1)
		return nil
	case "home", "g":
		f.cursor = 0
		f.clamp(rows)
		return nil
	case "end", "G":
		f.cursor = len(rows) - 1
		f.clamp(rows)
		return nil
	}

	r := rows[f.cursor]
	if r.disabled != "" {
		if k.String() == "enter" || k.String() == " " || k.String() == "left" || k.String() == "right" {
			return m.flash(r.disabled, true)
		}
		return nil
	}
	switch k.String() {
	case "enter", " ":
		if r.edit != nil {
			f.startEdit(r.edit)
			return nil
		}
		if r.activate != nil {
			return r.activate()
		}
	case "left", "h":
		if r.left != nil {
			return r.left()
		}
		if r.activate != nil && r.edit == nil {
			return r.activate()
		}
	case "right", "l":
		if r.right != nil {
			return r.right()
		}
		if r.activate != nil && r.edit == nil {
			return r.activate()
		}
	}
	return nil
}

func (f *form) startEdit(spec *editSpec) {
	f.editing = spec
	f.input.SetValue(spec.initial)
	f.input.Placeholder = spec.placeholder
	f.input.CursorEnd()
	if spec.secret {
		f.input.EchoMode = textinput.EchoPassword
	} else {
		f.input.EchoMode = textinput.EchoNormal
	}
	f.input.Focus()
}

func (f *form) view(m *Model, w, h int) string {
	rows := f.rows(m)
	f.clamp(rows)

	labelW := 0
	for _, r := range rows {
		if lw := lipgloss.Width(r.label); lw > labelW {
			labelW = lw
		}
	}
	if labelW > 34 {
		labelW = 34
	}
	contentW := w - 4
	if contentW > 100 {
		contentW = 100
	}

	var lines []string
	cursorLine := 0
	for i, r := range rows {
		if r.header != "" {
			if len(lines) > 0 {
				lines = append(lines, "")
			}
			lines = append(lines, sTitle.Render(r.header))
			continue
		}
		label := lipgloss.NewStyle().Width(labelW).MaxWidth(labelW).Render(r.label)
		val := r.value
		if r.disabled != "" {
			label = sMuted.Render(label)
			if val == "" {
				val = sMuted.Render("unavailable")
			}
		}
		line := "  " + label + "   " + val
		if i == f.cursor {
			cursorLine = len(lines)
			if f.editing != nil {
				f.input.Width = contentW - labelW - 10
				line = "  " + label + "   " + f.input.View()
			}
			line = sSelected.Width(contentW).MaxWidth(contentW).Render("▸" + line[1:])
		} else {
			line = lipgloss.NewStyle().MaxWidth(contentW).Render(line)
		}
		lines = append(lines, line)
	}

	var top string
	if f.extra != nil {
		top = f.extra(m, contentW)
	}

	// help for the selected row
	help := ""
	if f.cursor < len(rows) {
		r := rows[f.cursor]
		txt := r.help
		if r.disabled != "" {
			txt = r.disabled
		}
		if f.editing != nil && f.editing.prompt != "" {
			txt = f.editing.prompt
		}
		if txt != "" {
			help = sMuted.Width(contentW).Render(txt)
		}
	}

	avail := h - lipgloss.Height(help) - 2
	if top != "" {
		avail -= lipgloss.Height(top) + 1
	}
	if avail < 3 {
		avail = 3
	}
	// scroll so the cursor stays visible
	start := 0
	if len(lines) > avail {
		start = cursorLine - avail/2
		if start < 0 {
			start = 0
		}
		if start > len(lines)-avail {
			start = len(lines) - avail
		}
		lines = lines[start : start+avail]
	}

	parts := []string{}
	if top != "" {
		parts = append(parts, top, "")
	}
	parts = append(parts, strings.Join(lines, "\n"))
	if help != "" {
		parts = append(parts, "", help)
	}
	return lipgloss.NewStyle().Padding(1, 2).Render(strings.Join(parts, "\n"))
}

// cycle returns the next/prev element of opts relative to cur.
func cycle[T comparable](opts []T, cur T, d int) T {
	if len(opts) == 0 {
		return cur
	}
	for i, o := range opts {
		if o == cur {
			return opts[(i+d+len(opts))%len(opts)]
		}
	}
	return opts[0]
}
