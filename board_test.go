package gotermboard

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/datapointchris/gotermstyle"
	"github.com/datapointchris/gotermstyle/tuitheme"
)

func TestAFailedReadKeepsTheLastGoodValueAndSaysHowOldItIs(t *testing.T) {
	fail := false
	source := NewSource("queue", time.Second, func(context.Context) (string, string, error) {
		if fail {
			return "", "", errors.New("the backend is restarting")
		}
		return "good", "", nil
	})
	source.Refresh(context.Background())
	fail = true
	source.Refresh(context.Background())
	if got := source.Value(); got != "good" {
		t.Fatalf("value = %q after a failed read, want the last good one", got)
	}
	line := ReadStatus([]Status{source.Status(), source.Status()}, time.Now().Add(time.Minute))
	if got := strings.Count(line.Text(), "the backend is restarting"); got != 1 {
		t.Errorf("the strip says the reason %d times: %q", got, line.Text())
	}
	if !strings.Contains(line.Text(), "queue, queue 1m old: ") {
		t.Errorf("the strip does not name the failed reads and their age: %q", line.Text())
	}
}

func TestTheStripSaysOneThingWhileEveryReadIsOnSchedule(t *testing.T) {
	now := time.Now()
	on := Status{Name: "one", ReadAt: now.Add(-3 * time.Second), every: time.Minute}
	older := Status{Name: "two", ReadAt: now.Add(-30 * time.Second), every: time.Minute}
	if got := ReadStatus([]Status{on, older}, now).Text(); got != "read 3s ago" {
		t.Errorf("on schedule: %q", got)
	}
	late := Status{Name: "late", ReadAt: now.Add(-5 * time.Minute), every: time.Minute, Reading: true}
	asleep := Status{Name: "hosts", ReadAt: now, every: time.Minute, Note: "one did not answer"}
	line := ReadStatus([]Status{on, late, asleep}, now)
	if got := line.Text(); got != "read 0s ago · late 5m old, still reading · hosts: one did not answer" {
		t.Errorf("late and a note: %q", got)
	}
	if line[2].Code != Yellow || line[4].Code != "" {
		t.Errorf("a late read should be yellow and a note plain: %+v", line)
	}
}

type fixedBoard struct{ frame Frame }

func (b fixedBoard) Sources() []Refresher          { return nil }
func (b fixedBoard) Groupings() []string           { return nil }
func (b fixedBoard) Frame(time.Time, string) Frame { return b.frame }

type groupedBoard struct{ fixedBoard }

func (b groupedBoard) Groupings() []string { return []string{"one", "two"} }

func TestTheFooterListsOnlyTheKeysThisViewCanUse(t *testing.T) {
	plain := fixedBoard{Frame{Columns: []Column{{Title: "NAME"}}, Groups: []Group{{Key: "g", Rows: []Row{{Key: "r", Cells: []Cell{C("x", "")}}}}}}}
	withLines := fixedBoard{Frame{Columns: plain.frame.Columns, Groups: []Group{{Key: "g", Groups: []Group{{Key: "inner", Rows: []Row{{Key: "r", Under: C("the first line", ""), Detail: []Cell{C("more", "")}}}}}}}}}
	openRow := fixedBoard{Frame{Columns: plain.frame.Columns, Groups: []Group{{Key: "g", Rows: []Row{{Key: "r", Cells: []Cell{C("x", "")}, Detail: []Cell{C("more", "")}, StartsOpen: true}}}}}}
	fitsWhole := fixedBoard{Frame{Columns: []Column{{Title: "NAME"}, {Title: "DOING"}}, Groups: []Group{{Key: "g", Rows: []Row{
		{Key: "r", Cells: []Cell{C("x", ""), C("fits", "")}, Under: C("fits", ""), UnderWhereCut: true},
	}}}}}
	for _, test := range []struct {
		name         string
		board        Board
		width        int
		shown, unset []string
	}{
		{"nothing to offer", plain, 120, []string{"/ filter"}, []string{"v group", "f summaries", "p panel"}},
		{
			"every key has a use, and none every board binds is listed",
			groupedBoard{withLines},
			PanelFrom,
			[]string{"v group", "f summaries", "p panel"},
			[]string{"j/k", "[/]", "enter open", "space fold", "? keys", "q quit"},
		},
		{"a 60-column terminal with the cursor on an open row", openRow, 60, []string{"J/K scroll"}, nil},
		{"a summary only where cut, on a row the last column shows whole", fitsWhole, 120, nil, []string{"f summaries"}},
	} {
		screen := Once(test.board, gotermstyle.NewPalette(true), test.width, 10)
		for _, want := range test.shown {
			if !strings.Contains(screen, want) {
				t.Errorf("%s: no %q in %q", test.name, want, screen)
			}
		}
		for _, unwanted := range test.unset {
			if strings.Contains(screen, unwanted) {
				t.Errorf("%s: %q is listed in %q", test.name, unwanted, screen)
			}
		}
	}
}

// A view repeating its last column's text in Under, as a live table of agents repeats what each
// is doing, asks for the summary only where that column cut the text.
func TestASummaryAskedForOnlyWhereCutDrawsUnderTheCutRowAlone(t *testing.T) {
	cut := strings.Repeat("cut ", 40)
	frame := Frame{Columns: []Column{{Title: "NAME"}, {Title: "DOING"}}, Groups: []Group{{Key: "g", Rows: []Row{
		{Key: "fits", Cells: []Cell{C("fits", ""), C("whole", "")}, Under: C("whole", ""), UnderWhereCut: true},
		{Key: "cut", Cells: []Cell{C("cut", ""), C(cut, "")}, Under: C(cut, ""), UnderWhereCut: true},
	}}}}
	m := NewModel(fixedBoard{frame}, gotermstyle.NewPalette(false))
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 12})
	m.Update(typedKey("f"))
	lines := strings.Split(m.screen(), "\n")
	var under []int
	for i, line := range lines {
		if strings.Contains(line, "└─") {
			under = append(under, i)
		}
	}
	if len(under) != 1 || under[0] == 0 || !strings.Contains(lines[under[0]-1], "cut cut") {
		t.Fatalf("want one └─ line, under the row the column cut:\n%s", strings.Join(lines, "\n"))
	}
}

type twoLineBoard struct{ fixedBoard }

func (twoLineBoard) TwoLines() bool { return true }

func TestATwoLineBoardDrawsEachRowsSecondLineUntilFHidesIt(t *testing.T) {
	frame := Frame{Columns: []Column{{Title: "TITLE"}}, Groups: []Group{{Key: "g", Rows: []Row{
		{Key: "r", Cells: []Cell{C("the title", "")}, Under: C("its identity", "")},
	}}}}
	m := NewModel(twoLineBoard{fixedBoard{frame}}, gotermstyle.NewPalette(false))
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 12})
	if !strings.Contains(m.screen(), "└─ its identity") {
		t.Fatalf("a two-line board should open with its rows' second lines:\n%s", m.screen())
	}
	m.Update(typedKey("f"))
	if strings.Contains(m.screen(), "its identity") {
		t.Errorf("f should hide the second lines:\n%s", m.screen())
	}
}

type lookBoard struct{ fixedBoard }

func (lookBoard) Look(int) Look {
	return Look{Sides: 4, Ends: 1, Spread: true, Rules: true, BoldCursor: true, NoRowChevrons: true}
}

