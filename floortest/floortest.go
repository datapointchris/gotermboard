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
// It presses no other key and runs none of the board's commands. board is ready to draw: sized
// by a tea.WindowSizeMsg, with what its Init reads delivered. enter acts on the cursor's starting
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
	if quits(cmd) {
		return nil, fmt.Errorf("%s quit the program", key)
	}
	return f.screen(), nil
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

func (f *floor) quit() error {
	_, cmd := f.board.Update(typed('q'))
	if !quits(cmd) {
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

var (
	quitCode = codeOf(tea.Quit)
	// listCodes is the code of the closure tea.Batch builds and the one tea.Sequence builds. Every
	// batch shares its closure's code, and so does every sequence.
	listCodes = []uintptr{codeOf(tea.Batch(tea.Quit, tea.Quit)), codeOf(tea.Sequence(tea.Quit, tea.Quit))}
)

func codeOf(cmd tea.Cmd) uintptr { return reflect.ValueOf(cmd).Pointer() }

// quits says cmd ends the program: it is tea.Quit, or a batch or a sequence holding it. It calls
// only the closures tea.Batch and tea.Sequence build, which hand back their commands and run
// none, so no command of the board's runs.
func quits(cmd tea.Cmd) bool {
	if cmd == nil {
		return false
	}
	code := codeOf(cmd)
	if code == quitCode {
		return true
	}
	if !slices.Contains(listCodes, code) {
		return false
	}
	cmds := reflect.ValueOf(cmd())
	if cmds.Kind() != reflect.Slice {
		return false
	}
	for i := range cmds.Len() {
		if inner, ok := cmds.Index(i).Interface().(tea.Cmd); ok && quits(inner) {
			return true
		}
	}
	return false
}
