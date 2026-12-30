package gotermboard

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/datapointchris/gotermstyle"
)

var (
	paletteKeyPress = tea.KeyPressMsg{Code: 'p', Mod: tea.ModCtrl}
	shiftDownKey    = tea.KeyPressMsg{Code: tea.KeyDown, Mod: tea.ModShift}
)

func namedTabs(t *testing.T, width int, names ...string) *Tabs {
	t.Helper()
	tabs := make([]Tab, 0, len(names))
	for _, name := range names {
		frame := Frame{Columns: []Column{{Title: "ROW"}}, Groups: []Group{{Rows: []Row{{Key: name, Cells: []Cell{C(name+" row", "")}}}}}}
		tabs = append(tabs, Tab{Name: name, Board: fixedBoard{frame}, Purpose: "the " + name + " view"})
	}
	board, err := NewTabs(tabs, gotermstyle.NewPalette(false), "")
	if err != nil {
		t.Fatal(err)
	}
	board.Update(tea.WindowSizeMsg{Width: width, Height: 20})
	return board
}

func typeText(tabs *Tabs, text string) {
	for _, r := range text {
		press(tabs, tea.KeyPressMsg{Code: r, Text: string(r)})
	}
}

func TestThePaletteGoesToATypedTabAndMovesTabsAlongALineTheNextRunKeeps(t *testing.T) {
	path := filepath.Join(t.TempDir(), "display.json")
	tabs := namedTabs(t, 80, "one", "two", "three")
	tabs.RemembersDisplayIn(path)

	press(tabs, paletteKeyPress)
	typeText(tabs, "thr")
	if screen := tabs.View().Content; !strings.Contains(screen, "the three view") || strings.Contains(screen, "the two view") {
		t.Errorf("typing thr should narrow the palette to three:\n%s", screen)
	}
	press(tabs, enterKey)
	if got := tabs.names[tabs.at]; got != "three" {
		t.Fatalf("enter on the palette's first match should show three, showed %s", got)
	}

	press(tabs, paletteKeyPress)
	for range 3 {
		runReads(press(tabs, shiftDownKey))
	}
	press(tabs, tea.KeyPressMsg{Code: tea.KeyEscape})
	if got := strings.Fields(tabs.tabLine()); !slices.Equal(got, []string{"two", "[three]"}) {
		t.Errorf("moving one down the line and off it should leave two and three on the line, got %q", got)
	}

	again := namedTabs(t, 80, "one", "two", "three", "four")
	again.RemembersDisplayIn(path)
	if line, off := again.namesOf(again.line), again.namesOf(again.off); !slices.Equal(line, []string{"two", "three", "four"}) || !slices.Equal(off, []string{"one"}) {
		t.Errorf("the next run should keep the order and join a new tab at the line's end, got line %v and off %v", line, off)
	}
}

func TestTheTabLineKeepsTheShowingTabOnAScreenTooNarrowForEveryTab(t *testing.T) {
	names := []string{"in-flight", "machinery", "queues", "capacity", "fixer", "journey", "conversation", "narrations"}
	tabs := namedTabs(t, 40, names...)
	press(tabs, tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})
	line := ansi.Strip(tabs.tabLine())
	if !strings.Contains(line, "[narrations]") || !strings.HasPrefix(line, "‹") {
		t.Errorf("the line should show the last tab with a count of those cut before it, got %q", line)
	}
	if width := ansi.StringWidth(line); width > 40 {
		t.Errorf("the line runs %d columns past a 40-column screen: %q", width, line)
	}
}

func TestATabKeyGoesToItsTabAndATakenKeyOrAnUnknownTabIsSaid(t *testing.T) {
	tabs := namedTabs(t, 80, "one", "two", "three")
	err := tabs.BindTabKeys(map[string]string{"alt+3": "three", "j": "two", "alt+9": "nine"})
	if err == nil || !strings.Contains(err.Error(), "tab key j is left unbound, because the table binds it") || !strings.Contains(err.Error(), `tab key alt+9 names no tab "nine"`) {
		t.Errorf("a key the table binds and a tab that does not exist should each be said, got %v", err)
	}
	press(tabs, tea.KeyPressMsg{Code: '3', Mod: tea.ModAlt})
	if got := tabs.names[tabs.at]; got != "three" {
		t.Errorf("alt+3 should show three, showed %s", got)
	}
}
