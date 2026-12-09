package gotermboard

import (
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/datapointchris/gotermboard/terminalcontrol"
)

// Question is what a key asks on the footer's lines, until enter or a choice's key answers it or
// esc takes it away.
type Question struct {
	// Listing draws above Text, a line each, for a question about several things that names
	// each one. Each line is cut at the screen's edge. While the question is open the table
	// keeps one line, and a listing longer than the rest of the screen ends on how many more
	// it held.
	Listing []Line
	// Text draws in bold as written, so its own punctuation ends it.
	Text string
	// Typed takes a line typed under the question as the answer. The line wraps onto further
	// lines as it grows, up to a third of the question's room, then shows its end. Without
	// it enter alone answers, for an act that takes no text, and Answer is handed an empty string.
	Typed bool
	// Box, where above 1, takes the answer in a bordered box that many lines tall under Text,
	// so what the screen shows above stays in view while an answer of several lines is written.
	// alt+enter or shift+enter starts a new line, and a paste keeps its newlines. A box is
	// typed whether or not Typed is set.
	Box int
	// Draft starts the answer with text, such as an answer Kept from an earlier esc.
	Draft string
	// Choices are the answers a single key picks, drawn under Text a line each, as a menu. A key
	// naming one closes the question and hands Answer that Key, and every other key but esc and
	// ctrl+c does nothing, enter included. Typed is ignored where Choices are set.
	Choices []Choice
	// Answer runs on enter with what was typed, trimmed, or on a choice's key with that key. The
	// question has closed by then, so it can Say what it did, ask another question, or return a
	// command such as an editor.
	Answer func(typed string) tea.Cmd
	// Cancel, where set, runs on esc or ctrl+c, so a board can say that nothing was done.
	Cancel func() tea.Cmd
	// Kept, where set, takes what was typed, trimmed, when esc or ctrl+c closes the question.
	// It runs before Cancel, so a board can offer the text as the next Draft.
	Kept func(typed string)
}

// Choice is one answer of a Question's menu.
type Choice struct {
	// Key is the key that picks it, as Bubble Tea names a press, such as "n" or "N".
	Key string
	// Label says what picking it does, drawn after the key and cut at the screen's edge.
	Label string
}

// Ask puts q on the footer's lines. Until enter or esc every key and paste goes to it, so q
// and ? type themselves and tab changes no tab.
func (m *Model) Ask(q Question) {
	m.asking, m.answer = &q, typedLine{}
	m.answer.pasteLines(q.Draft)
}

// typed says the question takes text typed under it.
func (q *Question) typed() bool { return (q.Typed || q.boxed()) && len(q.Choices) == 0 }

// boxed says the question takes its answer in a box of several lines.
func (q *Question) boxed() bool { return q.Box > 1 && len(q.Choices) == 0 }

// answering is a key while a question is open.
func (m *Model) answering(key tea.KeyPressMsg) tea.Cmd {
	q := m.asking
	if len(q.Choices) > 0 {
		return m.choosing(key)
	}
	if pressed := key.String(); q.boxed() && (pressed == "alt+enter" || pressed == "shift+enter") {
		m.answer.runes = append(m.answer.runes, '\n')
		return nil
	}
	switch m.answer.press(key) {
	case lineEntered:
		m.asking = nil
		typed := ""
		if q.typed() {
			typed = strings.TrimSpace(m.answer.String())
		}
		if q.Answer != nil {
			return q.Answer(typed)
		}
	case lineCanceled:
		m.asking = nil
		if q.Kept != nil {
			q.Kept(strings.TrimSpace(m.answer.String()))
		}
		if q.Cancel != nil {
			return q.Cancel()
		}
	}
	return nil
}

// pasted adds a paste to the open question's answer: with its lines in a box, as one line
// otherwise.
func (m *Model) pasted(content string) {
	switch {
	case m.asking.boxed():
		m.answer.pasteLines(content)
	case m.asking.typed():
		m.answer.paste(content)
	}
}

