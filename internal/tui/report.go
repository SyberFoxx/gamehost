package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
)

// report shows the rows an action produced, such as the mods found in a folder.
// It is read only: esc returns to the screen that opened it.
type reportScreen struct {
	title  string
	rows   [][2]string
	notes  []string
	footer string
}

// newReport returns a screen with the given rows.
func newReport(title string, rows [][2]string, notes []string, footer string) *reportScreen {
	return &reportScreen{title: title, rows: rows, notes: notes, footer: footer}
}

// Init has nothing to load: the rows are already in hand.
func (r *reportScreen) Init() tea.Cmd { return nil }

// Update only handles leaving.
func (r *reportScreen) Update(msg tea.Msg) (screen, tea.Cmd) {
	if key, ok := msg.(tea.KeyPressMsg); ok {
		switch key.String() {
		case "esc", "q", "backspace":
			return r, pop()
		}
	}
	return r, nil
}

// View draws the rows aligned, like the instance details.
func (r *reportScreen) View(width, _ int) string {
	labelWidth := 0
	for _, row := range r.rows {
		labelWidth = max(labelWidth, textWidth(row[0]))
	}

	lines := make([]string, 0, len(r.rows))
	for _, row := range r.rows {
		lines = append(lines, dimStyle.Render(padRight(row[0], labelWidth))+"  "+row[1])
	}

	body := titleStyle.Render(r.title)
	if len(lines) > 0 {
		body += "\n\n" + strings.Join(lines, "\n")
	}
	if len(r.notes) > 0 {
		body += "\n\n" + strings.Join(r.notes, "\n")
	}
	if r.footer != "" {
		body += "\n\n" + dimStyle.Render(r.footer)
	}
	body += "\n\n" + dimStyle.Render("esc back")
	return clipBlock(body, width)
}

// Keys describes the report shortcuts for the help overlay.
func (r *reportScreen) Keys() []KeyHelp {
	return []KeyHelp{{"esc", "back", ""}}
}
