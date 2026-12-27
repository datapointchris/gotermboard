package gotermboard

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/datapointchris/gotermstyle"
)

func TestChartsOverColumnsStartWhereEachTitleDrawsAndFollowTheColumnsAsThePanelMovesThem(t *testing.T) {
	var handed [][]int
	frame := Frame{
		ChartsOverColumns: func(_, _ int, starts []int) []Line {
			handed = append(handed, starts)
			return []Line{{C(strings.Repeat(" ", starts[1])+"HERE", "")}}
		},
		Columns: []Column{{Title: "NAME", NarrowsLast: true}, {Title: "WHAT", Min: 6}, {Title: "NOTE", Min: 6}},
		Groups: []Group{{Key: "g", Title: Line{C("group", "")}, Rows: []Row{{
			Key: "r", Cells: []Cell{C(strings.Repeat("n", 110), ""), C("kind", ""), C("a note", "")}, Detail: []Cell{C("what the panel says", "")},
		}}}},
	}
	m := NewModel(fixedBoard{frame}, gotermstyle.NewPalette(false))
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 12})
	lines := strings.Split(ansi.Strip(m.screen()), "\n")
	column := func(word string) int {
		t.Helper()
		for _, line := range lines {
			if at := strings.Index(line, word); at >= 0 {
				return ansi.StringWidth(line[:at])
			}
		}
		t.Fatalf("no %q on the screen:\n%s", word, strings.Join(lines, "\n"))
		return 0
	}
	if here, what := column("HERE"), column("WHAT"); here != what {
		t.Errorf("the chart starts at cell %d, want %d where WHAT draws", here, what)
	}
	before := column("WHAT")
	m.Update(tea.KeyPressMsg{Code: 'p', Text: "p"})
	lines = strings.Split(ansi.Strip(m.screen()), "\n")
	if column("WHAT") == before {
		t.Fatalf("the panel left WHAT at cell %d, so it moved nothing to follow:\n%s", before, strings.Join(lines, "\n"))
	}
	if here, what := column("HERE"), column("WHAT"); here != what {
		t.Errorf("after the panel moved the columns, the chart starts at cell %d, want %d", here, what)
	}
}