// choosing is a key while a question with Choices is open: the key naming a choice answers, esc
// and ctrl+c cancel, and every other key does nothing, so a reflex enter picks nothing.
func (m *Model) choosing(key tea.KeyPressMsg) tea.Cmd {
	q := m.asking
	pressed := key.String()
	if pressed == "esc" || pressed == "ctrl+c" {
		m.asking = nil
		if q.Cancel != nil {
			return q.Cancel()
		}
		return nil
	}
	for _, choice := range q.Choices {
		if choice.Key != pressed {
			continue
		}
		m.asking = nil
		if q.Answer != nil {
			return q.Answer(choice.Key)
		}
		return nil
	}
	return nil
}

// questionLines is the open question in bold, then its choices or the line being typed, and the
// keys that answer. The question's text takes the room its choices and a line of the listing
// leave, so the whole of what is confirmed shows, and the listing gives way to both.
func (m *Model) questionLines(room int) (lines []string, keys string) {
	if m.look().FooterPanel {
		return m.questionPanel(room), m.questionKeys()
	}
	var answer []string
	switch {
	case m.asking.boxed():
		answer = m.answerBox(max(1, min(m.asking.Box, (room-2)/2)))
	case m.asking.typed():
		answer = m.answer.wrapped("› ", m.width, room/typedAnswerShare)
	default:
		answer = m.choiceLines(m.width)
	}
	return append(m.questionAsks(room, m.width, len(answer)), answer...), m.questionKeys()
}

// questionPanel is the open question in a bordered panel: its listing and text, then how it is
// answered under a rule. The border takes two of room's lines and the rule one, and the box's
// lines draw with no border of their own.
func (m *Model) questionPanel(room int) []string {
	inner, room := panelInner(m.width), room-2
	var answer []string
	switch {
	case m.asking.boxed():
		answer = m.answer.boxed(inner, max(1, min(m.asking.Box, (room-1)/2)))
	case m.asking.typed():
		answer = m.answer.wrapped("› ", inner, room/typedAnswerShare)
	default:
		answer = m.choiceLines(inner)
	}
	if len(answer) > 0 {
		room--
	}
	return m.panel(m.questionAsks(room, inner, len(answer)), answer)
}

// questionAsks is the open question's listing, then its text in bold, width cells wide. The text
// takes the room that below lines of answer and a line of the listing leave, so the whole of
// what is confirmed shows, and the listing gives way to both.
func (m *Model) questionAsks(room, width, below int) []string {
	var text []string
	for _, line := range m.wrappedAt(m.asking.Text, width, max(room-below-min(len(m.asking.Listing), 1), footerTextLines), "") {
		text = append(text, m.painter.bold(line))
	}
	return append(m.listingLines(room-below-len(text), width), text...)
}

// choiceLines is the open question's choices, a line each width cells wide.
func (m *Model) choiceLines(width int) []string {
	var lines []string
	for _, choice := range m.asking.Choices {
		lines = append(lines, ansi.Truncate("  "+m.painter.bold(choice.Key)+"  "+terminalcontrol.Strip(choice.Label), width, "…"))
	}
	return lines
}

// questionKeys is the keys that answer the open question.
func (m *Model) questionKeys() string {
	esc := "esc cancels"
	if m.asking.Kept != nil {
		esc = "esc keeps it for later"
	}
	switch {
	case len(m.asking.Choices) > 0:
		picks := make([]string, len(m.asking.Choices))
		for i, choice := range m.asking.Choices {
			picks[i] = choice.Key
		}
		return strings.Join(picks, " ") + " chooses  esc cancels"
	case m.asking.boxed():
		return "enter answers  shift+enter new line  " + esc + "  ctrl+u clears"
	case m.asking.typed():
		return "enter answers  " + esc + "  ctrl+u clears"
	}
	return "enter confirms  esc cancels"
}

