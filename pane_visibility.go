package gotermboard

import (
	"os"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

// PaneVisibility is whether a tmux client shows the pane a program runs in.
type PaneVisibility int

const (
	// PaneVisibilityUnread is a question nobody answered: the program runs outside tmux, TMUX_PANE
	// is unset, or tmux failed, timed out or printed something it never prints.
	PaneVisibilityUnread PaneVisibility = iota
	// PaneShown is a pane in a window an attached client shows, with no other pane zoomed over it.
	PaneShown
	// PaneHidden is a pane whose window no client shows, or one behind another pane zoomed in its
	// window.
	PaneHidden
)

// String is the answer as a log or a strip names it: shown, hidden or unread.
func (v PaneVisibility) String() string {
	switch v {
	case PaneShown:
		return "shown"
	case PaneHidden:
		return "hidden"
	}
	return "unread"
}

// paneShownFormat asks tmux how many clients show the pane's window, whether a pane is zoomed in
// it, and whether this pane is the window's active one, which is the pane a zoom shows.
const paneShownFormat = "#{window_active_clients} #{window_zoomed_flag} #{pane_active}"

// ReadPaneVisibility asks tmux whether a client shows the pane this program runs in, the one
// TMUX_PANE names. It forks tmux once, bounded as every tmux call is. A board reads
// PaneVisibilityUnread as shown, so a tmux that fails never stops a read. A caller whose next step
// costs more than a read, such as a model call, compares the answer with PaneShown instead, so
// unread stops it.
func ReadPaneVisibility() PaneVisibility {
	pane := os.Getenv("TMUX_PANE")
	if !insideTmux() || pane == "" {
		return PaneVisibilityUnread
	}
	out, err := tmux("display-message", "-p", "-t", pane, paneShownFormat)
	if err != nil {
		return PaneVisibilityUnread
	}
	return paneVisibilityIn(string(out))
}

// paneVisibilityIn reads what tmux printed for paneShownFormat.
func paneVisibilityIn(printed string) PaneVisibility {
	fields := strings.Fields(printed)
	if len(fields) != 3 {
		return PaneVisibilityUnread
	}
	clients, err := strconv.Atoi(fields[0])
	zoomed, active := fields[1], fields[2]
	if err != nil || clients < 0 || !tmuxFlag(zoomed) || !tmuxFlag(active) {
		return PaneVisibilityUnread
	}
	if clients == 0 || (zoomed == "1" && active == "0") {
		return PaneHidden
	}
	return PaneShown
}

func tmuxFlag(s string) bool { return s == "0" || s == "1" }

// asleepAsksWithin is the longest a sleeping board waits to ask tmux again. Beside the focused
// pane, a board hears no focus change, so the ask is what wakes it. A source read every few
// minutes would otherwise leave a board shown again with old reads that long.
const asleepAsksWithin = 15 * time.Second

// windowWatch is how a board asks tmux whether it shows. The tabs of a Tabs share one, because
// they draw in one pane.
type windowWatch struct {
	// read asks tmux. It is ReadPaneVisibility outside the tests.
	read func() PaneVisibility
	// asked numbers the probes, so the answer to one that a newer probe overtook is dropped.
	asked int
	// asking says the newest probe has not answered, so a due tick starts no other.
	asking bool
	// askAfter is when a sleeping board asks again.
	askAfter time.Time
	// shared says a Tabs holds the watch for every tab, and asks it on a focus change once itself.
	shared bool
}

func newWindowWatch() *windowWatch { return &windowWatch{read: ReadPaneVisibility} }

// windowProbed is what tmux answered to the probe numbered asked.
type windowProbed struct {
	asked      int
	visibility PaneVisibility
}

func (windowProbed) forShowingTab() {}

// ask starts a probe, and the answer to any probe already out is dropped once it comes.
func (w *windowWatch) ask() tea.Cmd {
	w.asked++
	w.asking = true
	asked, read := w.asked, w.read
	return func() tea.Msg { return windowProbed{asked: asked, visibility: read()} }
}

// askOnFocus asks on a focus change, unless a Tabs holds the watch and asks it for every tab.
func (w *windowWatch) askOnFocus() tea.Cmd {
	if w.shared {
		return nil
	}
	return w.ask()
}

// dropAnswersOut drops the answer to every probe still out, because each was asked before
// something that settles the question.
func (w *windowWatch) dropAnswersOut() {
	w.asked++
	w.asking = false
}

// askWindowWhenDue asks tmux whether it shows the board once a source comes due, so the read
// starts only on the answer. A sleeping board asks once askAfter passes, whether or not a source
// is due, so a read that hangs or a board with no sources never keeps it asleep.
func (m *Model) askWindowWhenDue(now time.Time) tea.Cmd {
	switch {
	case m.window.asking:
		return nil
	case m.hidden:
		if now.Before(m.window.askAfter) {
			return nil
		}
	case !m.anySourceDue(now):
		return nil
	}
	return m.window.ask()
}

// asleepAskEvery is how long a sleeping board waits to ask again: its shortest source interval,
// and never longer than asleepAsksWithin.
func (m *Model) asleepAskEvery() time.Duration {
	every := asleepAsksWithin
	for _, source := range m.board.Sources() {
		every = min(every, source.Status().every)
	}
	return every
}

// wokenBy wakes a board that tmux said was hidden once a key, a paste or the pointer reaches it,
// because only a person at a pane that shows sends those. A probe still out was asked before it,
// so its answer is dropped. The next due probe puts a board that tmux still hides back to sleep.
func (m *Model) wokenBy(msg tea.Msg) tea.Cmd {
	switch msg.(type) {
	case tea.KeyPressMsg, tea.PasteMsg, tea.MouseMsg:
	default:
		return nil
	}
	if !m.hidden {
		return nil
	}
	m.window.dropAnswersOut()
	return m.reveal(time.Now())
}

func (m *Model) anySourceDue(now time.Time) bool {
	for _, source := range m.board.Sources() {
		if source.Status().due(now) {
			return true
		}
	}
	return false
}

// windowProbed acts on what tmux answered. A board that no client shows sleeps, as a hidden tab
// does, and asks again asleepAskEvery later. A board shown again draws its last good reads and
// starts what is due. An unread answer counts as shown, so a tmux that fails never stops a read.
func (m *Model) windowProbed(msg windowProbed, now time.Time) tea.Cmd {
	if msg.asked != m.window.asked {
		return nil
	}
	m.window.asking = false
	if msg.visibility == PaneHidden {
		m.window.askAfter = now.Add(m.asleepAskEvery())
		if !m.hidden {
			m.hide()
		}
		return nil
	}
	if m.hidden {
		return m.reveal(now)
	}
	return m.dueReads(now)
}
