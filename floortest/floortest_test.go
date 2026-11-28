package floortest

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/datapointchris/gotermboard"
	"github.com/datapointchris/gotermstyle"
	"github.com/datapointchris/gotermstyle/tuitheme"
)

type sampleBoard struct {
	frame   gotermboard.Frame
	actions []gotermboard.Action
}

func (b sampleBoard) Sources() []gotermboard.Refresher          { return nil }
func (b sampleBoard) Groupings() []string                       { return nil }
func (b sampleBoard) Frame(time.Time, string) gotermboard.Frame { return b.frame }
func (b sampleBoard) Actions() []gotermboard.Action             { return b.actions }

func group(key string, rows ...string) gotermboard.Group {
	g := gotermboard.Group{Key: key, Title: gotermboard.Line{gotermboard.C(key, "")}}
	for _, row := range rows {
		g.Rows = append(g.Rows, gotermboard.Row{Key: row, Cells: []gotermboard.Cell{gotermboard.C(row, "")}})
	}
	return g
}

// sampleTabs is two tabs, the first of two groups with its cursor on the first group, and the
// first tab's board binding actions of its own.
func sampleTabs(t *testing.T, actions ...gotermboard.Action) *gotermboard.Tabs {
	t.Helper()
	t.Setenv(tuitheme.PathEnv, filepath.Join(t.TempDir(), "current.json"))
	columns := []gotermboard.Column{{Title: "NAME"}}
	tasks := sampleBoard{frame: gotermboard.Frame{
		Columns: columns, StartAt: "open",
		Groups: []gotermboard.Group{group("open", "write the check", "run it on a real board"), group("done", "read the key table")},
	}, actions: actions}
	notes := sampleBoard{frame: gotermboard.Frame{Columns: columns, Groups: []gotermboard.Group{group("notes", "a note")}}}
	tabs, err := gotermboard.NewTabs([]gotermboard.Tab{{Name: "tasks", Board: tasks}, {Name: "notes", Board: notes}}, gotermstyle.NewPalette(false), "")
	if err != nil {
		t.Fatal(err)
	}
	tabs.Update(tea.WindowSizeMsg{Width: 100, Height: 20})
	tabs.Init()
	return tabs
}

func TestTheSampleBoardMeetsTheFloor(t *testing.T) {
	Check(t, sampleTabs(t), Has{Views: true, List: true})

	archive := gotermboard.Action{Keys: []string{"/"}, Label: "search the archive", Footer: "/ archive", Run: func(m *gotermboard.Model) tea.Cmd {
		m.Say("searching the archive")
		return nil
	}}
	err := check(sampleTabs(t, archive), Has{Views: true, List: true})
	if err == nil || !strings.HasPrefix(err.Error(), "/ ") {
		t.Errorf("a board action on / should fail the check at /, got %v", err)
	}
}

// readerBoard keeps I/O out of Update: enter opens its reader once a read command answers, beside
// a clock's tick, and q quits through a closure of its own.
type readerBoard struct{ keys, open bool }

type readAnswered struct{}

func (b readerBoard) Init() tea.Cmd { return nil }

func (b readerBoard) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case readAnswered:
		b.open = true
	case tea.KeyPressMsg:
		switch msg.String() {
		case "?":
			b.keys = true
		case "esc":
			b.keys, b.open = false, false
		case "enter":
			tick := tea.Tick(time.Hour, func(time.Time) tea.Msg { return nil })
			return b, tea.Batch(tick, func() tea.Msg { return readAnswered{} })
		case "q":
			return b, func() tea.Msg { return tea.QuitMsg{} }
		}
	}
	return b, nil
}

func (b readerBoard) View() tea.View {
	switch {
	case b.keys:
		return tea.NewView("enter read  q quit")
	case b.open:
		return tea.NewView("the plan, in full")
	}
	return tea.NewView("> write the plan")
}

func TestABoardWhoseEnterReadsThroughACommandMeetsTheFloor(t *testing.T) {
	Check(t, readerBoard{}, Has{})
}
