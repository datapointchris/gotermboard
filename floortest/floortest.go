// Package floortest checks that a Bubble Tea program keeps the keys every board shares: tab
// cycles the views, / filters the list, ? lists the keys, enter opens and esc backs out, and q
// quits. A program's test calls Check on its own model, as a file system's test calls
// testing/fstest.TestFS, so a key of the program's own that shadows one of these fails there.
package floortest

import (
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// Has says what the board holds for tab and / to act on. A tea.Model cannot say whether it has
// views or a list. Without Has, a tab that does nothing would pass as a board with one view.
type Has struct {
	// Views is a board of two or more views, which tab cycles.
	Views bool
	// List is a board whose first view shows rows, which / filters.
	List bool
}

// unmatched is what the check types after /. No row holds it and no board binds its keys, so a
// prompt that opened echoes it and hides every row, and a / that opened none runs nothing.
const unmatched = "‽⁂‽"

// Check presses the floor's keys on board, reading its screen after each, and fails t at the
// first that does not do its part:
//
//   - ? shows an overlay naming q among the keys, and esc closes it.
//   - enter changes the screen. esc then puts back the screen before enter, or leaves it as
//     enter left it.
//   - / opens a prompt where Has.List is set: what is typed shows and hides rows, and esc clears
//     it, once or twice.
//   - q quits.
//   - tab shows another view where Has.Views is set.
//
// No key but q may quit. tab goes last, so every other key acts on the board's opening view.
// It presses no other key. Check runs a key's commands as the event loop runs them, and hands
// each message back to the board before it reads the screen, so a reader that opens once its read
// answers passes. A command still running after wait is abandoned, as a clock's tea.Tick is. So
// a floor key whose command writes writes in the test. board is ready to draw: sized by a
// tea.WindowSizeMsg, with what its Init reads delivered. enter acts on the cursor's starting
// line, so the board starts the cursor where enter opens or folds.
func Check(t testing.TB, board tea.Model, has Has) {
	t.Helper()
	if err := check(board, has); err != nil {
		t.Error(err)
	}
}

func check(board tea.Model, has Has) error {
	f := &floor{board: board}
	if f.screen().text() == 0 {
		return errors.New("the board draws nothing: size it with a tea.WindowSizeMsg and deliver its Init's reads first")
	}
	steps := []func() error{f.keysOverlay, f.enterThenEsc}
	if has.List {
		steps = append(steps, f.filter)
	}
	steps = append(steps, f.quit)
	if has.Views {
		steps = append(steps, f.nextView)
	}
	for _, step := range steps {
		if err := step(); err != nil {
			return err
		}
	}
	return nil
}

var (
	tabKey   = tea.KeyPressMsg{Code: tea.KeyTab}
	enterKey = tea.KeyPressMsg{Code: tea.KeyEnter}
	escKey   = tea.KeyPressMsg{Code: tea.KeyEscape}
)

func typed(r rune) tea.KeyPressMsg { return tea.KeyPressMsg{Code: r, Text: string(r)} }

// floor is the board as the keys leave it. Update may hand back a new model, as a value receiver
// does, so the next key goes to the returned one.
type floor struct{ board tea.Model }

func (f *floor) press(key tea.KeyPressMsg) (screen, error) {
	board, cmd := f.board.Update(key)
	f.board = board
	if f.deliver(cmd) {
		return nil, fmt.Errorf("%s quit the program", key)
	}
	return f.screen(), nil
}

const (
	// wait is how long the check waits on one of the board's commands. A read over a test's
	// fixtures answers well inside it, and a tea.Tick driving a clock or a spinner does not.
	wait = 200 * time.Millisecond
	// most caps the messages that go back to the board after one key. Without it, an Update that
	// returns the command that sent its message would loop for ever.
	most = 64
)

// deliver runs cmd as the event loop does. Each message it answers goes to the board, and then
// deliver runs what Update returned for it. It reports whether a message quit.
func (f *floor) deliver(cmd tea.Cmd) bool {
	left := most
	return f.run([]tea.Cmd{cmd}, &left)
}

// run runs cmds at once, as a tea.BatchMsg's are run, and hands on what each answers.
func (f *floor) run(cmds []tea.Cmd, left *int) bool {
	for _, msg := range answers(cmds) {
		if f.receive(msg, left) {
			return true
		}
	}
	return false
}

// receive unpacks a batch or a sequence, and hands any other message to the board.
func (f *floor) receive(msg tea.Msg, left *int) bool {
	switch msg := msg.(type) {
	case nil:
		return false
	case tea.QuitMsg:
		return true
	case tea.BatchMsg:
		return f.run(msg, left)
	}
	if cmds, ok := sequence(msg); ok {
		for _, cmd := range cmds {
			if f.run([]tea.Cmd{cmd}, left) {
				return true
			}
		}
		return false
	}
	if *left == 0 {
		return false
	}
	*left--
	board, cmd := f.board.Update(msg)
	f.board = board
	return f.run([]tea.Cmd{cmd}, left)
}

var cmdType = reflect.TypeFor[tea.Cmd]()

// sequence reads the message tea.Sequence's command answers. Its type is unexported, so the check
// knows it as a slice of commands that is no tea.BatchMsg.
func sequence(msg tea.Msg) ([]tea.Cmd, bool) {
	v := reflect.ValueOf(msg)
	if v.Kind() != reflect.Slice || v.Type().Elem() != cmdType {
		return nil, false
	}
	cmds := make([]tea.Cmd, v.Len())
	for i := range cmds {
		cmds[i], _ = v.Index(i).Interface().(tea.Cmd)
	}
	return cmds, true
}

// answers calls each command at once and returns, in cmds' order, what each answered before
// wait ran out. A command still running then keeps its goroutine until it returns.
func answers(cmds []tea.Cmd) []tea.Msg {
	type answer struct {
		i   int
		msg tea.Msg
	}
	cmds = slices.DeleteFunc(slices.Clone(cmds), func(cmd tea.Cmd) bool { return cmd == nil })
	answered := make(chan answer, len(cmds))
	for i, cmd := range cmds {
		go func() { answered <- answer{i, cmd()} }()
	}
	msgs := make([]tea.Msg, len(cmds))
	deadline := time.After(wait)
	for range cmds {
		select {
		case a := <-answered:
			msgs[a.i] = a.msg
		case <-deadline:
			return msgs
		}
	}
	return msgs
}

func (f *floor) keysOverlay() error {
	before := f.screen()
	overlay, err := f.press(typed('?'))
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(overlay.since(before), namesQuit) {
		return fmt.Errorf("? showed no overlay naming q among the keys:\n%s", overlay)
	}
	closed, err := f.press(escKey)
	if err != nil {
		return err
	}
	if closed.same(overlay) {
		return fmt.Errorf("esc left the ? overlay open:\n%s", closed)
	}
	return nil
}

func (f *floor) enterThenEsc() error {
	before := f.screen()
	opened, err := f.press(enterKey)
	if err != nil {
		return err
	}
	if opened.same(before) {
		return fmt.Errorf("enter changed nothing on the cursor's starting line:\n%s", before)
	}
	back, err := f.press(escKey)
	if err != nil {
		return err
	}
	if !back.same(before) && !back.same(opened) {
		return fmt.Errorf("esc after enter neither put back the screen before enter nor left it as enter did:\n%s", back)
	}
	return nil
}

func (f *floor) filter() error {
	prompt, err := f.press(typed('/'))
	if err != nil {
		return err
	}
	narrowed := prompt
	for _, r := range unmatched {
		if narrowed, err = f.press(typed(r)); err != nil {
			return err
		}
	}
	if !narrowed.shows(unmatched) {
		return fmt.Errorf("/ opened no prompt: %q typed after it shows nowhere:\n%s", unmatched, narrowed)
	}
	if narrowed.text()-utf8.RuneCountInString(unmatched) >= prompt.text() {
		return fmt.Errorf("/ hid no row on %q, which no row holds:\n%s", unmatched, narrowed)
	}
	for range 2 {
		cleared, err := f.press(escKey)
		if err != nil {
			return err
		}
		if !cleared.shows(unmatched) {
			return nil
		}
	}
	return fmt.Errorf("esc twice left the filter %q standing:\n%s", unmatched, f.screen())
}

func (f *floor) nextView() error {
	before := f.screen()
	next, err := f.press(tabKey)
	if err != nil {
		return err
	}
	if next.same(before) {
		return fmt.Errorf("tab showed no other view:\n%s", before)
	}
	return nil
}

// quit runs q's commands on a copy of the floor, so tab still acts on the board as q found it.
func (f *floor) quit() error {
	board, cmd := f.board.Update(typed('q'))
	if !(&floor{board: board}).deliver(cmd) {
		return fmt.Errorf("q did not quit:\n%s", f.screen())
	}
	return nil
}

// screen is the board's lines as they read, colors and trailing spaces taken off.
type screen []string

func (f *floor) screen() screen {
	lines := strings.Split(ansi.Strip(f.board.View().Content), "\n")
	for i, line := range lines {
		lines[i] = strings.TrimRight(line, " ")
	}
	return lines
}

func (s screen) String() string { return strings.Join(s, "\n") }

func (s screen) shows(text string) bool { return strings.Contains(s.String(), text) }

// text is how many characters the screen shows, spaces left out, as compared reads them. A side
// panel's border keeps each line of a hidden row, so the check counts characters, not lines.
func (s screen) text() int {
	n := 0
	for _, line := range s.compared() {
		n += utf8.RuneCountInString(strings.ReplaceAll(line, " ", ""))
	}
	return n
}

var (
	digitRun = regexp.MustCompile(`[0-9]+`)
	spaceRun = regexp.MustCompile(`\s+`)
)

// compared is each line as two screens are compared. A board drawing its clock moves its numbers
// between two reads of one screen, and their widths move the spaces beside them. So a run of
// digits reads as # and a run of spaces as one, and a key changing only those changed nothing.
func (s screen) compared() []string {
	lines := make([]string, len(s))
	for i, line := range s {
		lines[i] = spaceRun.ReplaceAllString(digitRun.ReplaceAllString(line, "#"), " ")
	}
	return lines
}

func (s screen) same(other screen) bool { return slices.Equal(s.compared(), other.compared()) }

// since is the lines s holds that before does not, which is what a key brought onto the screen.
func (s screen) since(before screen) []string {
	held := before.compared()
	return slices.DeleteFunc(s.compared(), func(line string) bool { return slices.Contains(held, line) })
}

// namesQuit says a line names q as a key, alone or beside others written as q/ctrl+c or q, esc.
func namesQuit(line string) bool {
	return slices.Contains(strings.FieldsFunc(line, func(r rune) bool {
		return unicode.IsSpace(r) || r == '/' || r == ','
	}), "q")
}
