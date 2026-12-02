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
	var answer []string
	switch {
	case m.asking.boxed():
		answer = m.answerBox(max(1, min(m.asking.Box, (room-2)/2)))
	case m.asking.typed():
		answer = m.answer.wrapped("› ", m.width, room/typedAnswerShare)
	}
	below := len(m.asking.Choices) + min(len(m.asking.Listing), 1) + len(answer)
	for _, line := range m.wrapped(m.asking.Text, max(room-below, footerTextLines), "") {
		lines = append(lines, m.painter.bold(line))
	}
	esc := "esc cancels"
	if m.asking.Kept != nil {
		esc = "esc keeps it for later"
	}
	keys = "enter confirms  esc cancels"
	switch {
	case len(m.asking.Choices) > 0:
		picks := make([]string, len(m.asking.Choices))
		for i, choice := range m.asking.Choices {
			lines = append(lines, ansi.Truncate("  "+m.painter.bold(choice.Key)+"  "+terminalcontrol.Strip(choice.Label), m.width, "…"))
			picks[i] = choice.Key
		}
		keys = strings.Join(picks, " ") + " chooses  esc cancels"
	case m.asking.boxed():
		lines = append(lines, answer...)
		keys = "enter answers  alt+enter new line  " + esc + "  ctrl+u clears"
	case m.asking.typed():
		lines = append(lines, answer...)
		keys = "enter answers  " + esc + "  ctrl+u clears"
	}
	return append(m.listingLines(room-len(lines)), lines...), keys
}

// answerBox is the answer typed so far in a box with height lines inside its border, which
// draws in the rules' gray.
func (m *Model) answerBox(height int) []string {
	inner := max(1, m.width-4)
	rule := strings.Repeat("─", max(0, m.width-2))
	side := m.painter.cell(C("│", RuleCode))
	box := []string{m.painter.cell(C("╭"+rule+"╮", RuleCode))}
	for _, line := range m.answer.boxed(inner, height) {
		box = append(box, side+" "+line+strings.Repeat(" ", max(0, inner-ansi.StringWidth(line)))+" "+side)
	}
	return append(box, m.painter.cell(C("╰"+rule+"╯", RuleCode)))
}

// typedAnswerShare is the part of a question's room that its typed answer may wrap onto, as one
// in this many lines. A long answer then shows its end, so the table stays in view above it.
const typedAnswerShare = 3

// listingLines is the open question's Listing in room lines at most, the last saying how many
// more there were where it held more than that.
func (m *Model) listingLines(room int) []string {
	listing := m.asking.Listing
	room = max(room, 1)
	cut := len(listing) > room
	if cut {
		listing = listing[:room-1]
	}
	lines := make([]string, 0, room)
	for _, line := range listing {
		lines = append(lines, ansi.Truncate(m.painter.line(line), m.width, "…"))
	}
	if cut {
		lines = append(lines, ansi.Truncate(strconv.Itoa(len(m.asking.Listing)-len(listing))+" more", m.width, "…"))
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

// wrapped is text wrapped to the screen in most lines, at least one, the last ending in … and
// then tail where more was left.
func (m *Model) wrapped(text string, most int, tail string) []string {
	lines := wrappedLines(text, m.width)
	most = max(most, 1)
	if len(lines) > most {
		lines = lines[:most]
		tail = "…" + tail
		last := ansi.Truncate(lines[most-1], max(m.width-ansi.StringWidth(tail), 0), "")
		lines[most-1] = ansi.Truncate(last+tail, m.width, "…")
	}
	return lines
}

// saidCut says the footer cuts said short.
func (m *Model) saidCut(said string) bool {
	return len(wrappedLines(said, m.width)) > footerTextLines
}
