package gotermboard

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/datapointchris/gotermstyle"
)

// fakeProgram runs a model as tea.Program does, on synctest's clock: each command runs on a
// goroutine of its own, and each message it answers goes back to Update.
type fakeProgram struct {
	model tea.Model
	msgs  chan tea.Msg
	done  chan struct{}
}

func newFakeProgram(model tea.Model) *fakeProgram {
	return &fakeProgram{model: model, msgs: make(chan tea.Msg, 64), done: make(chan struct{})}
}

func (p *fakeProgram) run(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	go func() {
		msg := cmd()
		select {
		case p.msgs <- msg:
		case <-p.done:
		}
	}()
}

// stop drops every answer still to come, and lets the clock's last tick fire, so no goroutine
// outlives the bubble.
func (p *fakeProgram) stop() {
	close(p.done)
	time.Sleep(tickEvery)
	synctest.Wait()
}

func (p *fakeProgram) send(msg tea.Msg) {
	_, cmd := p.model.Update(msg)
	p.run(cmd)
}

// next is the next message a command answers before the clock moves, with each batch run.
func (p *fakeProgram) next() (tea.Msg, bool) {
	for {
		synctest.Wait()
		select {
		case msg := <-p.msgs:
			if batch, ok := msg.(tea.BatchMsg); ok {
				for _, cmd := range batch {
					p.run(cmd)
				}
				continue
			}
			if msg != nil {
				return msg, true
			}
		default:
			return nil, false
		}
	}
}

func (p *fakeProgram) settle() {
	for msg, ok := p.next(); ok; msg, ok = p.next() {
		p.send(msg)
	}
}

// wait moves the clock on by d, a tick at a time.
func (p *fakeProgram) wait(d time.Duration) {
	for range int(d / tickEvery) {
		time.Sleep(tickEvery)
		p.settle()
	}
}

// watchedBoard draws what its two sources last read, and counts each source's reads and the
// frames it builds.
type watchedBoard struct {
	sources []*Source[string]
	reads   [2]atomic.Int64
	frames  int
}

func newWatchedBoard(answer *atomic.Value) *watchedBoard {
	b := &watchedBoard{}
	for i, name := range []string{"jobs", "hosts"} {
		b.sources = append(b.sources, NewSource(name, 15*time.Second, func(context.Context) (string, string, error) {
			b.reads[i].Add(1)
			return answer.Load().(string), "", nil
		}))
	}
	return b
}

func (b *watchedBoard) Sources() []Refresher {
	return []Refresher{b.sources[0], b.sources[1]}
}
func (b *watchedBoard) Groupings() []string { return nil }
func (b *watchedBoard) Frame(time.Time, string) Frame {
	b.frames++
	rows := make([]Row, 0, len(b.sources))
	for _, source := range b.sources {
		rows = append(rows, Row{Key: source.name, Cells: []Cell{C(source.name, ""), C(source.Value(), "")}})
	}
	return Frame{Columns: []Column{{Title: "SOURCE"}, {Title: "READ"}}, Groups: []Group{{Rows: rows}}}
}

func (b *watchedBoard) readCounts() [2]int64 { return [2]int64{b.reads[0].Load(), b.reads[1].Load()} }

// fakeWindow answers the window probe as the test sets it, and counts each probe.
type fakeWindow struct {
	shows  atomic.Int64
	probes atomic.Int64
	// readsWhenAsked is how many reads the board had made when the newest probe ran.
	readsWhenAsked atomic.Int64
	board          *watchedBoard
}

func (w *fakeWindow) set(v PaneVisibility) { w.shows.Store(int64(v)) }

func (w *fakeWindow) read() PaneVisibility {
	w.probes.Add(1)
	counts := w.board.readCounts()
	w.readsWhenAsked.Store(counts[0] + counts[1])
	return PaneVisibility(w.shows.Load())
}