// answerBox is the answer typed so far in a box with height lines inside its border.
func (m *Model) answerBox(height int) []string {
	return m.panel(m.answer.boxed(panelInner(m.width), height))
}

// panel draws each section's lines inside one border across the screen, in the rules' gray, with
// a rule between two sections. An empty section draws nothing. Each line is already cut to
// panelInner's width.
func (m *Model) panel(sections ...[]string) []string {
	inner := panelInner(m.width)
	across := strings.Repeat("─", max(0, m.width-2))
	gray := func(s string) string { return m.painter.cell(C(s, RuleCode)) }
	side := gray("│")
	lines := []string{gray("╭" + across + "╮")}
	drawn := false
	for _, section := range sections {
		if len(section) == 0 {
			continue
		}
		if drawn {
			lines = append(lines, gray("├"+across+"┤"))
		}
		drawn = true
		for _, line := range section {
			lines = append(lines, side+" "+line+strings.Repeat(" ", max(0, inner-ansi.StringWidth(line)))+" "+side)
		}
	}
	return append(lines, gray("╰"+across+"╯"))
}

// panelInner is the width inside a panel across width cells: its two sides and a space by each.
func panelInner(width int) int { return max(1, width-4) }

// footerPanelShows says the footer draws a panel this frame: the board's look asks for one, and
// a question is open or a key said something.
func (m *Model) footerPanelShows() bool {
	mode := m.mode()
	return m.look().FooterPanel && (mode == askingMode || mode != filteringMode && m.said != "")
}

// saidWidth is the width what a key said wraps at in the footer: inside the panel where the
// board's look draws one.
func (m *Model) saidWidth() int {
	if m.look().FooterPanel {
		return panelInner(m.width)
	}
	return m.width
}

// typedAnswerShare is the part of a question's room that its typed answer may wrap onto, as one
// in this many lines. A long answer then shows its end, so the table stays in view above it.
const typedAnswerShare = 3

// listingLines is the open question's Listing in room lines at most, each cut at width, the last
// saying how many more there were where it held more than that.
func (m *Model) listingLines(room, width int) []string {
	listing := m.asking.Listing
	room = max(room, 1)
	cut := len(listing) > room
	if cut {
		listing = listing[:room-1]
	}
	lines := make([]string, 0, room)
	for _, line := range listing {
		lines = append(lines, ansi.Truncate(m.painter.line(line), width, "…"))
	}
	if cut {
		lines = append(lines, ansi.Truncate(strconv.Itoa(len(m.asking.Listing)-len(listing))+" more", width, "…"))
	}
	return lines
}

// footerTextLines bounds the lines what a key did may take, so a long one never pushes every row
// off the screen, and the least a question's own text gets. The whole of what a key did opens on
// a Reader with saidReadKey, which the cut line names.
const footerTextLines = 4

// saidReadKey opens the whole of what the last key said on a Reader, while the footer cuts it.
const saidReadKey = "ctrl+o"

// wrappedLines is text wrapped to width, its terminal controls out first, because the wrap keeps
// every escape sequence it meets.
func wrappedLines(text string, width int) []string {
	return strings.Split(ansi.Wrap(terminalcontrol.Strip(text), width, "/"), "\n")
}

// wrappedAt is text wrapped to width in most lines, at least one, the last ending in … and then
// tail where more was left.
func (m *Model) wrappedAt(text string, width, most int, tail string) []string {
	lines := wrappedLines(text, width)
	most = max(most, 1)
	if len(lines) > most {
		lines = lines[:most]
		tail = "…" + tail
		last := ansi.Truncate(lines[most-1], max(width-ansi.StringWidth(tail), 0), "")
		lines[most-1] = ansi.Truncate(last+tail, width, "…")
	}
	return lines
}

// saidCut says the footer cuts said short.
func (m *Model) saidCut(said string) bool {
	return len(wrappedLines(said, m.saidWidth())) > footerTextLines
}
