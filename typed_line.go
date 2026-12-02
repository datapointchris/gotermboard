package gotermboard

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/datapointchris/gotermboard/terminalcontrol"
)

// typedLine is one line being typed and edited from its end: a question's answer, the filter,
// the reader's search. What enter and esc then do is each caller's own. A key or a paste loses
// its terminal controls as it enters, so the line, and every footer that draws what it holds,
// carries none. A paste copied from a document can hold them.
type typedLine struct{ runes []rune }

// lineEnd is how a key left a typed line.
type lineEnd int

const (
	lineOpen lineEnd = iota
	lineEntered
	lineCanceled
)

// press edits the line with key, or ends it: enter enters it, and esc or ctrl+c cancels it.
func (l *typedLine) press(key tea.KeyPressMsg) lineEnd {
	switch key.String() {
	case "enter":
		return lineEntered
	case "esc", "ctrl+c":
		return lineCanceled
	case "backspace":
		if n := len(l.runes); n > 0 {
			l.runes = l.runes[:n-1]
		}
	case "ctrl+u":
		l.runes = nil
	default:
		if key.Mod&^tea.ModShift == 0 {
			l.runes = append(l.runes, []rune(terminalcontrol.Strip(key.Text))...)
		}
	}
	return lineOpen
}

// paste adds a paste as one line, so a newline in it enters nothing.
func (l *typedLine) paste(content string) {
	l.runes = append(l.runes, []rune(terminalcontrol.Strip(strings.Join(strings.Fields(content), " ")))...)
}

// pasteLines adds text with its newlines kept, as a box takes a paste, and each line's terminal
// controls out.
func (l *typedLine) pasteLines(text string) {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	for i, line := range lines {
		lines[i] = terminalcontrol.Strip(line)
	}
	l.runes = append(l.runes, []rune(strings.Join(lines, "\n"))...)
}

// boxed is the text with the cursor at its end, each line wrapped at its spaces to width, as
// height lines. Past height it shows the last ones, so the end being typed stays on the screen,
// and short of it the rest are blank.
func (l *typedLine) boxed(width, height int) []string {
	var lines []string
	for _, line := range strings.Split(l.String()+"█", "\n") {
		lines = append(lines, strings.Split(ansi.Wrap(line, width, ""), "\n")...)
	}
	if len(lines) > height {
		lines = lines[len(lines)-height:]
	}
	for len(lines) < height {
		lines = append(lines, "")
	}
	return lines
}

func (l *typedLine) set(text string) { l.runes = []rune(text) }

func (l *typedLine) String() string { return string(l.runes) }

// draw is the line after prefix with the cursor at its end, in width cells. It is cut from the
// left, so the end being typed stays on the screen.
func (l *typedLine) draw(prefix string, width int) string {
	text := l.String() + "█"
	if over := ansi.StringWidth(prefix+text) - width; over > 0 {
		text = ansi.TruncateLeft(text, over+1, "…")
	}
	return prefix + text
}

// wrapped is the line after prefix with the cursor at its end, wrapped at its spaces to width,
// each further line indented under the first one's text. Past most lines it shows the last most,
// so the end being typed stays on the screen, and the first of them opens on … in the indent.
func (l *typedLine) wrapped(prefix string, width, most int) []string {
	indent := strings.Repeat(" ", ansi.StringWidth(prefix))
	lines := strings.Split(ansi.Wrap(l.String()+"█", max(width-len(indent), 1), ""), "\n")
	most = max(most, 1)
	cut := len(lines) > most
	if cut {
		lines = lines[len(lines)-most:]
	}
	for i, line := range lines {
		lead := indent
		switch {
		case i == 0 && cut && indent != "":
			lead = "…" + indent[1:]
		case i == 0:
			lead = prefix
		}
		lines[i] = lead + line
	}
	return lines
}