func TestABoardProbesBeforeEachDueReadSleepsAfterABlurAndAWindowSwitchAndOnFocusDrawsItsHeldFrameAndReadsEachSourceOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		answer := &atomic.Value{}
		answer.Store("before")
		showing, behind := newWatchedBoard(answer), newWatchedBoard(answer)
		tabs, err := NewTabs([]Tab{{Name: "showing", Board: showing}, {Name: "behind", Board: behind}}, gotermstyle.NewPalette(false), "")
		if err != nil {
			t.Fatal(err)
		}
		window := &fakeWindow{board: showing}
		tabs.active().window.read = window.read
		p := newFakeProgram(tabs)
		defer p.stop()
		tabs.Update(tea.WindowSizeMsg{Width: 60, Height: 10})
		p.run(tea.Batch(tick(), tabs.active().reveal(time.Now())))
		p.settle()
		expect := func(when string, reads [2]int64, probes int64) {
			t.Helper()
			if got := showing.readCounts(); got != reads {
				t.Errorf("%s: the tab showing read %v times, want %v", when, got, reads)
			}
			if got := window.probes.Load(); got != probes {
				t.Errorf("%s: tmux was asked %d times, want %d", when, got, probes)
			}
			if got := behind.readCounts(); got != [2]int64{} {
				t.Errorf("%s: the tab behind read %v times", when, got)
			}
		}
		expect("at start", [2]int64{1, 1}, 0)

		// A probe that fails counts as shown, so the reads it stood before still start.
		window.set(PaneVisibilityUnread)
		p.wait(15 * time.Second)
		expect("once the sources came due", [2]int64{2, 2}, 1)
		if got := window.readsWhenAsked.Load(); got != 2 {
			t.Errorf("tmux should be asked before the due reads start, and was asked after %d reads", got)
		}

		// Another pane in the window took the focus, and a client still shows the window.
		window.set(PaneShown)
		p.send(tea.BlurMsg{})
		p.settle()
		expect("after a blur inside the window", [2]int64{2, 2}, 2)

		// The window switches away. tmux tells only the focused pane, so the next due probe finds it.
		window.set(PaneHidden)
		p.wait(15 * time.Second)
		expect("once the window switched away", [2]int64{2, 2}, 3)
		frames := showing.frames
		p.wait(time.Minute)
		expect("a minute asleep", [2]int64{2, 2}, 7)
		if showing.frames != frames {
			t.Errorf("a sleeping board built %d frames", showing.frames-frames)
		}

		answer.Store("after")
		window.set(PaneShown)
		p.send(tea.FocusMsg{})
		probed, ok := p.next()
		if _, isProbe := probed.(windowProbed); !ok || !isProbe {
			t.Fatalf("focus should ask tmux, and answered %#v", probed)
		}
		p.send(probed)
		if got := tabs.View().Content; !strings.Contains(got, "before") {
			t.Errorf("a board shown again should draw its held frame first:\n%s", got)
		}
		p.settle()
		expect("on focus", [2]int64{3, 3}, 8)
		if got := tabs.View().Content; !strings.Contains(got, "after") {
			t.Errorf("a board shown again should read what is due:\n%s", got)
		}
	})
}

func TestTmuxsAnswerHidesAPaneNoClientShowsOrAnotherPaneZoomedOverIt(t *testing.T) {
	for printed, want := range map[string]PaneVisibility{
		"1 0 0\n": PaneShown,
		"2 1 1\n": PaneShown,
		"0 0 1\n": PaneHidden,
		"1 1 0\n": PaneHidden,
		"":        PaneVisibilityUnread,
		"1 0\n":   PaneVisibilityUnread,
		"one 0 0": PaneVisibilityUnread,
		"1 2 0":   PaneVisibilityUnread,
	} {
		if got := paneVisibilityIn(printed); got != want {
			t.Errorf("tmux printing %q reads as %s, want %s", printed, got, want)
		}
	}
}
