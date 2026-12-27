package gotermboard

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/datapointchris/gotermboard/breadcrumb"
)

// headerTint is the role the header's where line sits on, faded as a tint, so it stands apart
// from the cursor's line.
const headerTint = "ui.accent"

// whereGap parts the steps of the where line.
const whereGap = "  ›  "

// goSeparator parts the go line's keys.
const goSeparator = "   "

// header is what a screen opens on inside Tabs, or wherever its frame names a Where: which screen
// this is, what it shows, and where each key that Goes leads. It is breadcrumb navigation, as k9s
// draws over each resource it drills into.
func (m *Model) header() []Line {
	if m.tabName == "" && len(m.frame.Where) == 0 {
		return nil
	}
	var lines []Line
	if !m.frame.HeaderHidden {
		lines = append(lines, m.whereLine())
	}
	if about := m.frame.About; !m.frame.HeaderHidden && (about != "" || m.purpose != "") {
		if about == "" {
			about = m.purpose
		}
		lines = append(lines, Line{{Text: about, Role: "ui.muted"}})
	}
	if goes := m.goLine(); goes != nil {
		lines = append(lines, goes)
	}
	return lines
}

// whereLine is the tab's name, then each step of the frame's Where, bold on a tinted bar the
// screen's width. A path wider than the screen cuts its widest step first, then drops its
// outermost.
func (m *Model) whereLine() Line {
	var steps []string
	if m.tabName != "" {
		steps = append(steps, strings.ToUpper(m.tabName))
	}
	steps = append(steps, m.frame.Where...)
	widths := make([]int, len(steps))
	for i, step := range steps {
		widths[i] = ansi.StringWidth(step)
	}
	dropped, fitted := breadcrumb.Fit(widths, ansi.StringWidth(whereGap), m.width-2)
	line := Line{{Text: " ", Tint: headerTint}}
	if dropped > 0 {
		line = append(line, Cell{Text: "…" + whereGap, Tint: headerTint})
	}
	for i, width := range fitted {
		if i > 0 {
			line = append(line, Cell{Text: whereGap, Tint: headerTint})
		}
		line = append(line, Cell{Text: ansi.Truncate(steps[dropped+i], width, "…"), Code: Bold, Tint: headerTint})
	}
	if pad := m.width - line.width(); pad > 0 {
		line = append(line, Cell{Text: strings.Repeat(" ", pad), Tint: headerTint})
	}
	return line
}

// goLine is each key that Goes and applies now, with where it leads, or nil where none does.
func (m *Model) goLine() Line {
	var line Line
	for _, action := range m.actions() {
		if !action.Goes || action.Footer == "" && action.Toward == nil {
			continue
		}
		words := goWords(m, action)
		if words == "" {
			continue
		}
		if len(line) == 0 {
			line = Line{C("go  ", Bold)}
		} else {
			line = append(line, C(goSeparator, ""))
		}
		key, rest, _ := strings.Cut(words, " ")
		line = append(line, C(key, BoldCyan), C(" "+rest, ""))
	}
	return line
}

// footerActions is what the footer names. With no header it is every action. Under a header it
// is the board's own keys for the row, less each that Goes, because the go line names those.
// Then ? stands for the table's and the tabs' keys, which act the same on every screen.
func (m *Model) footerActions() []Action {
	actions := m.actions()
	if len(m.header()) == 0 {
		return actions
	}
	own := map[string]bool{}
	if keyed, ok := m.board.(Keyed); ok {
		for _, action := range keyed.Actions() {
			own[action.Keys[0]] = true
		}
	}
	kept := slices.DeleteFunc(slices.Clone(actions), func(action Action) bool { return action.Goes || !own[action.Keys[0]] })
	return append(kept, Action{
		Keys: []string{"?"}, Label: "show every key", Footer: "? every key",
		Run: func(m *Model) tea.Cmd {
			m.overlay = true
			return nil
		},
	})
}
