package gotermboard

import (
	"slices"
	"strings"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// PaletteKey opens the palette: every tab, then the showing tab's keys, narrowed by what is typed.
const PaletteKey = "ctrl+p"

// The keys inside the palette that move the highlighted tab one place along the tab line.
const (
	moveTabUpKey   = "shift+up"
	moveTabDownKey = "shift+down"
)

// The palette's tab sections, in the order it draws them.
const (
	sectionOnLine  = "ON THE TAB LINE"
	sectionOffLine = "OFF THE TAB LINE"
)

// palette is the palette open over a tab's table, as Sublime Text's and VS Code's command
// palettes open over an editor: what is typed, and the entry highlighted among those that match
// it. Enter goes to a tab or runs a key, and esc closes it.
type palette struct {
	tabs  *Tabs
	typed typedLine
	// at is the highlighted entry's place among those that match, and top the first of the list's
	// lines on screen.
	at, top int
}

// paletteEntry is one line of the palette: a tab, or a key of the tab showing.
type paletteEntry struct {
	section string
	// tab is the tab's place in Tabs, or -1 for a key.
	tab int
	// name is a tab's name or a key's label, and key the keys bound to it.
	name, key string
	// about is a tab's Purpose.
	about string
	// muted says the lock leaves this tab out of the tab line.
	muted bool
	run   func(*Model) tea.Cmd
}

// paletteActions is PaletteKey, which joins each view's one action table.
func (t *Tabs) paletteActions() []Action {
	return []Action{{
		Keys: []string{PaletteKey}, Label: "open the palette of every tab and key",
		Footer: PaletteKey + " palette",
		Run: func(m *Model) tea.Cmd {
			m.palette = &palette{tabs: t}
			return nil
		},
	}}
}

// entries is every tab, those on the tab line in its order and then those off it, then each key
// usable now on the tab showing. Each section is narrowed to what is typed and ranked by it.
func (p *palette) entries(m *Model) []paletteEntry {
	t := p.tabs
	now := time.Now()
	var tabs []paletteEntry
	add := func(section string, at int) {
		tabs = append(tabs, paletteEntry{
			section: section, tab: at, name: t.names[at], key: t.keysFor(at), about: t.models[at].purpose,
			muted: t.holdsNothingLocked(at, now), run: t.goToTab(at),
		})
	}
	for _, at := range t.line {
		add(sectionOnLine, at)
	}
	for _, at := range t.off {
		add(sectionOffLine, at)
	}
	section := "KEYS ON " + strings.ToUpper(t.names[t.at])
	var keys []paletteEntry
	for _, action := range m.actions() {
		if slices.Contains(action.Keys, PaletteKey) || t.bindsTabKey(action) {
			continue
		}
		if len(action.secondKeys) > 0 {
			for _, second := range applyingTo(m, action.secondKeys) {
				keys = append(keys, paletteEntry{section: section, tab: -1, name: second.Label, key: strings.Join(afterPrefix(action.Keys[0], second.Keys), " "), run: second.Run})
			}
			continue
		}
		if action.Run == nil {
			continue
		}
		keys = append(keys, paletteEntry{section: section, tab: -1, name: action.Label, key: strings.Join(action.Keys, " "), run: action.Run})
	}
	typed := strings.ToLower(strings.TrimSpace(p.typed.String()))
	return slices.Concat(ranked(tabs, typed), ranked(keys, typed))
}

// bindsTabKey says action is one of BindTabKeys's, which the palette shows beside its tab instead.
func (t *Tabs) bindsTabKey(action Action) bool {
	for _, bound := range t.tabKeys {
		if slices.Contains(action.Keys, bound.key) {
			return true
		}
	}
	return false
}

// ranked keeps the entries whose words hold typed, best first: a name that starts with it, then
// a name with a word that starts with it, then a tab's name holding its letters in order, then
// a key's label or a tab's about holding it. A key's label is a sentence, which holds most
// letters in some order, so only a tab's name matches that way. Entries that match equally keep
// their order, and nothing typed keeps every entry.
func ranked(entries []paletteEntry, typed string) []paletteEntry {
	if typed == "" {
		return entries
	}
	type scored struct {
		entry paletteEntry
		score int
	}
	var kept []scored
	for _, entry := range entries {
		if score, ok := matchScore(entry, typed); ok {
			kept = append(kept, scored{entry, score})
		}
	}
	slices.SortStableFunc(kept, func(a, b scored) int { return a.score - b.score })
	out := make([]paletteEntry, 0, len(kept))
	for _, each := range kept {
		out = append(out, each.entry)
	}
	return out
}

func matchScore(entry paletteEntry, typed string) (int, bool) {
	name := strings.ToLower(entry.name)
	switch {
	case strings.HasPrefix(name, typed):
		return 0, true
	case wordStarts(name, typed):
		return 1, true
	case entry.tab >= 0 && lettersInOrder(name, typed):
		return 2, true
	case entry.tab < 0 && strings.Contains(name, typed), strings.Contains(strings.ToLower(entry.about), typed):
		return 3, true
	}
	return 0, false
}

// wordStarts says a word of text, split at anything but a letter or a digit, starts with typed.
func wordStarts(text, typed string) bool {
	words := strings.FieldsFunc(text, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	return slices.ContainsFunc(words, func(word string) bool { return strings.HasPrefix(word, typed) })
}

// lettersInOrder says text holds typed's letters in their order, with anything between them, as
// fzf matches. A space typed matches nothing in particular.
func lettersInOrder(text, typed string) bool {
	rest := []rune(text)
	for _, r := range typed {
		if r == ' ' {
			continue
		}
		at := slices.Index(rest, r)
		if at < 0 {
			return false
		}
		rest = rest[at+1:]
	}
	return true
}

// pressed is a key while the palette is open. The arrows and the page keys move the highlight,
// shift and an arrow move the highlighted tab along the tab line, enter goes and esc closes. Every
// other key edits what is typed, which puts the highlight back on the best match.
func (p *palette) pressed(m *Model, key tea.KeyPressMsg) tea.Cmd {
	m.said = ""
	entries := p.entries(m)
	switch key.String() {
	case "up":
		p.moveHighlight(-1, len(entries))
		return nil
	case "down":
		p.moveHighlight(1, len(entries))
		return nil
	case "pgup":
		p.moveHighlight(-m.HalfScreen(), len(entries))
		return nil
	case "pgdown":
		p.moveHighlight(m.HalfScreen(), len(entries))
		return nil
	case moveTabUpKey:
		m.said = p.moveTab(m, entries, -1)
		return nil
	case moveTabDownKey:
		m.said = p.moveTab(m, entries, 1)
		return nil
	}
	switch p.typed.press(key) {
	case lineEntered:
		m.palette = nil
		if p.at < len(entries) {
			return entries[p.at].run(m)
		}
		return nil
	case lineCanceled:
		m.palette = nil
		return nil
	}
	p.at, p.top = 0, 0
	return nil
}

// pasted adds a paste to what is typed, as one line.
func (p *palette) pasted(content string) {
	p.typed.paste(content)
	p.at, p.top = 0, 0
}

func (p *palette) moveHighlight(by, entries int) {
	if entries == 0 {
		return
	}
	p.at = min(max(p.at+by, 0), entries-1)
}

// moveTab moves the highlighted tab one place along the tab line and keeps the highlight on it.
// It answers what stopped it, or nothing where it moved or stood at an end of the line.
func (p *palette) moveTab(m *Model, entries []paletteEntry, by int) string {
	t := p.tabs
	switch {
	case t.memory == nil:
		return "this program keeps no display file, so the tab line keeps its own order"
	case p.typed.String() != "":
		return "clear what is typed to move a tab along the tab line"
	case p.at >= len(entries) || entries[p.at].tab < 0:
		return "only a tab moves along the tab line"
	}
	at := entries[p.at].tab
	if refused := t.moveAlongLine(at, by); refused != "" {
		return refused
	}
	for i, entry := range p.entries(m) {
		if entry.tab == at {
			p.at = i
		}
	}
	return ""
}

// paletteLines is the palette in the table's place, height lines: each section's title over its
// entries, the highlighted one worn as the table's cursor row is, scrolled to keep it in view.
func (m *Model) paletteLines(height int) []string {
	p := m.palette
	entries := p.entries(m)
	p.at = min(p.at, max(len(entries)-1, 0))
	look := m.painter.cursorLook()
	nameWidth, keyWidth := 0, 0
	for _, entry := range entries {
		if entry.tab >= 0 {
			nameWidth = max(nameWidth, ansi.StringWidth(entry.name))
		}
		keyWidth = max(keyWidth, ansi.StringWidth(entry.key))
	}
	var lines []string
	highlighted, section := 0, ""
	for i, entry := range entries {
		if entry.section != section {
			if section != "" {
				lines = append(lines, "")
			}
			section = entry.section
			lines = append(lines, m.painter.bold(section))
		}
		line := m.paletteEntryLine(entry, nameWidth, keyWidth)
		pointer := " "
		if i == p.at {
			highlighted, pointer = len(lines), look.pointer()
			line = look.wear([]drawn{{text: ansi.Truncate(pointer+line, m.width, "…")}}, m.width)[0].text
		} else {
			line = ansi.Truncate(pointer+line, m.width, "…")
		}
		lines = append(lines, line)
	}
	if len(entries) == 0 {
		lines = append(lines, ansi.Truncate(m.painter.cell(Cell{Text: "nothing matches " + p.typed.String(), Role: "ui.muted"}), m.width, "…"))
	}
	p.top = paletteTop(p.top, highlighted, height, len(lines))
	lines = lines[p.top:min(p.top+height, len(lines))]
	for len(lines) < height {
		lines = append(lines, "")
	}
	return lines
}

// paletteTop is the first line on screen that keeps the highlighted line in view, with its
// section's title above it where the highlight is a section's first entry.
func paletteTop(top, highlighted, height, lines int) int {
	if highlighted-1 < top {
		top = max(highlighted-1, 0)
	}
	if highlighted >= top+height {
		top = highlighted - height + 1
	}
	return max(min(top, lines-height), 0)
}

// paletteEntryLine is one entry as the palette draws it: a tab's name, keys and purpose, or a
// key's keys and label, each in its column.
func (m *Model) paletteEntryLine(entry paletteEntry, nameWidth, keyWidth int) string {
	role := ""
	if entry.muted {
		role = "ui.muted"
	}
	if entry.tab < 0 {
		return m.painter.cell(Cell{Text: fit(entry.key, keyWidth, false), Role: "ui.warning"}) + "  " + m.painter.cell(Cell{Text: entry.name})
	}
	line := m.painter.cell(Cell{Text: fit(entry.name, nameWidth, false), Role: role}) + "  " +
		m.painter.cell(Cell{Text: fit(entry.key, keyWidth, false), Role: "ui.warning"})
	if entry.about != "" {
		line += "  " + m.painter.cell(Cell{Text: strings.Join(strings.Fields(entry.about), " "), Role: "ui.muted"})
	}
	return line
}

// paletteFooter is what is typed, then what the last key in the palette said or else the keys
// that work in it.
func (m *Model) paletteFooter() []string {
	keys := []string{"↑↓ choose", "enter go", "esc close"}
	if m.palette.tabs.memory != nil {
		keys = slices.Insert(keys, 2, "shift+↑↓ move along the tab line")
	}
	hint := strings.Join(keys, hintGap)
	if m.said != "" {
		hint = m.said
	}
	return []string{
		m.palette.typed.draw("go to: ", m.width),
		ansi.Truncate(m.painter.cell(Cell{Text: hint}), m.width, "…"),
	}
}