func TestALookDrawsInsideItsMarginWithTwoLineRowsRuledApartAndTheCursorsRowBoldOnTheSelection(t *testing.T) {
	document := func(int) []Line { return []Line{{C("text", "")}} }
	frame := Frame{
		StartAt: "one",
		Columns: []Column{{Title: "STATUS"}, {Title: "TITLE"}, {Title: "SIZE", Right: true}, {Right: true}, {Title: "BRANCH"}},
		Groups: []Group{{Key: "g", Title: Line{C("group", Bold)}, BetweenRows: RuleDotted, Rows: []Row{
			{
				Key: "one", Cells: []Cell{C("ready", Green), C("first title", ""), C("12", ""), C("+30", Green), C("main", Blue)},
				Second: Line{C("passing", Green), C("~/one", Cyan), C("   #1", Yellow)}, Document: document,
			},
			{
				Key: "two", Cells: []Cell{C("behind", Cyan), C("second", ""), C("1", ""), C("+40", Green), C("fix", Blue)},
				Second: Line{C("failing", Red), C("~/two", Cyan)}, Document: document,
			},
		}}},
	}
	path := filepath.Join(t.TempDir(), "current.json")
	if err := os.WriteFile(path, []byte(`{"ui": {"selection": {"fg": "#c5c8c6", "bg": "#373b41"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(tuitheme.PathEnv, path)
	const width, height, sides = 80, 11, 4
	m := NewModel(lookBoard{fixedBoard{frame}}, gotermstyle.NewPalette(true))
	m.Update(tea.WindowSizeMsg{Width: width, Height: height})
	lines := strings.Split(m.screen(), "\n")
	plain := make([]string, len(lines))
	for i, line := range lines {
		plain[i] = ansi.Strip(line)
	}
	screen := strings.Join(plain, "\n")
	if len(lines) != height || plain[0] != "" || plain[height-1] != "" {
		t.Fatalf("want %d lines with a blank one at each end:\n%s", height, screen)
	}
	for _, text := range plain[1 : height-1] {
		if text != "" && !strings.HasPrefix(text, strings.Repeat(" ", sides)) || ansi.StringWidth(text) > width-sides {
			t.Errorf("a line runs into the margin: %q", text)
		}
	}
	at := func(row int, word string) int {
		before, _, found := strings.Cut(plain[row], word)
		if !found {
			t.Fatalf("no %q on line %d:\n%s", word, row, screen)
		}
		return ansi.StringWidth(before)
	}
	// The titles, their rule, the group, then row one's two lines, a blank, the dotted rule and row two.
	if !strings.Contains(plain[2], "─") || !strings.Contains(plain[7], "┈") || plain[6] != "" {
		t.Errorf("want a rule under the titles and a blank and a dotted rule between the rows:\n%s", screen)
	}
	if at(1, "BRANCH")+len("BRANCH") != width-sides || at(4, "main") != at(1, "BRANCH") {
		t.Errorf("the spread columns should end on the table's edge, the branch under its title:\n%s", screen)
	}
	if at(4, "+30") != at(1, "SIZE")+len("SIZE")+2 {
		t.Errorf("an untitled column should keep beside the one before it:\n%s", screen)
	}
	if at(5, "passing") != at(4, "ready") || at(5, "~/one") != at(4, "first title") {
		t.Errorf("a second line's first cell sits under the row's first, and the rest from the second column:\n%s", screen)
	}
	if strings.Contains(screen, "▸") || !strings.Contains(plain[height-3], "─") {
		t.Errorf("want no row chevron and a rule over the keys:\n%s", screen)
	}
	tint := selectionTint(t, path)
	for _, row := range []int{4, 5} {
		if !strings.Contains(lines[row], tint+Bold) || ansi.StringWidth(lines[row]) != width-sides {
			t.Errorf("both of the cursor's lines should be bold on the selection to the table's edge: %q", lines[row])
		}
	}
	if strings.Contains(lines[8], tint) {
		t.Errorf("a row off the cursor took the selection: %q", lines[8])
	}

	m.Update(typedKey("G"))
	if !strings.Contains(ansi.Strip(m.screen()), "~/two") {
		t.Errorf("the cursor's last row should show its second line:\n%s", ansi.Strip(m.screen()))
	}
}

func TestNoLineOfAFrameIsWiderThanItsScreen(t *testing.T) {
	long := strings.Repeat("a long value that would wrap ", 12)
	frame := Frame{
		Strip:   []Line{{C(long, Bold)}},
		Columns: []Column{{Title: "", Max: 30}, {Title: "KIND", Max: 12}, {Title: "DOING"}},
		Groups: []Group{{
			Key: "working", Title: Line{C("WORKING", BoldYellow)}, Count: 1, Counted: true, Summary: Line{C(long, "")},
			Rows: []Row{
				{Key: "span", Span: Line{C(long, "")}, Detail: []Cell{C(long, "")}},
				{
					Key: "cells", Symbol: C("●", Yellow), Cells: []Cell{C(long, ""), C(long, Cyan), C(long, "")}, Detail: []Cell{C(long, "")},
					Second: Line{C(long, ""), C(long, Cyan)},
				},
				{Key: "wraps", Cells: []Cell{C("short", ""), C("kind", "")}, WrapLast: Line{C(long, Green)}},
			},
			Groups: []Group{{
				Key: "totals", Title: Line{C(long, Bold)}, Cells: []Cell{C(long, "")}, WrapLast: Line{C(long, Green), C(long, Yellow)},
				Below: []Line{{C(long, ""), C(long, Blue)}},
			}, {
				Key: "spanning", Title: Line{C("1544", Cyan)}, Span: Line{C(long, Bold)}, Beside: Items("", "alpha", "beta", "gamma"),
				Cells: []Cell{C("kind", "")}, WrapLast: Line{C(long, Green)}, Under: C(long, ""),
				Document: func(width int) []Line { return []Line{{C(strings.Repeat("x", width), "")}} },
			}},
		}},
	}
	pal := gotermstyle.NewPalette(true)
	for _, size := range []struct{ width, height int }{{188, 88}, {120, 40}, {PanelFrom, 20}, {60, 10}} {
		// A long Say and a long filter being typed each grow the footer.
		said, filtering := NewModel(fixedBoard{frame}, pal), NewModel(fixedBoard{frame}, pal)
		for _, m := range []*Model{said, filtering} {
			m.Update(tea.WindowSizeMsg{Width: size.width, Height: size.height})
		}
		said.Say(strings.Repeat(long, 3))
		filtering.Update(typedKey("/"))
		filtering.Update(tea.PasteMsg{Content: long})
		screens := map[string]string{
			"once": Once(fixedBoard{frame}, pal, size.width, size.height), "said": said.screen(), "filtering": filtering.screen(),
			"look": Once(lookBoard{fixedBoard{frame}}, pal, size.width, size.height),
		}
		for name, screen := range screens {
			lines := strings.Split(screen, "\n")
			if len(lines) > size.height {
				t.Errorf("%s %dx%d: %d lines", name, size.width, size.height, len(lines))
			}
			for _, line := range lines {
				if w := ansi.StringWidth(line); w > size.width {
					t.Errorf("%s %dx%d: a line %d wide: %q", name, size.width, size.height, w, ansi.Strip(line))
				}
			}
		}
	}
}

func TestACutMessageOpensWholeOnAReader(t *testing.T) {
	said := strings.Repeat("a message longer than the footer shows ", 20) + "and its end"
	m := NewModel(fixedBoard{Frame{Columns: []Column{{Title: ""}}}}, gotermstyle.NewPalette(false))
	m.Update(tea.WindowSizeMsg{Width: 60, Height: 20})
	m.Say(said)
	m.Update(tea.KeyPressMsg{Code: 'o', Mod: tea.ModCtrl})
	if m.reading == nil {
		t.Fatal("ctrl+o opened no reader over a message the footer cuts")
	}
	var read []string
	for _, line := range m.reading.document(60) {
		read = append(read, line[0].Text)
	}
	if got := strings.Join(read, "\n"); got != strings.Join(wrappedLines(said, 60), "\n") {
		t.Errorf("the reader holds %q, want the whole message", got)
	}
}

func TestCutLastDrawsOneLineEndingInAnEllipsis(t *testing.T) {
	long := strings.Repeat("a title too long for the screen ", 10)
	frame := Frame{
		Columns: []Column{{Title: ""}, {Title: "TITLE"}},
		Groups: []Group{{Key: "g", Title: Line{C("G", Bold)}, Rows: []Row{
			{Key: "r", Cells: []Cell{C("open", "")}, CutLast: Line{C("recurred  ", Red), C(long, "")}},
		}}},
	}
	screen := ansi.Strip(Once(fixedBoard{frame}, gotermstyle.NewPalette(false), 80, 10))
	var drawn []string
	for line := range strings.SplitSeq(screen, "\n") {
		if strings.Contains(line, "a title") {
			drawn = append(drawn, strings.TrimRight(line, " "))
		}
	}
	if len(drawn) != 1 || !strings.Contains(drawn[0], "recurred  a title") || !strings.HasSuffix(drawn[0], "…") {
		t.Fatalf("want one line keeping its lead and ending in …:\n%s", screen)
	}
}

func TestACutColumnTakesItsWidestCutAndANarrowScreenCutsItBeforeTheColumnsAfterIt(t *testing.T) {
	title := Line{C("recurred  ", Red), C(strings.Repeat("a title too long for the screen ", 10), "")}
	frame := Frame{
		Columns: []Column{{Title: ""}, {Title: "TITLE", Cut: true}, {Title: "WHY"}, {Title: "AGE"}},
		Groups: []Group{{Key: "g", Title: Line{C("G", Bold)}, Rows: []Row{
			{Key: "long", Cells: []Cell{C("open", ""), C("held", ""), C("3d", "")}, Cut: title},
			{Key: "short", Cells: []Cell{C("shut", ""), C("passed by hand", ""), C("12d", "")}, Cut: Line{C("short", "")}},
			{Key: "none", Cells: []Cell{C("idle", ""), C("waits", ""), C("1d", "")}},
		}}},
	}
	// The columns after the cut are WHY, as wide as "passed by hand", the gap and AGE.
	const after = len("passed by hand") + 2 + len("AGE")
	whys := map[int]int{}
	for _, width := range []int{80, 120, 400} {
		screen := ansi.Strip(Once(fixedBoard{frame}, gotermstyle.NewPalette(false), width, 10))
		starts := map[string]int{}
		var cutTitle string
		for line := range strings.SplitSeq(screen, "\n") {
			for _, word := range []string{"WHY", "held", "passed by hand", "waits", "recurred"} {
				if i := strings.Index(line, word); i >= 0 {
					starts[word] = ansi.StringWidth(line[:i])
				}
			}
			if i, held := strings.Index(line, "recurred"), strings.Index(line, "held"); i >= 0 && held > i {
				cutTitle = strings.TrimRight(line[i:held], " ")
			}
		}
		why := starts["WHY"]
		if starts["held"] != why || starts["passed by hand"] != why || starts["waits"] != why {
			t.Fatalf("at %d wide, every row's WHY, one with no Cut included, should start under the title's, at %v:\n%s", width, starts, screen)
		}
		whys[width] = why
		if width == 400 {
			if cutTitle != title.Text()[:len(title.Text())-1] || why != starts["recurred"]+title.width()+2 {
				t.Fatalf("at %d wide, the column should be as wide as the whole title, with WHY after it:\n%s", width, screen)
			}
			continue
		}
		if width-why != after || !strings.HasPrefix(cutTitle, "recurred  a title") || !strings.HasSuffix(cutTitle, "…") {
			t.Fatalf("at %d wide, the title should end in an ellipsis with WHY %d from the edge:\n%s", width, after, screen)
		}
	}
	if whys[120]-whys[80] != 40 {
		t.Errorf("the cut column should take the 40 cells a wider screen adds, WHY started at %v", whys)
	}
}

func TestANarrowScreenTakesFromTheOtherColumnsDownToTheirMinBeforeOneThatNarrowsLast(t *testing.T) {
	name := "a run's name that is fifty cells long, every cell"
	kind := "a kind thirty cells long, too."
	frame := Frame{
		Columns: []Column{{Title: "", Max: 60, NarrowsLast: true}, {Title: "KIND", Min: 20, Max: 30}, {Title: "DETAIL"}},
		Groups: []Group{{Key: "g", Title: Line{C("G", Bold)}, Rows: []Row{
			{Key: "r", Cells: []Cell{C(name, ""), C(kind, ""), C("a detail of some length here", "")}},
		}}},
	}
	screen := ansi.Strip(Once(fixedBoard{frame}, gotermstyle.NewPalette(false), 104, 10))
	if !strings.Contains(screen, name) || strings.Contains(screen, kind) || !strings.Contains(screen, "a kind thirty") {
		t.Fatalf("at 104 wide, the name should show whole and the kind give way:\n%s", screen)
	}
	screen = ansi.Strip(Once(fixedBoard{frame}, gotermstyle.NewPalette(false), 80, 10))
	if strings.Contains(screen, name) || !strings.Contains(screen, "a kind thirty cells") {
		t.Fatalf("at 80 wide, the kind should keep its Min of 20 and the name give way:\n%s", screen)
	}
}

func TestTitlesTakeALineOfTheirOwnWhereTheFirstGroupsLabelIsWiderThanItsColumn(t *testing.T) {
	const label = "a channel whose label runs long"
	frame := Frame{
		Columns: []Column{{Title: "NAME"}, {Title: "STATE"}, {Title: "AGE"}},
		Groups: []Group{
			{Key: "long", Title: Line{C(label, Bold)}, Rows: []Row{{Key: "r", Cells: []Cell{C("x", ""), C("open", ""), C("3d", "")}}}},
			{Key: "short", Title: Line{C("b", Bold)}, Rows: []Row{{Key: "s", Cells: []Cell{C("y", ""), C("shut", ""), C("9d", "")}}}},
		},
	}
	for _, c := range []struct {
		width   int
		ownLine bool
	}{{50, true}, {100, false}} {
		screen := ansi.Strip(Once(fixedBoard{frame}, gotermstyle.NewPalette(false), c.width, 12))
		lines := strings.Split(screen, "\n")
		titles := slices.IndexFunc(lines, func(l string) bool { return strings.Contains(l, "STATE") })
		header := slices.IndexFunc(lines, func(l string) bool { return strings.Contains(l, label[:10]) })
		row := slices.IndexFunc(lines, func(l string) bool { return strings.Contains(l, "open") })
		if titles < 0 || header < 0 || row < 0 || (titles < header) != c.ownLine || (titles == header) == c.ownLine {
			t.Fatalf("at %d wide, the titles should sit on a line of their own: %v:\n%s", c.width, c.ownLine, screen)
		}
		column := func(line, word string) int {
			before, _, _ := strings.Cut(line, word)
			return ansi.StringWidth(before)
		}
		for title, cell := range map[string]string{"STATE": "open", "AGE": "3d"} {
			if at, under := column(lines[titles], title), column(lines[row], cell); at != under {
				t.Errorf("at %d wide, %s starts at %d and its cell %q at %d:\n%s", c.width, title, at, cell, under, screen)
			}
		}
	}
}

// countedBoard draws what its one source last read, and counts every read it makes.
type countedBoard struct {
	source *Source[string]
	reads  *atomic.Int64
}

func newCountedBoard(answer *atomic.Value) countedBoard {
	reads := &atomic.Int64{}
	return countedBoard{reads: reads, source: NewSource("answer", 0, func(context.Context) (string, string, error) {
		reads.Add(1)
		return answer.Load().(string), "", nil
	})}
}

func (b countedBoard) Sources() []Refresher { return []Refresher{b.source} }
func (b countedBoard) Groupings() []string  { return nil }
func (b countedBoard) Frame(time.Time, string) Frame {
	return Frame{Columns: []Column{{Title: "NAME"}, {Title: "VALUE"}}, Groups: []Group{{
		Key: "g", Title: Line{C("GROUP", Bold)},
		Rows: []Row{{Key: "first", Cells: []Cell{C("first", ""), C(b.source.Value(), "")}}, {Key: "second", Cells: []Cell{C("second", ""), C("still", "")}}},
	}}}
}

// runReads runs what a key or a reveal returned, leaving out the clock, which waits.
func runReads(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	if batch, ok := cmd().(tea.BatchMsg); ok {
		for _, each := range batch {
			runReads(each)
		}
	}
}

func press(t *Tabs, key tea.KeyPressMsg) tea.Cmd {
	_, cmd := t.Update(key)
	return cmd
}

var (
	tabKey   = tea.KeyPressMsg{Code: tea.KeyTab}
	downKey  = tea.KeyPressMsg{Code: 'j', Text: "j"}
	upKey    = tea.KeyPressMsg{Code: 'k', Text: "k"}
	enterKey = tea.KeyPressMsg{Code: tea.KeyEnter}
	spaceKey = tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}
)

func twoTabs(t *testing.T, answer *atomic.Value) (*Tabs, countedBoard, countedBoard) {
	t.Helper()
	one, two := newCountedBoard(answer), newCountedBoard(answer)
	tabs, err := NewTabs([]Tab{{Name: "one", Board: one}, {Name: "two", Board: two}}, gotermstyle.NewPalette(false), "")
	if err != nil {
		t.Fatal(err)
	}
	return tabs, one, two
}

func TestAHiddenTabStartsNoReadAndAReturningTabDrawsItsLastReadThenReads(t *testing.T) {
	answer := &atomic.Value{}
	answer.Store("before")
	tabs, one, two := twoTabs(t, answer)
	// A tick's reads are in a batch with the clock, which waits, so the showing tab's
	// claim is settled here by reading by hand.
	tickShowing := func(showing countedBoard) {
		tabs.Update(tickMsg(time.Now().Add(time.Hour)))
		showing.source.Refresh(context.Background())
	}
	runReads(tabs.active().reveal(time.Now()))
	tickShowing(one)
	if got := two.reads.Load(); got != 0 {
		t.Fatalf("the hidden tab read %d times", got)
	}

	runReads(press(tabs, tabKey))
	settled := one.reads.Load()
	tickShowing(two)
	if got := one.reads.Load(); got != settled {
		t.Errorf("the tab that went hidden read again: %d then %d", settled, got)
	}

	answer.Store("after")
	returned := press(tabs, tabKey)
	if got := tabs.View().Content; !strings.Contains(got, "before") {
		t.Errorf("a returning tab should draw its last read first:\n%s", got)
	}
	runReads(returned)
	tabs.Update(refreshedMsg{})
	if got := tabs.View().Content; !strings.Contains(got, "after") {
		t.Errorf("a returning tab should read at once:\n%s", got)
	}
}

// orderedBoard draws one row per key, in the order keys holds them.
type orderedBoard struct{ keys []string }

func (b *orderedBoard) Sources() []Refresher { return nil }
func (b *orderedBoard) Groupings() []string  { return nil }
func (b *orderedBoard) Frame(time.Time, string) Frame {
	rows := make([]Row, 0, len(b.keys))
	for _, key := range b.keys {
		rows = append(rows, Row{Key: key, Cells: []Cell{C(key, "")}})
	}
	return Frame{Columns: []Column{{Title: "ROW"}}, Groups: []Group{{Rows: rows}}}
}

func TestAHeldCursorStaysOnItsLineAsItsRowSortsAwayThenFollowsRowsAgain(t *testing.T) {
	board := &orderedBoard{keys: []string{"a", "b", "c", "d"}}
	m := NewModel(board, gotermstyle.NewPalette(false))
	m.Update(tea.WindowSizeMsg{Width: 60, Height: 12})
	m.MoveCursorTo("b")
	m.HoldLine()
	board.keys = []string{"a", "c", "d", "b"}
	m.Update(refreshedMsg{})
	if got := m.Cursor(); got != "c" {
		t.Fatalf("the held cursor should stay on its line, which c now takes, not on %q", got)
	}
	board.keys = []string{"a", "d", "b", "c"}
	m.Update(refreshedMsg{})
	if got := m.Cursor(); got != "c" {
		t.Fatalf("once the hold is spent the cursor should follow its row, c, not sit on %q", got)
	}
}

// landingBoard draws its placeholder until its one source has read, then the frame the read brought.
type landingBoard struct {
	placeholder, read Frame
	source            *Source[string]
}

func (b *landingBoard) Sources() []Refresher { return []Refresher{b.source} }
func (b *landingBoard) Groupings() []string  { return nil }
func (b *landingBoard) Frame(time.Time, string) Frame {
	if b.source.Status().ReadAt.IsZero() {
		return b.placeholder
	}
	return b.read
}

func TestTheCursorGoesToTheStartKeyOnceItShowsUnlessAKeyOrEveryReadCameFirst(t *testing.T) {
	row := func(key string) Row { return Row{Key: key, Cells: []Cell{C(key, "")}} }
	columns := []Column{{Title: "NAME"}}
	chain := Frame{StartAt: "chain", Columns: columns, Groups: []Group{{
		Key: "chain", Title: Line{C("CHAIN", "")}, Detail: []Cell{C("every worker", "")},
		Rows: []Row{row("coordinator"), row("worker")},
	}}}
	opened := func(placeholder ...Row) (*landingBoard, *Model) {
		board := &landingBoard{placeholder: Frame{Columns: columns, Groups: []Group{{Rows: placeholder}}}}
		board.source = NewSource("rows", 0, func(context.Context) (string, string, error) { return "", "", nil })
		m := NewModel(board, gotermstyle.NewPalette(false))
		m.Update(tea.WindowSizeMsg{Width: 60, Height: 12})
		return board, m
	}
	lands := func(board *landingBoard, m *Model, frame Frame) {
		board.read = frame
		board.source.Refresh(context.Background())
		m.Update(refreshedMsg{})
	}

	board, m := opened(row("reading"))
	lands(board, m, chain)
	if got := m.Cursor(); got != "chain" {
		t.Fatalf("the cursor should leave the placeholder for the start key once it shows, not sit on %q", got)
	}
	later := chain
	later.StartAt = "worker"
	lands(board, m, later)
	if got := m.Cursor(); got != "chain" {
		t.Errorf("a start already taken should hold, not move the cursor to %q", got)
	}

	board, m = opened(row("reading"), row("coordinator"))
	m.Update(downKey)
	lands(board, m, chain)
	if got := m.Cursor(); got != "coordinator" {
		t.Errorf("a start key arriving after a key moved the cursor should leave it there, not move it to %q", got)
	}

	board, m = opened(row("reading"))
	lands(board, m, Frame{StartAt: "chain", Columns: columns, Groups: []Group{{Rows: []Row{row("coordinator"), row("worker")}}}})
	landedOn := m.Cursor()
	lands(board, m, chain)
	if got := m.Cursor(); got != landedOn {
		t.Errorf("a start key that only a later read brings should leave the cursor on %q, not move it to %q", landedOn, got)
	}
}

func TestEachTabKeepsItsCursorAndFolds(t *testing.T) {
	answer := &atomic.Value{}
	answer.Store("value")
	tabs, _, _ := twoTabs(t, answer)
	tabs.Update(tea.WindowSizeMsg{Width: 100, Height: 20})
	runReads(tabs.active().reveal(time.Now()))
	press(tabs, downKey)
	press(tabs, tabKey)
	press(tabs, upKey)
	press(tabs, enterKey)
	if got := tabs.View().Content; !strings.Contains(got, "[two]") || !strings.Contains(got, "▸ GROUP") {
		t.Errorf("the second tab should have folded its group:\n%s", got)
	}
	press(tabs, tabKey)
	got := tabs.View().Content
	if !strings.Contains(got, "[one]") || !strings.Contains(got, "▾ GROUP") {
		t.Errorf("the first tab should keep its group open:\n%s", got)
	}
	if !strings.Contains(got, "▌   second") {
		t.Errorf("the first tab should keep its cursor on the second row:\n%s", got)
	}
}

func TestOneTabDrawsNoTabLineAndAnUnknownTabIsAnError(t *testing.T) {
	answer := &atomic.Value{}
	answer.Store("value")
	single, err := NewTabs([]Tab{{Name: "only", Board: newCountedBoard(answer)}}, gotermstyle.NewPalette(false), "only")
	if err != nil {
		t.Fatal(err)
	}
	if got := single.View().Content; strings.Contains(got, "only") || strings.Contains(got, "tab next view") {
		t.Errorf("one tab should have no line and no key:\n%s", got)
	}
	_, err = NewTabs([]Tab{{Name: "only", Board: newCountedBoard(answer)}}, gotermstyle.NewPalette(false), "other")
	if err == nil || !strings.Contains(err.Error(), "only") {
		t.Errorf("an unknown tab should name the tabs: %v", err)
	}
}

// changingBoard holds a row whose state and age the test moves.
type changingBoard struct{ state, age string }

func (b *changingBoard) Sources() []Refresher { return nil }
func (b *changingBoard) Groupings() []string  { return nil }
func (b *changingBoard) Frame(time.Time, string) Frame {
	group := Group{Key: "g", Rows: []Row{{Key: "row", Cells: []Cell{C("row", ""), C(b.state, ""), Ticking(b.age, "")}}}}
	return Frame{Columns: []Column{{Title: "NAME"}, {Title: "STATE"}, {Title: "AGE"}}, Groups: []Group{group}}
}

func TestARowThatChangedWearsTheCueForAWhileAndAnAgeNeverLightsIt(t *testing.T) {
	board := &changingBoard{state: "running", age: "1s"}
	now := time.Now()
	m := newModel(board, painter{pal: gotermstyle.NewPalette(false), theme: &liveTheme{current: tuitheme.Default()}}, context.Background(), func() {})
	m.width, m.height = 100, 20
	m.reveal(now)
	m.cursor, m.placed = "g", settled
	worn := func() bool { return strings.Contains(m.screen(), CueGlyph) }
	if worn() {
		t.Fatalf("a first frame marks nothing:\n%s", m.screen())
	}
	board.state = "filled in by a second pass"
	m.rebuild(now.Add(settleFor))
	if worn() {
		t.Errorf("a frame while the first reads settle marks nothing:\n%s", m.screen())
	}
	board.age = "2s"
	m.rebuild(now.Add(settleFor + time.Second))
	if worn() {
		t.Errorf("an age moving marks nothing:\n%s", m.screen())
	}
	changed := now.Add(settleFor + 2*time.Second)
	board.state = "failed"
	m.rebuild(changed)
	if !worn() {
		t.Errorf("a state moving should wear the cue:\n%s", m.screen())
	}
	m.rebuild(changed.Add(CueFor - time.Second))
	if !worn() {
		t.Errorf("the cue should last:\n%s", m.screen())
	}
	m.rebuild(changed.Add(CueFor))
	if worn() {
		t.Errorf("the cue should end:\n%s", m.screen())
	}
	board.state = "running"
	m.reveal(now.Add(3 * time.Minute))
	if worn() {
		t.Errorf("a return marks nothing, whatever moved while it was hidden:\n%s", m.screen())
	}
}

func TestGroupCellsShareTheRowsColumnsAndALastCellWraps(t *testing.T) {
	bar := Line{C(strings.Repeat("▰", 30), Green), C(strings.Repeat("▱", 30), "")}
	frame := Frame{
		Columns: []Column{{Title: ""}, {Title: "DONE", Right: true}, {Title: "BAR"}},
		Groups: []Group{{
			Key: "g", Title: Line{C("TOTAL", Bold)}, Cells: []Cell{C("12", "")}, WrapLast: bar,
			Below: []Line{{C("the name", "")}},
			Rows:  []Row{{Key: "r", Cells: []Cell{C("a row", ""), C("3", "")}, WrapLast: Line{C("▰▰", Green)}}},
		}},
	}
	screen := Once(fixedBoard{frame}, gotermstyle.NewPalette(false), 40, 12)
	lines := strings.Split(screen, "\n")
	column := func(line, text string) int {
		before, _, _ := strings.Cut(line, text)
		return ansi.StringWidth(before)
	}
	titles, total, continued := lines[0], lines[1], lines[2]
	if at := column(titles, "BAR"); at != column(total, "▰") || at != column(continued, "▰") {
		t.Errorf("the bar should start at its column on every line:\n%s", screen)
	}
	if done, rest := strings.Count(screen, "▰"), strings.Count(screen, "▱"); done != 32 || rest != 30 {
		t.Errorf("the bars should keep every cell, kept %d and %d:\n%s", done, rest, screen)
	}
	if !strings.Contains(lines[4], "the name") {
		t.Errorf("the line below should follow the header and its bar:\n%s", screen)
	}
}

func TestAnItemsLineEndsInTheCountOfWhatDidNotFit(t *testing.T) {
	frame := Frame{Columns: []Column{{Title: ""}}, Groups: []Group{{
		Key: "g", Title: Line{C("head", "")}, Below: []Line{Items("", "alpha", "beta", "gamma", "delta")},
	}}}
	drawn := func(width int) string { return Once(fixedBoard{frame}, gotermstyle.NewPalette(false), width, 6) }
	if got := drawn(60); !strings.Contains(got, "alpha, beta, gamma, delta") {
		t.Errorf("every item should show where they fit:\n%s", got)
	}
	if got := drawn(22); !strings.Contains(got, "alpha, beta, +2") {
		t.Errorf("the items that do not fit should become a count:\n%s", got)
	}
	if got := drawn(5); !strings.Contains(got, "+4") {
		t.Errorf("no room for an item should leave the count alone:\n%s", got)
	}
}

func TestAFilterReachesAGroupTheViewDoesNotShow(t *testing.T) {
	frame := Frame{Columns: []Column{{Title: ""}, {Title: "N"}}, Groups: []Group{
		{Key: "shown", Title: Line{C("first", "")}, Cells: []Cell{C("1", "")}},
		{Key: "beyond", Title: Line{C("second", "")}, Cells: []Cell{C("2", "")}, FilterOnly: true, Text: "the long text"},
		{Key: "labels", Title: Line{C("long text", "")}, Cells: []Cell{C("3", "")}, Heading: true},
	}}
	m := NewModel(fixedBoard{frame}, gotermstyle.NewPalette(false))
	if got := m.screen(); strings.Contains(got, "second") {
		t.Errorf("a group past the view should stay out of the table:\n%s", got)
	}
	m.setFilter("long text")
	got := m.screen()
	if !strings.Contains(got, "second") || strings.Contains(got, "first") {
		t.Errorf("the filter should find the group past the view and nothing else:\n%s", got)
	}
	if slices.ContainsFunc(m.nodes(), func(n node) bool { return n.key == "labels" }) {
		t.Errorf("a heading's own words should match nothing:\n%s", got)
	}
}

func TestAStillHeaderTakesNoCursorAndStaysAboveWhatScrolls(t *testing.T) {
	var rows []Row
	for i := range 30 {
		rows = append(rows, Row{Key: "r" + strconv.Itoa(i), Cells: []Cell{C("row "+strconv.Itoa(i), ""), C("x", "")}})
	}
	frame := Frame{StartAt: "r3", Columns: []Column{{Title: ""}, {Title: "COUNT"}}, Groups: []Group{
		{Key: "total", Title: Line{C("TOTAL", "")}, Cells: []Cell{C("9", "")}, Still: true, Gap: true},
		{Key: "g", Title: Line{C("group", "")}, Cells: []Cell{C("9", "")}, Rows: rows},
	}}
	m := NewModel(fixedBoard{frame}, gotermstyle.NewPalette(false))
	m.Update(tea.WindowSizeMsg{Width: 60, Height: 12})
	if m.Cursor() != "r3" {
		t.Errorf("the cursor should start on the key the frame names, not %q", m.Cursor())
	}
	m.move(len(rows))
	got := m.screen()
	for _, want := range []string{"COUNT", "TOTAL", "row 29"} {
		if !strings.Contains(got, want) {
			t.Errorf("scrolled to the bottom, the screen should hold %q:\n%s", want, got)
		}
	}
	m.move(-len(rows) - 5)
	if m.Cursor() != "g" {
		t.Errorf("the cursor should stop short of the still header, on %q", m.Cursor())
	}
}

type followingBoard struct {
	fixedBoard
	heard *[]string
}

func (b followingBoard) CursorOn(key string) { *b.heard = append(*b.heard, key) }

type lastRowBoard struct {
	fixedBoard
	heard *[]bool
}

func (lastRowBoard) Tails() bool               { return true }
func (b lastRowBoard) CursorOnLastRow(on bool) { *b.heard = append(*b.heard, on) }

func TestALastRowBoardHearsWhetherTheCursorSitsOnTheLastRowTheFilterLeaves(t *testing.T) {
	var rows []Row
	for i := range 20 {
		key := "row-" + strconv.Itoa(i)
		rows = append(rows, Row{Key: key, Cells: []Cell{C(key, "")}})
	}
	var heard []bool
	m := NewModel(lastRowBoard{fixedBoard{Frame{Columns: []Column{{Title: ""}}, Groups: []Group{{Key: "g", Rows: rows}}}}, &heard}, gotermstyle.NewPalette(false))
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 8})
	m.Update(upKey)
	for _, key := range []tea.KeyPressMsg{typedKey("/"), typedKey("8"), enterKey} {
		m.Update(key)
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if want := []bool{true, false, true, false}; !slices.Equal(heard, want) {
		t.Errorf("started on the last row, moved up, filtered to row-8 and row-18 and cleared, the board should hear %v, not %v", want, heard)
	}
}

func TestShownRowsLeavesOutTheRowsThatTheFilterAndAFoldHide(t *testing.T) {
	var groups []Group
	for _, g := range []string{"a", "b"} {
		var rows []Row
		for i := range 10 {
			key := g + "-" + strconv.Itoa(i)
			rows = append(rows, Row{Key: key, Cells: []Cell{C(key, "")}})
		}
		groups = append(groups, Group{Key: "group-" + g, Rows: rows})
	}
	m := NewModel(fixedBoard{Frame{Columns: []Column{{Title: ""}}, Groups: groups}}, gotermstyle.NewPalette(false))
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 8})
	if got := m.ShownRows(); len(got) != 20 || got[0] != "a-0" || got[19] != "b-9" {
		t.Fatalf("unfiltered, ShownRows answers %v, want all 20 rows in order, scrolled off or not", got)
	}
	for _, key := range []tea.KeyPressMsg{typedKey("/"), typedKey("3"), enterKey} {
		m.Update(key)
	}
	if got := m.ShownRows(); !slices.Equal(got, []string{"a-3", "b-3"}) {
		t.Errorf("filtered to 3, ShownRows answers %v, want a-3 and b-3", got)
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if !m.MoveCursorTo("group-b") {
		t.Fatal("the second group does not show")
	}
	m.FoldUnderCursor()
	if got := m.ShownRows(); len(got) != 10 || got[0] != "a-0" || got[9] != "a-9" {
		t.Errorf("with the filter cleared and the second group folded, ShownRows answers %v, want the first group's 10 rows", got)
	}
}

type askingBoard struct {
	fixedBoard
	answers *[]string
}

func (b askingBoard) Actions() []Action {
	heard := func(said string) tea.Cmd {
		*b.answers = append(*b.answers, said)
		return nil
	}
	return []Action{{Keys: []string{"m"}, Run: func(m *Model) tea.Cmd {
		var listing []Line
		for i := range 6 {
			listing = append(listing, Line{C("listed-"+strconv.Itoa(i), "")})
		}
		m.Ask(Question{Listing: listing, Text: "merge into:", Typed: true, Answer: heard, Cancel: func() tea.Cmd { m.Say("nothing merged"); return heard("canceled") }})
		return nil
	}}}
}

func TestAQuestionTakesEveryKeyUntilEnterHandsItTheLineOrEscClosesIt(t *testing.T) {
	var rows []Row
	for i := range 20 {
		key := "row-" + strconv.Itoa(i)
		rows = append(rows, Row{Key: key, Cells: []Cell{C(key, "")}})
	}
	var answers []string
	frame := Frame{Columns: []Column{{Title: ""}}, Groups: []Group{{Key: "g", Rows: rows}}}
	m := NewModel(askingBoard{fixedBoard{frame}, &answers}, gotermstyle.NewPalette(false))
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 8})
	for _, key := range []tea.KeyPressMsg{typedKey("/"), typedKey("r"), typedKey("o"), typedKey("w"), enterKey, typedKey("G"), typedKey("m")} {
		m.Update(key)
	}
	if screen := m.screen(); !strings.Contains(screen, "row-19") || !strings.Contains(screen, "listed-2\n3 more\nmerge into:") {
		t.Errorf("the question's listing should stop where the cursor's row would leave the screen, and count the rest:\n%s", screen)
	}
	for _, key := range []tea.KeyPressMsg{typedKey("q"), spaceKey, typedKey("x"), spaceKey, enterKey, typedKey("m"), typedKey("y")} {
		m.Update(key)
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if strings.Join(answers, ",") != "q x,canceled" {
		t.Errorf("answers %q, want the one line enter handed over, trimmed, then the cancel", answers)
	}
	if screen := m.screen(); strings.Contains(screen, "merge into:") || !strings.Contains(screen, "nothing merged") {
		t.Errorf("esc should close the question and say what the cancel said over the kept filter:\n%s", screen)
	}
}

type boxBoard struct {
	fixedBoard
	answers *[]string
	draft   *string
}

func (b boxBoard) Actions() []Action {
	return []Action{{Keys: []string{"r"}, Run: func(m *Model) tea.Cmd {
		m.Ask(Question{Text: "reply:", Box: 4, Draft: *b.draft, Kept: func(typed string) { *b.draft = typed }, Answer: func(typed string) tea.Cmd {
			*b.answers = append(*b.answers, typed)
			return nil
		}})
		return nil
	}}}
}

type panelBoard struct{ boxBoard }

func (panelBoard) Look(int) Look { return Look{FooterPanel: true} }

// A board whose look asks for a footer panel draws a box question's text and answer in one border,
// a rule between them, and what a key said in a border of its own.
func TestAFooterPanelBordersTheQuestionWithItsAnswerAndWhatAKeySaid(t *testing.T) {
	var answers []string
	draft := ""
	frame := Frame{Columns: []Column{{Title: ""}}, Groups: []Group{{Key: "g", Rows: []Row{{Key: "row-0", Cells: []Cell{C("row-0", "")}}}}}}
	m := NewModel(panelBoard{boxBoard{fixedBoard{frame}, &answers, &draft}}, gotermstyle.NewPalette(false))
	m.Update(tea.WindowSizeMsg{Width: 30, Height: 20})
	m.Update(typedKey("r"))
	m.Update(typedKey("a"))
	asked := strings.Split(m.screen(), "\n")
	at := slices.IndexFunc(asked, func(line string) bool { return strings.HasPrefix(line, "│ reply:") })
	if at < 1 || !strings.HasPrefix(asked[at-1], "╭") || !strings.HasPrefix(asked[at+1], "├") || !strings.HasPrefix(asked[at+2], "│ a█") || strings.Count(m.screen(), "╭") != 1 {
		t.Fatalf("the question's text and its answer should share one border, a rule between them:\n%s", m.screen())
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	m.Say("refused")
	if screen := m.screen(); !strings.Contains(screen, "╭") || !strings.Contains(screen, "│ refused") || !strings.Contains(screen, "╰") {
		t.Errorf("what a key said should draw in a border:\n%s", screen)
	}
}

// A box takes several lines under the table, alt+enter starting each, and enter hands them over.
// esc keeps what was typed, and the next question opens on it.
func TestABoxTakesLinesUntilEnterAndEscKeepsThemForTheNextAsk(t *testing.T) {
	var rows []Row
	for i := range 20 {
		key := "row-" + strconv.Itoa(i)
		rows = append(rows, Row{Key: key, Cells: []Cell{C(key, "")}})
	}
	var answers []string
	draft := ""
	frame := Frame{Columns: []Column{{Title: ""}}, Groups: []Group{{Key: "g", Rows: rows}}}
	m := NewModel(boxBoard{fixedBoard{frame}, &answers, &draft}, gotermstyle.NewPalette(false))
	m.Update(tea.WindowSizeMsg{Width: 40, Height: 20})
	altEnter := tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModAlt}
	for _, key := range []tea.KeyPressMsg{typedKey("r"), typedKey("a"), altEnter, typedKey("b")} {
		m.Update(key)
	}
	if screen := m.screen(); !strings.Contains(screen, "row-0") || !strings.Contains(screen, "│ a ") || !strings.Contains(screen, "│ b█") || !strings.Contains(screen, "╰") {
		t.Errorf("the box should draw each typed line under the table:\n%s", screen)
	}
	m.Update(enterKey)
	if len(answers) != 1 || answers[0] != "a\nb" {
		t.Fatalf("answers %q, want the two lines enter handed over", answers)
	}
	for _, key := range []tea.KeyPressMsg{typedKey("r"), typedKey("c"), {Code: tea.KeyEscape}, typedKey("r")} {
		m.Update(key)
	}
	if draft != "c" || !strings.Contains(m.screen(), "│ c█") {
		t.Errorf("esc kept %q and the next box shows:\n%s\nwant c kept and shown again", draft, m.screen())
	}
}

func TestATypedAnswerWrapsOntoMoreLinesThenShowsItsEndPastAThirdOfTheScreen(t *testing.T) {
	var rows []Row
	for i := range 20 {
		key := "row-" + strconv.Itoa(i)
		rows = append(rows, Row{Key: key, Cells: []Cell{C(key, "")}})
	}
	var answers []string
	frame := Frame{Columns: []Column{{Title: ""}}, Groups: []Group{{Key: "g", Rows: rows}}}
	m := NewModel(askingBoard{fixedBoard{frame}, &answers}, gotermstyle.NewPalette(false))
	m.Update(tea.WindowSizeMsg{Width: 30, Height: 32})
	m.Update(typedKey("G"))
	m.Update(typedKey("m"))
	m.Update(tea.PasteMsg{Content: "focus on the tests and leave the api alone"})
	if screen := m.screen(); !strings.Contains(screen, "› focus on the tests and leave\n  the api alone█") || !strings.Contains(screen, "row-19") {
		t.Errorf("the answer should wrap under its first line with the cursor's row in view:\n%s", screen)
	}
	m.Update(spaceKey)
	m.Update(tea.PasteMsg{Content: strings.Repeat("more words ", 30)})
	screen := m.screen()
	if strings.Contains(screen, "focus on") || !strings.Contains(screen, "\n… ") || !strings.HasSuffix(strings.Split(screen, "\nenter answers")[0], "words█") {
		t.Errorf("an answer past a third of the screen should show its end under a … :\n%s", screen)
	}
	m.Update(enterKey)
	if len(answers) != 1 || !strings.HasPrefix(answers[0], "focus on the tests and leave the api alone more words") {
		t.Errorf("enter should hand over the whole answer, got %q", answers)
	}
}

type choosingBoard struct {
	fixedBoard
	answers *[]string
}

func (b choosingBoard) Actions() []Action {
	heard := func(said string) tea.Cmd {
		*b.answers = append(*b.answers, said)
		return nil
	}
	return []Action{{Keys: []string{"f"}, Run: func(m *Model) tea.Cmd {
		m.Ask(Question{
			Listing: []Line{{C("#13 conflicts with main", "")}}, Text: "fix #13:", Typed: true, Answer: heard,
			Choices: []Choice{{Key: "n", Label: "resolve in nvim"}, {Key: "c", Label: "hand to claude"}},
			Cancel:  func() tea.Cmd { return heard("canceled") },
		})
		return nil
	}}}
}

func TestAQuestionWithChoicesAnswersOnTheKeyNamingOneAndNothingElse(t *testing.T) {
	var answers []string
	frame := Frame{Columns: []Column{{Title: ""}}, Groups: []Group{{Key: "g", Rows: []Row{{Key: "row", Cells: []Cell{C("row", "")}}}}}}
	m := NewModel(choosingBoard{fixedBoard{frame}, &answers}, gotermstyle.NewPalette(false))
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 12})
	m.Update(typedKey("f"))
	if screen := m.screen(); !strings.Contains(screen, "#13 conflicts with main\nfix #13:\n  n  resolve in nvim\n  c  hand to claude\nn c chooses  esc cancels") {
		t.Errorf("the menu should draw its listing, its text, a choice a line, then the keys:\n%s", screen)
	}
	for _, key := range []tea.KeyPressMsg{enterKey, typedKey("x"), typedKey("q"), typedKey("c")} {
		m.Update(key)
	}
	m.Update(typedKey("f"))
	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if strings.Join(answers, ",") != "c,canceled" {
		t.Errorf("answers %q, want the choice's key alone, then the cancel", answers)
	}
}

func TestACursorBoardHearsEachKeyTheCursorLandsOnOnce(t *testing.T) {
	frame := Frame{Columns: []Column{{Title: ""}}, Groups: []Group{{Key: "g", Rows: []Row{
		{Key: "one", Cells: []Cell{C("one", "")}}, {Key: "two", Cells: []Cell{C("two", "")}},
	}}}}
	var heard []string
	m := NewModel(followingBoard{fixedBoard{frame}, &heard}, gotermstyle.NewPalette(false))
	m.Update(refreshedMsg{})
	m.Update(downKey)
	m.Update(refreshedMsg{})
	if !m.MoveCursorTo("one") || m.MoveCursorTo("three") {
		t.Error("MoveCursorTo should move to a key that shows and refuse one that does not")
	}
	m.Update(refreshedMsg{})
	if want := "one,two,one"; strings.Join(heard, ",") != want {
		t.Errorf("heard %v, want %s", heard, want)
	}
}

// workingBoard has one command under way from w until a workDone says it ended.
type workingBoard struct {
	fixedBoard
	underWay *string
}

type workDone string

func (b workingBoard) Actions() []Action {
	return []Action{{Keys: []string{"w"}, Run: func(*Model) tea.Cmd {
		*b.underWay = "merging #12"
		return func() tea.Msg { return workDone("merged #12") }
	}}}
}

func (b workingBoard) UnderWay() string { return *b.underWay }

func (b workingBoard) Receive(m *Model, msg tea.Msg) tea.Cmd {
	if done, ok := msg.(workDone); ok {
		*b.underWay = ""
		m.Say(string(done))
	}
	return nil
}

func TestABusyBoardsWorkSpinsOnTheFooterThroughAKeyAndItsTabHearsTheEndWhileHidden(t *testing.T) {
	underWay := ""
	working := workingBoard{fixedBoard{Frame{Columns: []Column{{Title: "NAME"}}}}, &underWay}
	tabs, err := NewTabs([]Tab{{Name: "working", Board: working}, {Name: "still", Board: fixedBoard{}}}, gotermstyle.NewPalette(false), "")
	if err != nil {
		t.Fatal(err)
	}
	tabs.Update(tea.WindowSizeMsg{Width: 80, Height: 10})
	shown := tabs.models[0]
	shown.reveal(time.Now())
	ended := press(tabs, typedKey("w"))
	press(tabs, downKey)
	if got := tabs.View().Content; !strings.Contains(got, spinner[0]+" merging #12") {
		t.Errorf("the work under way should show after a spinner through a key:\n%s", got)
	}
	tabs.Update(beatMsg{model: shown, clock: shown.beatClock, beat: spinBeat})
	if got := tabs.View().Content; !strings.Contains(got, spinner[1]+" merging #12") {
		t.Errorf("a beat should turn the spinner:\n%s", got)
	}

	press(tabs, tabKey)
	for _, msg := range ended().(tea.BatchMsg) {
		if msg != nil {
			tabs.Update(msg())
		}
	}
	press(tabs, tabKey)
	if got := tabs.View().Content; strings.Contains(got, "merging") || !strings.Contains(got, "merged #12") {
		t.Errorf("a hidden tab should hear its command end, and say so on its return:\n%s", got)
	}
}

func TestAPanelLineWrapsAtSpacesKeepingEachCellsColor(t *testing.T) {
	line := Line{C("green words here ", Green), C("red words", Red), C(" longerthanthepanel", "")}
	pieces := wrapWords(line, 11)
	var joined []string
	for _, piece := range pieces {
		if piece.width() > 11 {
			t.Errorf("%q is wider than the panel", piece.Text())
		}
		joined = append(joined, piece.Text())
	}
	if got := strings.Join(joined, ""); strings.ReplaceAll(got, " ", "") != strings.ReplaceAll(line.Text(), " ", "") {
		t.Errorf("wrapping should keep every word in order, got %q", joined)
	}
	if pieces[0].Text() != "green words" {
		t.Errorf("a word ending on the panel's last column should stay on its line, with no space past it: %q", joined)
	}
	pieces = wrapWords(line[:2], 12)
	if last := pieces[len(pieces)-1]; last[len(last)-1].Code != Red {
		t.Errorf("the last word should keep its cell's color: %+v", last)
	}
	pieces = wrapWords(Line{C("one\n\ntwo", Green)}, 40)
	if len(pieces) != 3 || pieces[0].Text() != "one" || pieces[1].Text() != "" || pieces[2][0].Code != Green {
		t.Errorf("a line break should start a new line, a blank one kept, with no break left in the text: %+v", pieces)
	}
}

func TestASpanGroupDrawsItsSpanWholeWithItsCellsAndBesideOnTheLineBelow(t *testing.T) {
	title := strings.Repeat("title ", 10) + "end"
	frame := Frame{
		Columns: []Column{{Title: "", Min: 28}, {Title: "DONE", Right: true}, {Title: "BAR"}},
		Groups: []Group{{Key: "tier", Title: Line{C("high", Bold)}, Cells: []Cell{C("9/9", "")}, Groups: []Group{{
			Key: "one", Title: Line{C("1544", Cyan)}, Span: Line{C(title, Bold)}, Beside: Items("", "alpha", "beta", "gamma", "delta"),
			Cells: []Cell{C("5/7", "")}, WrapLast: Line{C("▰▰▱", Green)},
			Document: func(width int) []Line { return []Line{{C("read at "+strconv.Itoa(width), "")}} },
		}}}},
	}
	lines := strings.Split(Once(fixedBoard{frame}, gotermstyle.NewPalette(false), 70, 12), "\n")
	want := []string{
		"     1544  " + strings.TrimSpace(strings.Repeat("title ", 10)),
		"           end",
		"           alpha, beta, +2     5/7  ▰▰▱",
		"           read at 59",
	}
	if got := lines[2:6]; strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got %q, want %q", got, want)
	}
	if done, cells := strings.Index(lines[0], "DONE")+len("DONE"), strings.Index(want[2], "5/7")+len("5/7"); done != cells {
		t.Errorf("the cells should stay on the shared columns: %q over %q", lines[0], want[2])
	}
}

func TestAFoldedSpanGroupDrawsItsSummaryPastItsSpanAndAnOpenOneDrawsNone(t *testing.T) {
	record := func(key string, folded bool) Group {
		return Group{
			Key: key, Title: Line{C(key, Cyan)}, Span: Line{C("a title that wraps", Bold)},
			Summary: Line{C("design · retro", "")}, Folded: folded,
			Rows: []Row{{Key: key + "-row", Cells: []Cell{C("row", "")}}},
		}
	}
	frame := Frame{Columns: []Column{{Title: "NAME"}}, Groups: []Group{record("4281", true), record("1931", false)}}
	lines := strings.Split(Once(fixedBoard{frame}, gotermstyle.NewPalette(false), 30, 12), "\n")
	want := []string{
		" ▸ 4281  a title that wraps",
		"         design · retro",
		" ▾ 1931  a title that wraps",
	}
	if got := lines[:3]; strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestBracketsJumpGroupsAtTheCursorsDepthOrShallower(t *testing.T) {
	heading := func(key string, groups ...Group) Group {
		return Group{Key: key, Title: Line{C(key, "")}, Groups: groups}
	}
	inner := heading("a1")
	inner.Rows = []Row{{Key: "row", Cells: []Cell{C("row", "")}}}
	frame := Frame{StartAt: "row", Columns: []Column{{Title: "NAME"}}, Groups: []Group{heading("a", inner, heading("a2")), heading("b")}}
	m := NewModel(fixedBoard{frame}, gotermstyle.NewPalette(false))
	m.Update(tea.WindowSizeMsg{Width: 60, Height: 20})
	for _, step := range []struct {
		key  rune
		want string
	}{{'[', "a1"}, {']', "a2"}, {']', "b"}, {'[', "a"}, {']', "b"}, {']', "b"}} {
		m.Update(tea.KeyPressMsg{Code: step.key, Text: string(step.key)})
		if m.Cursor() != step.want {
			t.Fatalf("%c should land on %q, not %q", step.key, step.want, m.Cursor())
		}
	}
}

func TestTheHalfScreenKeysReadOpenTextOtherwiseMoveTheRows(t *testing.T) {
	var rows []Row
	var detail []Cell
	for i := range 40 {
		rows = append(rows, Row{Key: "r" + strconv.Itoa(i), Cells: []Cell{C("row "+strconv.Itoa(i), "")}})
		detail = append(detail, C("line "+strconv.Itoa(i), ""))
	}
	rows[0].Detail = detail
	frame := Frame{StartAt: "r0", Columns: []Column{{Title: "NAME"}}, Groups: []Group{{Key: "g", Title: Line{C("g", "")}, Rows: rows}}}
	m := NewModel(fixedBoard{frame}, gotermstyle.NewPalette(false))
	m.Update(tea.WindowSizeMsg{Width: 60, Height: 20})

	m.Update(tea.KeyPressMsg{Code: 'J', Text: "J"})
	if m.top != 0 {
		t.Errorf("J should do nothing with no text open, but the screen moved to line %d", m.top)
	}
	m.Update(enterKey)
	top := m.top
	m.Update(tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl})
	if m.Cursor() != "r0" || m.top <= top {
		t.Errorf("ctrl+d should read down the open text, leaving the cursor: cursor %q, top %d", m.Cursor(), m.top)
	}
	top = m.top
	m.Update(tea.KeyPressMsg{Code: 'J', Text: "J"})
	if m.top != top+1 {
		t.Errorf("J should scroll the open text one line, from %d to %d", top, m.top)
	}
	m.Update(enterKey)
	m.Update(tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl})
	if m.Cursor() == "r0" {
		t.Error("ctrl+d should move the rows with no text open")
	}
}

func TestAGroupDrawsItsLinesAboveAndBelowItsHeaderAndARuleAfterIt(t *testing.T) {
	frame := Frame{Columns: []Column{{Title: ""}, {Title: "N"}}, Groups: []Group{
		{Key: "a", Title: Line{C("first", "")}, Cells: []Cell{C("1", "")}, Overline: RuleDouble, Underline: RuleThin, Rule: true, BlankAboveRule: true},
		{Key: "b", Title: Line{C("second", "")}, Cells: []Cell{C("2", "")}},
	}}
	m := NewModel(fixedBoard{frame}, gotermstyle.NewPalette(false))
	lines := strings.Split(m.screen(), "\n")
	at := slices.IndexFunc(lines, func(l string) bool { return strings.Contains(l, "first") })
	if at < 1 || at+3 >= len(lines) {
		t.Fatalf("the header sits where no lines can surround it:\n%s", m.screen())
	}
	if !strings.HasPrefix(lines[at-1], "══") || !strings.HasPrefix(lines[at+1], "──") || strings.TrimSpace(lines[at+2]) != "" || !strings.HasPrefix(lines[at+3], "──") {
		t.Errorf("want a double line above, a thin line under, then a blank line and a rule after:\n%s", m.screen())
	}
}

func TestAChevronDrawsOnlyOnWhatOpensAndLeavesABulletItsCell(t *testing.T) {
	more := []Cell{C("more text", "")}
	bullet := C("●", "")
	frame := Frame{StartAt: "empty", Columns: []Column{{Title: ""}, {Title: "STATE"}}, Groups: []Group{
		{Key: "empty", Title: Line{C("EMPTY", "")}, Detail: more},
		{Key: "full", Title: Line{C("FULL", "")}, Rows: []Row{
			{Key: "opens", Symbol: bullet, Cells: []Cell{C("opens", ""), C("x", "")}, Detail: more},
			{Key: "plain", Symbol: bullet, Cells: []Cell{C("plain", ""), C("x", "")}},
			{Key: "marked", Symbol: bullet, Marked: true, Cells: []Cell{C("marked", ""), C("x", "")}, Detail: more},
			{Key: "span", Span: Line{C("span", "")}, Detail: more},
		}},
	}}
	m := NewModel(fixedBoard{frame}, gotermstyle.NewPalette(false))
	m.Update(tea.WindowSizeMsg{Width: 60, Height: 14})
	screen := m.screen()
	for _, want := range []string{"  EMPTY", " ▾ FULL", "  ▸ ● opens", "    ● plain", " ◆▸ ● marked", "  ▸ span"} {
		if !strings.Contains(screen, want) {
			t.Errorf("no %q in:\n%s", want, screen)
		}
	}
	lines := strings.Split(screen, "\n")
	columnsOf := func(name string) [2]int {
		at := slices.IndexFunc(lines, func(l string) bool { return strings.Contains(l, name) })
		before, _, _ := strings.Cut(lines[at], "●")
		state, _, _ := strings.Cut(lines[at], " x")
		return [2]int{ansi.StringWidth(before), ansi.StringWidth(state)}
	}
	if opens, plain, marked := columnsOf("opens"), columnsOf("plain"), columnsOf("marked"); opens != plain || marked != plain {
		t.Errorf("a chevron or a mark moved a column: %v %v %v:\n%s", opens, plain, marked, screen)
	}

	m.Update(spaceKey)
	if got := m.screen(); got != screen {
		t.Errorf("space on a group holding nothing should change nothing:\n%s", got)
	}
	m.Update(downKey)
	m.Update(downKey)
	m.Update(spaceKey)
	if got := m.screen(); !strings.Contains(got, "▾ ● opens") || !strings.Contains(got, "more text") {
		t.Errorf("space should open the row in place:\n%s", got)
	}
	m.setFilter("opens")
	if got := m.screen(); !strings.Contains(got, "  FULL") {
		t.Errorf("a group a filter holds open cannot fold, so it draws no mark:\n%s", got)
	}
}

func TestASymbolWidthStartsEveryRowsTextInOneColumnAndASpanRowDrawsItsSymbol(t *testing.T) {
	frame := Frame{SymbolWidth: 1, Columns: []Column{{Title: ""}, {Title: "STATE"}}, Groups: []Group{
		{Key: "g", Title: Line{C("G", "")}, Rows: []Row{
			{Key: "failed", Symbol: C("✗", Red), Cells: []Cell{C("failed", ""), C("x", "")}},
			{Key: "plain", Cells: []Cell{C("plain", ""), C("x", "")}},
			{Key: "pending", Symbol: C("…", Yellow), Span: Line{C("pending", "")}},
			{Key: "spanned", Span: Line{C("spanned", "")}},
		}},
	}}
	m := NewModel(fixedBoard{frame}, gotermstyle.NewPalette(false))
	m.Update(tea.WindowSizeMsg{Width: 60, Height: 10})
	screen := m.screen()
	lines := strings.Split(screen, "\n")
	startOf := func(name string) int {
		line := lines[slices.IndexFunc(lines, func(l string) bool { return strings.Contains(l, name) })]
		before, _, _ := strings.Cut(line, name)
		return ansi.StringWidth(before)
	}
	if !strings.Contains(screen, "… pending") {
		t.Errorf("a Span row should draw its Symbol:\n%s", screen)
	}
	for _, name := range []string{"plain", "pending", "spanned"} {
		if startOf(name) != startOf("failed") {
			t.Errorf("%s started apart from a row with a Symbol:\n%s", name, screen)
		}
	}
}

func TestAParagraphRowWrapsBesideItsBarBetweenBlanksItsNeighborShares(t *testing.T) {
	long := strings.Repeat("word ", 20)
	frame := Frame{Columns: []Column{{Title: ""}, {Title: "WHAT"}}, Groups: []Group{
		{Key: "g", Title: Line{C("G", "")}, Rows: []Row{
			{Key: "call", Cells: []Cell{C("call", ""), C("x", "")}, Detail: []Cell{C("input", "")}},
			{Key: "first", Paragraph: Line{C(long, "")}, Bar: C("┃", Green)},
			{Key: "second", Paragraph: Line{C("short", "")}, Bar: C("┃", Green)},
			{Key: "after", Cells: []Cell{C("after", ""), C("y", "")}},
		}},
	}}
	m := NewModel(fixedBoard{frame}, gotermstyle.NewPalette(false))
	m.Update(tea.WindowSizeMsg{Width: 50, Height: 20})
	screen := m.screen()
	lines := strings.Split(screen, "\n")
	at := func(text string) int {
		return slices.IndexFunc(lines, func(l string) bool { return strings.Contains(l, text) })
	}
	call, first, second, after := at("▸ call"), at("┃ word"), at("┃ short"), at("after")
	columnOf := func(line, glyph string) int {
		before, _, _ := strings.Cut(line, glyph)
		return ansi.StringWidth(before)
	}
	if columnOf(lines[first], "┃") != columnOf(lines[call], "▸") {
		t.Errorf("the bar should sit in the chevron's column:\n%s", screen)
	}
	barred := 0
	for _, line := range lines[first:second] {
		if strings.Contains(line, "┃ word") {
			barred++
		}
	}
	if barred < 2 {
		t.Errorf("a paragraph wider than the table should wrap beside its bar:\n%s", screen)
	}
	for _, blank := range []int{first - 1, second - 1, after - 1} {
		if strings.TrimSpace(lines[blank]) != "" {
			t.Errorf("line %d should be blank:\n%s", blank, screen)
		}
	}
	if strings.TrimSpace(lines[second-2]) == "" {
		t.Errorf("two paragraphs in a row should share one blank:\n%s", screen)
	}
	m.Update(downKey)
	if m.cursor != "first" {
		t.Errorf("down from the call should land on the paragraph past the blank, not %q", m.cursor)
	}
}

func TestAnOpenRowAndItsGroupsHoldTheTopWhileItsTextScrollsUnderThem(t *testing.T) {
	text := func(name string) Document {
		return func(int) []Line {
			lines := make([]Line, 0, 30)
			for i := range 30 {
				lines = append(lines, Line{C(name+" line "+strconv.Itoa(i), "")})
			}
			return lines
		}
	}
	row := func(key, words string) Row {
		return Row{Key: key, Cells: []Cell{C(words, "")}, Document: text(words), StartsOpen: true}
	}
	frame := Frame{StartAt: "one", Columns: []Column{{Title: ""}}, Groups: []Group{{
		Key: "outer", Title: Line{C("OUTER", "")},
		Groups: []Group{{Key: "inner", Title: Line{C("INNER", "")}, Rows: []Row{row("one", "first"), row("two", "second")}}},
	}}}
	m := NewModel(fixedBoard{frame}, gotermstyle.NewPalette(false))
	m.Update(tea.WindowSizeMsg{Width: 60, Height: 20})
	top := func(lines int) []string { return strings.Split(m.screen(), "\n")[:lines] }

	m.Update(tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl})
	got := top(4)
	if !strings.Contains(got[0], "OUTER") || !strings.Contains(got[1], "INNER") || !strings.Contains(got[2], "▌ ") || !strings.Contains(got[2], "first") {
		t.Errorf("the groups and the cursor's row should hold the top:\n%s", strings.Join(got, "\n"))
	}
	if !strings.Contains(got[3], "first line 9") {
		t.Errorf("the band should cover lines rather than push them down, so line 9 shows under it:\n%s", strings.Join(got, "\n"))
	}

	m.ScrollBy(22)
	if got := top(3); !strings.Contains(got[2], "second") || strings.Contains(got[2], "▌") {
		t.Errorf("the next row's text under the band should put that row in its place:\n%s", strings.Join(got, "\n"))
	}

	m.Update(tea.WindowSizeMsg{Width: 60, Height: 8})
	m.ScrollBy(9)
	if got := top(2); !strings.Contains(got[0], "INNER") || !strings.Contains(got[1], "second") {
		t.Errorf("a short screen should drop the outermost line first:\n%s", strings.Join(got, "\n"))
	}

	m.Update(downKey)
	if got := top(3); !strings.Contains(got[2], "▌ ") || !strings.Contains(got[2], "second") {
		t.Errorf("a cursor moved under the band should bring its row out below it:\n%s", m.screen())
	}
}

// movingBoard counts what each beat of its strip draws.
type movingBoard struct{ frames, documents, beats int }

func (b *movingBoard) Sources() []Refresher     { return nil }
func (b *movingBoard) Groupings() []string      { return nil }
func (b *movingBoard) MoveEvery() time.Duration { return 100 * time.Millisecond }
func (b *movingBoard) StripAt(time.Time) []Line {
	b.beats++
	return []Line{{C("beat "+strconv.Itoa(b.beats), "")}}
}

func (b *movingBoard) Frame(time.Time, string) Frame {
	b.frames++
	document := func(int) []Line {
		b.documents++
		return []Line{{C("text", "")}}
	}
	return Frame{Columns: []Column{{Title: "NAME"}}, Groups: []Group{{Key: "g", Rows: []Row{
		{Key: "r", Cells: []Cell{C("row", "")}, Document: document, StartsOpen: true},
	}}}}
}

func TestAMovingStripRedrawsAloneAndOnlyWhileItsTabShows(t *testing.T) {
	moving := &movingBoard{}
	still := fixedBoard{Frame{Columns: []Column{{Title: "NAME"}}}}
	tabs, err := NewTabs([]Tab{{Name: "moving", Board: moving}, {Name: "still", Board: still}}, gotermstyle.NewPalette(false), "")
	if err != nil {
		t.Fatal(err)
	}
	tabs.Update(tea.WindowSizeMsg{Width: 80, Height: 20})
	shown := tabs.models[0]
	if shown.reveal(time.Now()) == nil {
		t.Fatal("a moving board's tab should start its strip's clock when it shows")
	}
	tabs.View()
	frames, documents := moving.frames, moving.documents
	beat := beatMsg{model: shown, clock: shown.beatClock, beat: stripBeat, at: time.Now()}
	if _, next := tabs.Update(beat); next == nil {
		t.Error("a beat should wait out the next")
	}
	if got := tabs.View().Content; !strings.Contains(got, "beat "+strconv.Itoa(moving.beats)) {
		t.Errorf("a beat should redraw the strip:\n%s", got)
	}
	if moving.frames != frames || moving.documents != documents {
		t.Errorf("a beat built %d frames and drew the table's text %d times", moving.frames-frames, moving.documents-documents)
	}

	press(tabs, tabKey)
	beats := moving.beats
	tabs.Update(beat)
	tabs.Update(beatMsg{model: shown, clock: shown.beatClock, beat: stripBeat, at: time.Now()})
	tabs.View()
	if moving.beats != beats || shown.waiting[stripBeat] {
		t.Errorf("a hidden tab's strip moved %d times", moving.beats-beats)
	}
}

func TestThePanelGrowsToAReadingWidthWhereAFrameHasTextForItAndTheCursorStartsPastABareHeader(t *testing.T) {
	frame := func(detail []Cell) Frame {
		return Frame{Columns: []Column{{Title: ""}}, Groups: []Group{{Key: "top", Title: Line{C("TOP", "")}, Groups: []Group{
			{Key: "first", Title: Line{C("first", "")}, Detail: detail, Folded: true, Rows: []Row{{Key: "r", Cells: []Cell{C("r", "")}}}},
		}}}}
	}
	m := NewModel(fixedBoard{frame([]Cell{C("what it says", "")})}, gotermstyle.NewPalette(false))
	if m.Cursor() != "first" {
		t.Errorf("the cursor should start past a header with nothing to say, on %q", m.Cursor())
	}
	for _, size := range []struct{ width, panel int }{{188, 56}, {240, 72}, {334, 100}, {378, 100}} {
		m.Update(tea.WindowSizeMsg{Width: size.width, Height: 20})
		if got := m.panelWidth(); got != size.panel {
			t.Errorf("at %d columns the panel is %d wide, want %d", size.width, got, size.panel)
		}
	}
	m.Update(upKey)
	if got := m.panelWidth(); got != 100 {
		t.Errorf("the panel should stay put on a line with nothing to say, so the table does not jump: %d", got)
	}

	silent := NewModel(fixedBoard{frame(nil)}, gotermstyle.NewPalette(false))
	silent.Update(tea.WindowSizeMsg{Width: 378, Height: 20})
	if got := silent.screen(); strings.Contains(got, "│") || strings.Contains(got, "p panel") {
		t.Errorf("a frame with nothing for the panel should give the table its width:\n%s", got)
	}

	panelless := NewModel(noSidePanelBoard{fixedBoard{frame([]Cell{C("what it says", "")})}}, gotermstyle.NewPalette(false))
	panelless.Update(tea.WindowSizeMsg{Width: 378, Height: 20})
	if got := panelless.screen(); panelless.panelWidth() != 0 || strings.Contains(got, "p panel") {
		t.Errorf("a Look with NoSidePanel should give the table its width and leave p unbound:\n%s", got)
	}
}

type noSidePanelBoard struct{ fixedBoard }

func (noSidePanelBoard) Look(int) Look { return Look{NoSidePanel: true} }
