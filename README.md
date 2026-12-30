# gotermboard

A self-refreshing terminal board for Go command-line tools, on Bubble Tea v2.

A program built on it has a tab per view. Each view is one table of folding groups
sharing one set of columns, with a side panel that follows the cursor. Each source
of data refreshes at its own pace, and the board draws its last good read with that
read's age, so a failing backend leaves the table drawn and says the read is old.

```go
type board struct{ jobs *gotermboard.Source[[]job] }

func newBoard() *board {
 return &board{jobs: gotermboard.NewSource("jobs", 5*time.Second, readJobs)}
}

func (b *board) Sources() []gotermboard.Refresher { return []gotermboard.Refresher{b.jobs} }
func (b *board) Groupings() []string              { return nil }

func (b *board) Frame(now time.Time, _ string) gotermboard.Frame {
 group := gotermboard.Group{Key: "jobs", Title: gotermboard.Line{gotermboard.C("JOBS", gotermboard.Bold)}}
 for _, j := range b.jobs.Value() {
  group.Rows = append(group.Rows, gotermboard.Row{Key: j.Name, Cells: []gotermboard.Cell{
   gotermboard.C(j.Name, ""),
   gotermboard.C(j.State, gotermboard.Cyan),
   gotermboard.Ticking(gotermboard.Ago(now.Sub(j.Started)), ""),
  }})
 }
 return gotermboard.Frame{
  Strip:   []gotermboard.Line{gotermboard.ReadStatus([]gotermboard.Status{b.jobs.Status()}, now)},
  Columns: []gotermboard.Column{{Title: ""}, {Title: "STATE"}, {Title: "AGE"}},
  Groups:  []gotermboard.Group{group},
 }
}

func main() {
 pal := gotermstyle.PaletteFor(os.Stdout)
 tabs, err := gotermboard.NewTabs([]gotermboard.Tab{{Name: "jobs", Board: newBoard()}}, pal, "")
 if err != nil {
  log.Fatal(err)
 }
 if _, err := tea.NewProgram(tabs).Run(); err != nil {
  log.Fatal(err)
 }
}
```

## Stored or remote text reaches the terminal with its controls taken out

Text a board draws often comes from a store or a remote API, and the terminal reads an escape
sequence in it as a command. OSC 52 sets the clipboard, and CSI moves the cursor to hide lines
or fake them. So gotermboard strips that text where it draws it, as an HTML template escapes at
render time.

- **ESC opens a sequence, and the whole sequence leaves:** CSI, OSC, DCS, SOS, PM and APC, or
  ESC with the bytes it takes. Every C0 and C1 control leaves too, and so does DEL. A newline
  and a tab stay.
- **A C1 control leaves alone,** as a code point or a byte, so the words after it stay. Text
  decoded in the wrong charset carries C1 code points.
- **It covers the text a board paints for a caller.** The board's frame strips as the board
  reads it, so the layout measures what draws, and the painter strips each cell again before
  its color goes on. Every footer line that appends a caller's string strips it too, and
  `terminal_controls_test.go` draws each place. Key hints, a tab's name and a source's name
  draw as written, because a program writes them in its own code.
- **Color goes in a cell's `Code` or `Role`,** which the painter adds after the strip. An escape
  written into `Text` leaves with the rest.
- **The stored value keeps its bytes.** Only what reaches the screen changes.

A program printing stored or remote text outside a board calls `terminalcontrol.Strip` there.
That package imports nothing that draws, as `printedtable` uses it.

## Tabs read only while they show

`NewTabs` takes the tabs in the order Tab cycles them, and the name of the one to open
on. Each tab keeps its own cursor, folds and filter. A hidden tab starts no read and
moves no strip, and builds a frame only where its board's `Receive` calls `Rebuild`. On its return it draws its last good read with that read's age, and
every source past its interval reads at once. A source inside its interval keeps its
pace, so cycling the tabs quickly starts nothing extra. A program with one tab draws no
tab line, and Tab does nothing in it.

A board implementing `HidingBoard` hears `Hidden()` once the reader leaves its tab with no jump
to come back along: a key or a click shows another tab, or `esc` goes back from it. It can then
let go of what it held only while the reader was on it, such as a scope a jump widened. A tab
that `esc` can still return to hears it only once a key or a click drops the way back, so `esc`
finds the row it left. A go-to inside the tab showing does not hide it.

## A board reads nothing while tmux shows no client its pane

A program needs nothing to take this: every board sleeps, with no option to set. Before each due
read, the board asks tmux whether a client shows its pane, bounded as every tmux call is, and the
read starts on the answer:

```sh
tmux display-message -p -t "$TMUX_PANE" '#{window_active_clients} #{window_zoomed_flag} #{pane_active}'
```

- **A pane is hidden where no client shows its window, or another pane is zoomed over it.**
- **A hidden board sleeps as a hidden tab does.** It starts no read, builds no frame and
  moves no strip. It asks again once per its shortest source interval, and at least every 15
  seconds, whether or not a read is due. Where no source reads more often than every 15 seconds,
  a board hidden three days forks tmux at most 259,200 / 15 = 17,280 times. A probe on each
  second's tick would fork it 259,200 times.
- **A board shown again draws its last good reads, then reads each source that is due.** tmux
  keeps the pane's last screen while it is hidden, so the held frame shows the moment the window
  does.
- **A focus change asks at once, and still reaches each tab's `ReceivingBoard`.** tmux reports a
  window switch only to the window's active pane, and tmux 3.5a reports it only where
  `focus-events` is on. A pane that hears nothing wakes at its next ask, within 15 seconds.
- **A key, a paste or the pointer wakes a sleeping board before it acts**, because only a person
  at a pane that shows sends one. So `R` reads at once. A `tmux send-keys` into a hidden pane
  wakes it until its next ask.
- **Outside tmux, and where tmux fails or times out, the board reads as shown**, so a broken tmux
  never stops a read.
- **Among tabs, only the tab showing wakes.** A tab hidden behind another stays hidden.
- **A board that must act while hidden acts on a message of its own**, such as a `tea.Tick` it
  handles in `Receive`. Every tab's `Receive` hears such a message, a sleeping one's too, and a
  source read does not run.

`ReadPaneVisibility()` is the same question for a caller, answered as `PaneShown`, `PaneHidden`
or `PaneVisibilityUnread`. A board reads unread as shown. A caller whose next step costs more
than a read, such as a model call, tests `== gotermboard.PaneShown`, so unread stops it too.

## A program can reopen on the tabs and display its reader left

`RemembersDisplayIn(path)` keeps the display in a JSON file the program names, under its own
`$XDG_STATE_HOME` directory. Each tab, by its name, keeps its side panel (`p`), its summaries
(`f`), its grouping (`v`), whether it shows the raw rows (`Z`), and each group folded and row
opened. A fold opened is not kept, since it lasts only while its rows sit together. The program
opens on the tab last moved to, unless `NewTabs` names one, and never on the entity page. A setting never
changed keeps the board's default, so a board decides how a new reader first sees it. Each
change rewrites the file, laying only this program's changes over what it holds, so two
programs on one file keep each other's tabs. Nothing is written without the call, so tests and
`Once` leave no file. A cursor, a filter, and a group a jump unfolded are not kept. The file also
keeps the tab line's order and the tabs taken off it, as the palette below moves them.

`ReopensOn()` names the tab this program would reopen on, with or without the file. Where several
programs share one file, the file holds whichever moved last, so a program starting itself again
names its own tab from this.

## `ctrl+p` opens a palette of every tab and key, and the palette orders the tab line

The palette is a command palette, as Sublime Text's Goto Anything and VS Code's quick open are.
`PaletteKey` opens it in the table's place on every tab of a `Tabs`.

- **It lists the tabs on the tab line in its order, then the tabs taken off it, then the showing
  tab's keys.** Each tab shows its name, the keys `BindTabKeys` gave it, and its `Purpose`.
- **Typed letters narrow and rank each section.** The palette ranks these matches in order:
  - the name starts with the text
  - a word of the name starts with it
  - the tab's name holds its letters in order
  - the key's label or the tab's purpose holds it

  The arrows and the page keys move the highlight. Enter goes to the tab or runs the key, and
  `esc` closes the palette.
- **`shift+up` and `shift+down` move the highlighted tab one place along the tab line**, while
  nothing is typed. Past the line's last tab, the tab goes off the line, and moving it back across
  returns it. Tab and `shift+tab` cycle only the line's tabs, in its order. `RemembersDisplayIn`
  keeps the order, so without it the move keys say the line keeps its own order. When the file
  names a tab nowhere, that tab joins the line's end. So each tab that a release adds shows.
- **`BindTabKeys(map[key]tab)` binds a key that goes to a tab from any tab**, so a program can
  read the keys from its reader's config. It refuses a tab that `Tabs` lacks, and a key that the
  table, the tabs or a tab's board already binds, and binds the rest. `SayFault` puts what it
  refused on the footer.
- **When the tabs run past the screen, the tab line draws the run around the showing tab.**
  `‹N` and `N›` count the tabs cut on each side, as tmux marks an overlong window list. When the
  tabs fit, the line draws as before.

## A screen opens on a header naming where it is and where each key goes

Inside `Tabs`, or wherever a frame names a `Where`, a screen opens on up to three lines. This is
breadcrumb navigation, as k9s draws over each resource it drills into.

- **The where line is the tab's name, then each step of the frame's `Where`,** bold on a tinted
  bar. A path wider than the screen cuts its widest step first, then drops its outermost.
- **The about line is the frame's `About`,** one sentence on what the screen shows. Empty uses
  the tab's `Purpose`.
- **The go line names each key that `Goes`, with where it leads now.** `t`, `i` and a board's
  back key each leave the screen, so each sets `Goes`. A key's `Toward` gives its words, such as
  `l orders of Acme`. Without `Toward`, the line reads the key's footer words.
- **Under a header, the footer names the board's own keys for the row, then `? every key`.** The
  table's and the tabs' keys act the same on every screen, so `?` lists them. The go line already
  names each key that `Goes`, so the footer leaves those out.
- **`HeaderHidden` on a frame drops the where and about lines.** The tab line already names the
  tab. So a screen short of rows can take both lines back. The go line still draws.

## A row jumps to the tab that shows what it names, and esc comes back

A jump is a back stack, as a browser's history or Vim's jumplist is. A row or a group lists
what it is about in `Entities`, each an `EntityRef` of a kind and an id every view agrees on.
The package gives no kind a meaning. A board implementing `EntityBoard` names the kinds it
shows, so `t` on a row naming one goes to that tab, pushing the tab it left. Where what a row
names goes to more than one place, `t` lists them by number and goes to the one typed.

- **`t` and `i` go on the header's go line, each with where it leads.** `t` names the one place
  and thing, as `t orders: customer Acme`, or reads `t one of 3 places` where there are several.
  `i` names the page and each thing it opens on. With no header they lead the footer, so a narrow
  footer never cuts them first. There each gives a count where it has several, as `t go to (3)`.
- **`EntityLabeler` lets a board name each thing in the numbered list**, such as a session by
  its title, with the id dim after it. Without it, the list reads the kind and the id.
- **A tab's `Purpose` opens its `?` overlay.** It is one sentence saying what the tab answers.
  Under it, the overlay names each place that `t` reaches, with the kinds it shows. Then it names
  the kinds that `i` opens the entity page on. Both come from the kinds that the frame's rows name.

- **`ShowEntity` hears the entity first, and says whether the board now shows it whole.** A
  board that follows one thing changes what it reads and answers true. Otherwise the cursor goes
  to the first group or row naming the entity, opening the groups that hold it. Where none names
  it once the reads land, the footer says so, and the jump still lands. A read that failed says
  the tab may hold it instead. Either way the tab starts at its top and reads every source at
  once, as `Restart` does.
- **`esc` at the tab a jump opened goes back, on the row it left.** It sits ahead of the board's
  own `esc`, so that tab is the top of where the jump went. Clearing a filter, closing a question
  and closing a reader come first. With nothing to go back along, `esc` is the board's.
- **Tab and shift+tab empty the stack,** because the reader left the trail the jumps made.
- **A board's own key jumps by returning `GoTo(tab, ref)`,** for a key with one place to go,
  such as enter on a row opening it where another tab shows it whole. It pushes and lands as
  picking that tab from `t`'s list does. Where no tab has the name, the program outside of that
  name opens, so enter and `t` on one row take one door. A tab or program that is not there, or
  shows no such kind, goes nowhere, and the footer says why.
- **`OpensOutside` adds a program that shows a kind whole,** such as a pull request tool opened
  on one. A jump there hands it the terminal and pushes nothing, because quitting it comes back.
  It ends as `HandOver` does, and the board receives the `HandedBack`. `Ended` says what the
  footer reads from how it ended, and without it a failure says the last line of its stderr.
  `Command` returns a `tea.ExecCommand`, so the caller's own runner starts it. `CannotOpen`
  answers why an id cannot open, such as the program missing from `PATH`, and the footer says
  that rather than a bare refusal.
- **`EntityPage` names the tab that shows any one entity whole,** as Backstage gives each entity
  one page. `i` opens it on what the row names, from any tab, the page's own included, and lists
  the row's things by number where it names several. `t` leaves the page out of its list, because
  a row naming three things would otherwise list each twice. A jump from the page to itself
  pushes what the page showed, so `esc` opens it on that again, on the row `i` was pressed on.
  `OpenPage` starts the program on the page showing one thing, as a flag naming it would, so
  `esc` comes back to that thing too.
- **`Tabs.Keys` is the keys a board's own would hide,** each bound where it has something to do.
  `TableKeys` is the table's alone. `Model.CursorEntities` is what the cursor's line names.

## `*` locks every tab to what a row names

The lock is cross-filtering, as Tableau's brushing and linking and Grafana's ad hoc filters are.
`*` on a row locks every tab to the one thing it names, asking by number where it names several,
and `*` again from any tab lifts it.

- **Each tab keeps only the lines naming the locked thing,** and every line under a group that
  names it. A group holding such a line stays, open, as a filter holds a match's groups open.
  Each row naming it directly wears `LockGlyph` in its indent, in the cell `MarkGlyph` takes, so
  a marked row shows the lock instead of its mark while the lock holds.
- **The entity page hides nothing,** because it already shows one thing whole. Its rows naming
  the locked thing wear `LockGlyph` all the same.
- **The tab line leaves out a tab holding nothing locked, and tab skips it.** Only a tab's last
  frame answers that, where every read behind it had landed when it was drawn and none has come
  due since. A tab never shown, last drawn with a read under way or failing, or whose reads are
  due, may still hold the thing, so it stays listed. A read landing while a tab hides does not
  redraw it, so the tab stays as its last frame left it until it shows again. The tab showing
  always stays. The line names the lock after the tabs.
- **A tab shown under a lock puts its cursor on the first line naming the thing** once its reads
  land, where the line its cursor was on does not show. The footer says what is locked and that
  `*` lifts it.
- **A jump to a line the lock hides lifts the lock,** as it clears a filter hiding one, and the
  footer says so.
- **A kind with a `LockCover` keeps what its cover answers too.** `Tabs.CoverLocks(kind, cover)`
  registers one, so a lock on a trace keeps each line naming a span of it, where no row names the
  trace itself. The cover runs off the screen's loop as the lock is set, and again as each tab
  shows, because what it covers can grow while the lock holds. Until it answers, the lock keeps
  the lines naming the thing itself, and the footer says it is reading. A failed answer keeps
  what the last one covered, and the footer gives the reason. Each line it keeps wears
  `LockGlyph`, as one naming the thing does.
- **The lock filters what each board draws, and changes no board's reads.**

## `PrintTab` prints one tab once, as a frame or as its snapshot

`Once` draws one frame from what a board's sources already hold, and `OnceSize` picks
its size: `COLUMNS` by `LINES`, then the terminal, then a fallback you pass. A screen that
is no board picks its printed frame's size the same way with `printedframe.Size`, which
imports nothing that draws.

`PrintTab` is the whole step for a program whose `--once` and `--json` print the tab `--view`
names. Its board is a `SnapshotBoard`, which answers `Snapshot(now)` beside its frame. With JSON
asked for, it writes the snapshot indented two spaces, with HTML escaping on. Otherwise it writes
one frame at `OnceSize`, in the palette the program passes, as `Once` takes one. Both print what
the sources already hold, so the program reads them first.

`RefuseUnknownView` is the error for a `--view` that names none of the tabs, and nil for an
empty one. This package imports no CLI kit, so the program wraps it as its own usage errors are
wrapped.

```go
if err := gotermboard.RefuseUnknownView(view, tabNames); err != nil {
 return usageError(err)
}
board := buildTab(view)
board.readOnce(ctx)
return gotermboard.PrintTab(os.Stdout, asJSON, board, gotermstyle.PaletteFor(os.Stdout), 188, 88)
```

## A theme file colors a board by role, and SIGUSR2 recolors a running board

`NewTabs`, `NewModel`, `NewReader` and `Once` read the TUI theme file that gotermstyle's
`tuitheme.DefaultPath` names. Without one, a board draws in the terminal's own 16 colors. A
file that will not load at start leaves those 16 too, and the footer says why.

- **The cursor's row takes the file's `ui.selection` background across the table's width**:
  its indent, its cells and the gaps between columns. Each cell keeps its own foreground, so a
  state's color still reads on it. Without a file the row is bold, with `▌` in the pointer's
  column. No column moves either way.
- **A cell's `Tint` names a role whose color becomes the cell's background**, as a diff's
  added row sits on green. Where the role sets no background, its color is faded a quarter of
  the way from `ui.panel`'s background. When a theme holds the role as an ANSI slot, the cell
  takes no tint, because that slot's full background would drown the text.
- **The tab line marks the current tab by color and weight rather than a box**, as a tmux
  status line marks its window. The current tab is bold in `ui.warning` and the rest are in
  `ui.muted`, so the tab line reads like a tmux bar drawn from the same theme. Each name is
  padded by a space, two spaces apart.
- **A reader's search matches draw in `ui.match`, bold, over the `ui.selection` background**,
  or reversed without a file, so a match inside a code span still stands out.
- **A cell draws in the role its `Role` names, with its `Code` laid over that as attributes**,
  wherever a board, its tabs or a reader draws it. A marked row's first cell draws in
  `MarkCode` instead. The `markdown` package names one for each cell it colors. Plain prose names
  none, so it draws in the terminal's own text color. Code in a fence takes the
  nvim-treesitter capture closest to each token, under `syntax`, so a theme file made from an
  editor's colors reaches it. A name the file lacks falls back to the wider one, so
  `syntax.type.builtin` draws as `syntax.type`. Code that no capture covers, such as a shell
  command's argument, draws in `ui.text`, as chroma's styles draw it. A shell command's name
  draws in `syntax.function.call` and a flag in `syntax.variable.parameter`, as nvim's bash
  captures name them. A fence with no language draws in `markdown.raw.block`. A heading stays
  bold whatever its role says.
  The board looks a role up as it draws, so a reload recolors what is already laid out.
  `Line.Paint` draws a role in the built-in theme, for a line printed outside a board.
- **SIGUSR2 reads the file again**, so a theme change recolors a running board with no
  restart. A file that will not load keeps the colors on screen. The program's `Init` starts
  the wait, so a model wrapping `Tabs` calls its `Init` and hands it the messages it does not
  handle itself.
- **A test that draws a board sets `THEME_TUI_FILE` to a path that does not exist**, so it
  draws the built-in theme whatever file the machine running it has.

## One line says how the reads stand

`ReadStatus` is a line for a view's strip. While every read is on schedule it says
`read 3s ago`. A failed read is named in red with its reason, one more than five seconds
past twice its interval in yellow, and a note on a read that covered less follows plain.
The five seconds keep a read that lands a moment late from flickering there. The `?`
overlay lists every source's age, interval, cost and fault.

## A row that changed wears a cue

The board compares each row's and group's key and cells between frames, and marks a
changed one for `CueFor`: a dot in the pointer's column and its first cell in bold. No
column moves. A cell built with `Ticking` follows the clock, as an age or a gauge does,
so its text changing is no change to the row, though its color changing is. A first
read, a tab's return and a new grouping mark nothing.

## Group rows share the columns

A `Group` with `Cells` draws them on the columns past the first, which holds its title,
and the column titles then take a line of their own at the top. Otherwise the titles sit
on the first open group's header, after its title. Where that title is wider than a
narrowed first column, they take the line at the top instead. `Below` holds lines
drawn under the header whether it is folded or not, which the cursor moves past as one
node. `WrapLast` on a `Row` or a `Group` is the last column as cells of their own colors,
continuing on further lines at that column, so a bar wider than the row keeps every cell.
`TallyBar` is such a bar, one cell per unit, because a fixed width rounds one blocked unit
in sixty away. Done is filled and every other kind is hollow, so a frame printed without
color still shows which units are done. Under way, blocked and the rest differ by color. `Line.Paint` turns a line into
text in its colors, so a command that prints rather than runs a board draws the same bar.
`CutLast` on a `Row` is the last column in several colors that never wraps. The screen's
edge cuts it with an ellipsis, as it cuts a cell. The cut takes the end, so a title goes
after the short flags beside it.

`Cut` on a `Row` is such a line in the column marked `Column.Cut`, so a title can sit before
other columns. Every row's and group's `Cells` fill the columns around that column. The column
is as wide as its widest `Cut`, within what the other columns leave. The last column takes the
rest, so the columns after a short title stay beside it. On a narrow screen, the edge cuts the
title first, down to 24 cells. Every column after it keeps its width. Where the table marks no
column, `Cut` draws in the last, in `CutLast`'s place.

```go
columns := []gotermboard.Column{{Title: "CHANNEL"}, {Title: "TITLE", Cut: true}, {Title: "WHY"}, {Title: "AGE"}}
row := gotermboard.Row{
 Key:   key,
 Cells: []gotermboard.Cell{channel, why, age},
 Cut:   gotermboard.Line{gotermboard.C(title, "")},
}
```

`Items` makes a line of `Below` or `Beside` that the draw cuts to the items that fit,
ending in `+N`, because only the draw knows the width and it moves with the side panel.
`Under` is a summary on a `└─` line while `f` has them on: a row's under the row, and a
group's wrapping under `Below`. They start off, and a board implementing `TwoLineBoard`
starts them on, for rows whose identity reads dim in that summary.
`UnderWhereCut` on a row draws its `Under` only where the last column is too narrow for the
row's cell there, for a summary that repeats that cell. `f` leaves the footer while no group
or row has a summary to draw.

`Span` draws a long value whole past a group's title, wrapping under itself, so it never
sets the first column's width. The group's cells then take the next line, with `Beside`
ahead of them in the first column. `Column.Min` holds that column wide enough to be useful.
A group's `Summary` draws past its `Span` while the group is folded, and wraps with it. An
open group with rows under it draws none, as a group without a `Span` does.

`Paragraph` draws a row as prose among the table's rows, such as a reply in a log of tool calls.
It wraps across the whole table from the cell after the chevron's, beside `Bar` in the chevron's
cell, so the bar lines up with the chevrons of the rows around it. Blank lines sit above and below
it, and the cursor passes over them. Two paragraph rows next to each other share one blank. A
paragraph row that opens draws its chevron in place of the bar on its first line, and its
`Document` under it beside the bar, so the rest of the prose continues as one block. The cursor
keeps every line of it in view, and the filter reads it.

## A board can draw its rows as blocks ruled apart, spread across a margined screen

Every piece of this is off in its zero value, so a board that sets none draws the default
look.

- **`Second` on a `Row` is a line it always draws under its first.** Its first cell sits in
  the first column under the row's first cell, and the rest draw one after another from the
  second column, cut at the table's edge. It suits a state over a second state, with the
  row's identity beside them. The filter reads it, and the cursor keeps both lines in view.
  It is not `Under`: a row with both draws `Second`, then its `Under` summary.
- **`BetweenRows` on a `Group` draws a blank line and a rule between each two of its rows**,
  so rows that set `Second` read as blocks. `RuleDotted` is the lightest weight, `┈`.
- **A board implementing `LookBoard` returns a `Look` for the screen's width.** `Sides` and
  `Ends` are a margin of blank columns and lines around the whole screen. `Spread` lays the
  columns out at their own widths and deals what they leave out between them from the left,
  so the table ends on its edge. A column with no title continues the one before it and
  takes none of the spread, so a group of untitled counts stays together. Where rows set
  `WrapLast`, `CutLast` or `Cut`, the last column keeps the slack instead. `Rules` puts the
  column titles on a line of their own with a rule under it, and a rule over the footer.
  The rule under the titles spans the table's width. The footer's rule spans the screen
  inside its margin, side panel included, and `FooterPanel`'s border stands in for it while
  that panel draws. `BoldCursor` draws the cursor's row bold over the theme's selection,
  across every line the row draws. `NoRowChevrons` leaves each row's chevron cell blank.
  `NoSidePanel` gives the table the whole width at any size and unbinds `p`, for a board
  whose rows open in place, where the panel would only repeat the open row.
  `FooterPanel` draws an open question, and what the last key said, in a bordered panel, so
  a footer of several lines never reads as more of the table. Under a rule in that panel go
  the question's choices, its typed line or its box.

## A row can open a document laid out at its width

`Document` on a `Row` or a `Group` is a function of width, because hanging bullets, tables
and boxes of code cannot be wrapped after they are drawn. A row's opens under it on `space`,
however tall it is. `enter` opens it the same way, or on the full-screen reader where it runs
past the screen or the side panel draws it, whether or not it shows in place. `StartsOpen` on a row shows its text
from the first frame, so a view can draw its newest entry whole and still fold it to its first
line. A group's draws under `Below` whether the group is folded or not. The `markdown` package
makes one from markdown, in the theme file's roles:

```go
renderer := markdown.New(nil)
row.Document = func(width int) []gotermboard.Line { return renderer.Lines(description, min(width, 100)) }
```

`markdown.NestHeadings(source, depth)` moves every heading in source deeper by one amount, so
text pasted under a section keeps its own headings inside it.

A fence naming a language wraps a line wider than its box, marking each continued row with
`↪`, as `bat` and `delta` do. A `text` or bare fence cuts that line instead, so a diagram or a
table of output stays lined up. `WrapEveryFence` on the renderer wraps those too, for a text whose
every word has to reach the reader.

`markdown.DiffFence("go", diff)` writes a `diff` fence with the language as its info's second
word. The renderer then draws its lines as Go, as `delta` does. The renderer highlights the old
text as one source and the new text as another. So when a string spans lines, it still colors
right. Each added line leads with its sign in `syntax.diff.plus`, and its row sits on that role's
tint across the box. A removed line does the same in `syntax.diff.minus`.
`markdown.LanguageOf(path)` names the language for a file's name. For a template, it names the
language of the rendered file, so `gateway.yaml.j2` reads as YAML and `config.toml.tmpl` as TOML.
`markdown.LanguageOfSource(path, source)` also reads a script's shebang where its name has no
extension. Any other markdown reader sees a plain `diff` fence.

Its argument colors what a caller recognizes in prose, such as a number that names a record. It
is handed each run's text and attributes. A cell it returns in those attributes takes the run's
role, and a cell it colors keeps the color it was given. A caller tinting a document's uncolored
words afterward tests `Cell.Plain`, because a cell colored by its role carries no `Code`.

## What holds the text stays at the top while it scrolls

Reading down an open row's text keeps the row and the groups above it on the band at the top of
the table, as VS Code's sticky scroll and nvim-treesitter-context do. The band shows the first line
of each node holding the first line it leaves showing, so the cursor's row carries its pointer there.
A node joins once its own line has scrolled off, and a sibling arriving under the band takes its
predecessor's place.

- **The band covers lines rather than pushing them down,** so nothing under it moves as it grows.
- **It holds a few lines, never a large share of the table,** and drops the outermost first.
- **A band line is no cursor stop.** A cursor moved under the band brings its row out below it.
- **Only a row or group with lines under it and words to name them by joins,** so a folded
  group, a closed row and a group with no title never take a line of the band. A `Still` group
  at the top of the frame stays above the table already, so it never joins either.

Every board gets the band with no field to set, because gotermboard draws the table.

A `Still` group has no fold mark and the cursor passes over it. At the top of a frame it
stays on screen with the column titles while the table scrolls, which suits a row of totals.

## A chevron marks only what opens

The board decides the mark from what a node holds. A row draws `▸` or `▾` where it holds `Detail`
or a `Document`, and a group where it holds a row or a group the table draws. Anywhere else `enter`
and `space` change nothing, so no mark promises otherwise and `?` leaves both keys out on that
line. A filter holds every group open, so a group draws no mark while one is typed.

A row's chevron sits one cell in from its parent's, and a blank cell follows it before `Symbol` or
the first cell, as one follows a group's. Some fonts draw `▸` and `▾` two cells wide, Iosevka's
non-Term builds among them, and the blank takes the overflow rather than the text. `MarkGlyph`
sits in the cell before the chevron. No column moves for either. A `Span` row draws its `Symbol`
ahead of the span, as a row of cells draws it ahead of its first cell. Where `Symbol` marks only
some rows, such as the failed ones, `Frame.SymbolWidth` keeps that many cells for it on every row.
A row with none then starts its text where the rest do. Without it, a symbol pushes only its own
row's text right. A board
whose every row opens can blank the row chevrons with `Look.NoRowChevrons`, because there a
chevron tells no row apart. The cell stays, so no column moves for that either. A fold's row keeps
its chevron, because it is what tells the fold from the rows beside it.

## vim's `zR` and `zM` open and fold the whole table, and `zO` and `zC` what is under the cursor

`zR` opens every group in the table, every fold, and every row's text in place, however deep a
folded group held it. A tree several levels deep then reads start to finish. `zM` folds it all
back to the outline. `zO` and `zC` do the same for the cursor's group or row and everything under
it, and leave the rest alone. A group's fold and a row's text are both folds here, as vim has one
kind.

`z` is a prefix key, as it is in vim. While the table waits, the footer shows `z…` and the keys
that may follow. Any other key ends the wait and leaves the table as it was. A filter or a lock
holds every group and fold open, so there the keys open and close only rows' text, as `space`
does. Each group folded and row opened is kept as `space` keeps it, so `RemembersDisplayIn`
reopens on it. A cursor whose line `zM` or `zC` folds away moves to the group that took it in.

A board's own `z` hides the prefix and every key after it, as a board's key hides any table key.
`TableKeys` lists `z`, then `zR`, `zM`, `zO` and `zC`. `Model.OpenAll`, `Model.FoldAll`,
`Model.OpenUnderCursor` and `Model.FoldUnderCursor` are the four, for a board binding them to keys
of its own.

## Rows sharing a fold key draw as one row until `Z` shows the raw rows

A stream can arrive in bursts: one writer emitting dozens of rows of one kind within a minute.
Each burst moves a following board by its whole length. This is event aggregation. Kubernetes
keeps one Event for a reason repeated on one object and raises its count, so `kubectl get events`
prints `x14 over 3m`, and Sentry folds the events sharing a fingerprint into one issue.

`Fold` on a `Row` and `FoldRow` on the `Frame` turn it on. Two or more consecutive rows of one
group sharing a `Fold` draw as the one row `FoldRow` makes of them, at any depth. A row beside
none sharing its key draws as itself. `FoldRow` is handed the rows in order and writes the cells:
what the rows share, what varies among them, their count, and the time from the first to the
last. The board knows when its rows happened and this package does not, so the board writes the
span. The cells sit on the table's columns, so no column is added for the count.

```go
rows = append(rows, gotermboard.Row{Key: e.ID, Fold: e.Writer + "/" + e.Kind, Cells: cells(e)})
// ...
frame.FoldRow = func(rows []gotermboard.Row) gotermboard.Row {
 first, last := byKey[rows[0].Key], byKey[rows[len(rows)-1].Key]
 return gotermboard.Row{Cells: []gotermboard.Cell{
  gotermboard.C(fmt.Sprintf("x%d over %s", len(rows), last.At.Sub(first.At).Round(time.Second)), ""),
  gotermboard.C(first.Kind, gotermboard.Cyan),
 }}
}
```

The fold's row opens in place on `enter` or `space`, as a group does, with its rows one level in.
Each of them keeps its own `enter` and `space`. The fold's own `Detail`, `Document` and `Panel`
show in the side panel. `FoldRow` may key the row with a key none of its rows holds. Otherwise
the fold keeps the key of the last frame's fold sharing one of its rows. So it stays open, and
keeps the cursor, as rows join and leave either end. A cursor on a row a new frame folds moves
to the fold.

`Z` (`RawRowsKey`) shows the raw rows, and folds them again. The strip's first line ends in
`· rows folded` or `· raw rows`, and its own words give way at the screen's edge so those stay
whole. `Z` acts only on a frame holding a fold. There the footer names `Z raw rows` or
`Z fold rows` on a screen with no header, and under a header `?` lists `Z` instead. A filter or a
lock holds every fold open on the rows it keeps, as it holds a group. A lock or a jump finds a fold
through its rows, and a jump opens the fold. A frame with no `FoldRow` folds no row, whatever its
rows' `Fold` keys.

## A filter can reach past what shows

`FilterOnly` keeps a group out of the table until a filter is typed, so a view that shows
the first few of something still finds the rest. `Text` is more the filter matches beyond
what a group draws, and `Heading` says a title only labels what sits under it, so a word in
it matches nothing.

## The side panel follows the cursor

From `PanelFrom` columns inside a `Look`'s margin, or of the screen where a board has none,
the panel grows with the screen, up to `ReadingWidth`, unless the board's `Look` sets `NoSidePanel`. It draws where any
row in the frame holds `Panel`, `Document` or `Detail`, or any group but a `Still` one holds `Panel`
or `Detail`, counting lines folded away or held back for a filter. A frame with none of them draws
no panel, and the table takes the width. The frame decides rather than the cursor's line, so the
table never jumps as the cursor moves.

`Panel` on a row or a group is what the side panel shows in `Detail`'s place, a function of
the panel's width whose lines wrap at spaces with each cell's own color. A row with no `Panel`
shows its `Document`, under its `ReaderTitle` in bold where it has one. Such a row then reads
its `Document` beside the table rather than under itself: `StartsOpen` leaves it folded while
the panel shows, and `enter` opens it on the full-screen reader. A board implementing `CursorBoard` is
told each key the cursor lands on, so a read that only one row needs can follow it.
`Frame.StartAt` names the key the cursor starts on. Until that key shows, the cursor waits on the
first line holding cells, or the last on a `TailBoard`, past any group with no panel text. With no
such line it waits on the first line with text to read. A board whose first frame is a placeholder,
drawn while its reads land, still starts on its key: the first frame showing it moves the cursor
there. These end the wait first and leave the cursor where it is: any key pressed on the table, a
click that moves the cursor, `MoveCursorTo`, and a frame drawn once every source has read without
failing, none still under way. So a key that shows only on a later read never moves a cursor the
reader is using.

## A tall document reads on a full screen

`Reader` is a full screen over one `Document`. It lays the text out at the window's width, less a
column at each side, and keeps the same words at the top through a resize. `j` and
`k`, `ctrl+d` and `ctrl+u`, `g` and `G` move through it, `[` and `]` jump between sections,
and `/` searches with `n` and `N`. A query with no capital in it ignores case. `y` copies
`CopyText`, or the text as drawn, over OSC 52. `e` opens `EditFile` in `$VISUAL` or `$EDITOR`
and lays the text out again after, or shows the last line the editor wrote to stderr where it
failed. `EditorCommand(ctx, path)` is that editor on any file, for a board's own key to hand over,
and `EditorArgs(path)` is its words. A command that opens an editor and draws no board calls
`usereditor.Command`, which imports nothing that draws.

Its top line names where the text sits: the groups the table's band would name over the row that
opened it, its title, then each heading still open above the top row. A heading joins once its own
row scrolls off, as the table's band does. Where the line runs long, the longest name is cut first,
and the outermost leaves once every name is down to a few words.

That cut is `breadcrumb.Fit`, over the names' widths alone. A screen that is no board fits its own
path line the same way: the `breadcrumb` package imports nothing that draws, so Bubble Tea stays
out of that screen's build.

`Model.Read` opens one over the board from a board's own key, and `esc` or `space` returns to the
board. `Model.ReadWithKeys` also binds `Action`s of the board's own on the reader, each where the
reader's own key does not apply, so a board's `n` steps only while no search has hits. They lead
the reader's footer. One whose `Run` calls `ReadWithKeys` again replaces the reader in place, as a
pager steps to its next file, and one that calls `MoveCursorTo` first leaves `esc` on that row.
`Model.Follow` opens one at the document's last line and keeps it there as the document
grows, as `tail -f` and `less +F` do. Scrolling up holds it where it is, and `G` follows again. The
footer says `following` or `G follows`, and the function it takes runs as the reader closes, so the
board can stop what feeds it. An open reader lays its document out again after each
message a `ReceivingBoard` receives, so lines a board's command streams in show as each lands. `Model.Tall` says whether a document runs past the screen. A program that draws its own screen
rather than a board hands each key, paste and size to a `NewReader` while it shows one, and
`ClosesWith` names what `esc` and `space` return to. `NewReader` runs as a program of its
own, which is all `cmd/read-markdown` does with a file or a pipe:

```bash
go install github.com/datapointchris/gotermboard/cmd/read-markdown@latest
read-markdown README.md
```

A `Cell` with `Section` set starts the words of a heading, and its value is the heading's depth, 1
outermost. A heading closes every open one at its depth or deeper. The `markdown` package sets it
on each heading's first word, past the bar that marks it.

## The wheel scrolls the screen, a click picks what it lands on, and a drag copies what it covers

A board, `Tabs` and a `Reader` take the mouse. A notch of the wheel scrolls three lines: the
screen over the table, as `J` and `K` do, or the reader's text. The cursor stays where it is. A new
frame leaves the screen where the wheel put it, and the next key that moves the cursor brings it
back into view.

A click on the table moves the cursor to the row or group drawing that line, the sticky band's
groups among them. A click on the cursor's own line does what `enter` does, so a board's `enter`
key is its click. A click on a footer hint does what that hint's key does, and a click on a tab's
name shows that tab. A click on the side panel, or on the reader, does nothing.

Taking the mouse takes the terminal's own selection, so the program selects as a terminal does. A
drag shows what it covers in reverse video and copies it over OSC 52 on release. A double click
copies the word under it, and a triple click its line. The footer says what was copied.

A selection keeps to the part of the screen it starts in, the table or the side panel. So a drag
down the panel copies none of the table beside it. A word ends at a space, a box-drawing rule, a
bracket, a quote, a comma or a semicolon, so a path, a URL or a hyphenated id copies whole.

## A board's strip can move between its frames

A board implementing `MovingBoard` gets its strip from `StripAt(now)`, redrawn every `MoveEvery()`,
for a diagram of work in motion between its reads. Only the strip redraws at that pace, so the table,
its change cue and the side panel wait for the next frame. Only the tab showing runs the clock, and a
reader over the board holds it until the key that closes the reader. A `MoveEvery` of zero holds the
strip still until the board's next tick asks again, so a board with nothing moving spends nothing.

```go
func (b *board) MoveEvery() time.Duration { return 100 * time.Millisecond }

func (b *board) StripAt(now time.Time) []gotermboard.Line {
 return []gotermboard.Line{b.lane(b.runs.Value(), now)}
}
```

`StripAt` replaces `Frame.Strip` on every draw, so it returns the lines that hold still as well. A
strip changing its height between beats redraws the table, because the table's height moves with it.

A strip that turns a spinner, such as one beside a read under way, draws `SpinnerAt(now)` and
returns `SpinEvery` from `MoveEvery` while it turns. Those are the footer's drawings at the
footer's pace, so the two spinners on one screen match.

A beat builds no frame and draws no table, so a moving strip costs a fraction of rebuilding the whole
frame at the same pace. What a beat does cost is mostly Bubble Tea's renderer, which compares the
whole screen on every frame that changed.

## A board that numbers its frames keeps the table across a tick

Every tick and every read that lands asks the board for a frame and lays its table out again, one
pass over its rows. A board that sets `Frame.Revision` skips that pass. Where a frame carries the last
frame's `Revision`, the table keeps the last frame's columns, groups, layout and change cues, and
takes the rest from the new frame.

```go
func (b *board) Frame(now time.Time, grouping string) gotermboard.Frame {
 return gotermboard.Frame{Columns: b.columns, Groups: b.groups(grouping), Revision: b.version}
}
```

The board moves the number whenever a row, a column or a document's text would draw differently. A
board that misses one shows the old rows until the number moves, `Rebuild` is called, the grouping
changes or the tab returns. Zero makes no claim, so a board that leaves it unset lays out every
frame. A board whose cells show the clock's text leaves it zero.

## Charts take the cells the draw gives them

The `chart` package draws plain series as lines of cells:

- `TimeSeries` draws braille lines over a time axis and a value axis. A `Dotted` series reads as a
  forecast, a `Columns` series draws each reading as an eighth-block column until the next, as a
  count per day reads, a `Band` shades the cells between two edges, and `Legend` names each beside
  its mark. A column three or more cells wide ends a cell short, so neighbors read apart, and
  readings sharing a cell draw their mean.
  Readings that all share one time draw an hour either side of it. An axis under six hours names
  round minutes, every five on an axis of half an hour.
- `Heatmap` shades a grid such as hour against weekday, from `░` to `█` in one color. A shade orders
  by density in any theme, where a ramp of the sixteen colors orders differently in each. Given fewer
  lines than it has rows, it drops its column names first, then ends on a `+N` line for the rest.
- `Sparkline` draws eighth-block columns, averaging more values than columns so the whole span
  shows, and with `Fill` widening fewer so they span it. Any value above zero draws at least `▁`, so
  a quiet stretch reads apart from an empty one.
- `Bars` draws an upright bar per value in its own color, over an axis labeled at the top, the middle
  and zero. A bar with a `Stack` draws each part over the one before it.
- `Meter` draws one bar across a line to an eighth of a cell, each part after the one before it.
- `Timeline` draws spans on one time axis, a row each, as a Gantt chart or a trace waterfall lays them
  out. A bar starts on the cell its span starts in and ends to an eighth of a cell, so a span lasting
  any time draws at least `▏`, and a moment draws a milestone's `◆`. A span with no `End` is under way
  and runs to the axis's end, so a chart of work under way sets `To` to now. A wait between two spans
  shows as the gap between their bars. Given fewer lines than a row per span and the axis, it drops
  its axis first, then ends on a `+N` line for the rest.
- `StackedArea` stacks layers over time from zero, as a cumulative flow diagram reads, over the axes
  `TimeSeries` draws. Each layer's edge falls to an eighth of a row. Where two layers meet inside a
  cell, the lower one's block sits on the upper one's color, painted as the cell's background.

Each fills exactly the width and height it is given, so `chart.Beside` lays them side by side. A
chart colors its cells with the codes the caller passes, and the board's palette paints them. It
draws through [ntcharts](https://github.com/NimbleMarkets/ntcharts) and reads each cell back, so
ntcharts never writes an escape of its own.

A board knows the screen's size only at the draw, so `Frame.Charts` is a function of it, drawn
between the strip and the table:

```go
frame.Charts = func(width, height int) []gotermboard.Line {
 week := chart.TimeSeries{Series: []chart.Series{{Name: "used", Points: used, Code: gotermboard.Cyan}}, Max: 100}
 return append([]gotermboard.Line{week.Legend()}, week.Lines(width, min(14, height/5))...)
}
```

A row's `Panel` takes a chart the same way, at the panel's width: `chart.Document(week, 12)`. The
charts are laid out once a frame, so a moving strip's beat leaves them as they stand.

`Frame.ChartsOverColumns` is handed each table column's starting cell, beside the size. A chart
can then start a block at a column, so the block lines up with the rows under it. The table's
widths follow what shows, so opening a group with a longer name or the side panel moves them. The
model then lays the charts out again over the new starts.

## A printed table lines up colored cells by the width each prints at

The `printedtable` package prints rows as a table for a command that prints and exits, as a rich
table prints for a Python one. `text/tabwriter` counts a color's escapes as width, so one colored
cell shifts every column after it. `printedtable` lays the table out through lipgloss's `table`,
which measures each cell by the width it prints at.

- **Each cell carries a gotermstyle code,** and a palette paints it. The caller resolves that
  palette once, and a palette that is off, as `NO_COLOR` makes it, prints no escape at all.
- **The look is rich's borderless table:** bold titles, two blank columns between neighbors, and
  no trailing spaces. A table with no titles prints no title line, and `Gap` sets another gap.
- **`Width` cuts the widest cells to fit,** each ending in `…`, and a narrower table keeps its own
  width. Zero prints every cell whole, as piped output is read whole.
- **A `Whole` column is never cut,** because a cut handle is a command that fails when typed. The
  other columns give up the room, and where they cannot, the table prints wider than `Width`.

```go
width, _ := printedframe.Size(0, 0)
jobs := printedtable.Table{
 Columns: []printedtable.Column{{Title: "job"}, {Title: "state"}, {Title: "runs", Right: true}, {Whole: true}},
 Width:   width,
}
for _, j := range readJobs() {
 jobs.Rows = append(jobs.Rows, []printedtable.Cell{
  printedtable.C(j.Name, ""),
  printedtable.C(j.State, gotermstyle.CodeRed),
  printedtable.C(strconv.Itoa(j.Runs), ""),
  printedtable.C("↳ jobs show "+j.Name, gotermstyle.CodeCommand),
 })
}
err := jobs.Print(os.Stdout, gotermstyle.PaletteFor(os.Stdout))
```

`Lines` returns the same lines unwritten, for a caller that indents them or prints a heading
between two tables.

## A board can add keys

A board implementing `Keyed` adds `Action`s, which take precedence over the table's and
appear in the footer and the `?` overlay. A board implementing `TailBoard` reads from its
newest row, as a log does. One implementing `LastRowBoard` hears whether the cursor sits on the
last row the filter and the folds leave showing, so it can hold back rows that land while the
reader is scrolled back and let them in once the reader is at the end again, as `less +F` does.

`enter` and `space` are separate keys in the table, so a board that takes `enter` leaves `space`
folding in place. `Model.Toggle` is what the table's `enter` does, for a board's `enter` that acts
only on some rows. Bind it to `enter` alone. A row open in place that turns tall, as on a pane
shrink, reads on `Toggle` and closes only on the table's `space`. A board that binds `space` to a
row verb, such as a mark, calls `Model.CloseInPlace` first, which closes the cursor's row where it
is open and says whether it was, so `space` still closes it. `Model.OpenInPlace` is its twin: it
opens the cursor's row in place however tall its text, never on a Reader, whose own keys would
shadow the board's. `Model.CursorOpenInPlace` says whether the cursor's row is open in place. A key
that moves the cursor on reads it first, then opens the next row the same way.

`Model.MoveCursorTo` puts the cursor on a key, for a key that acts on the cursor's row and moves on,
as a merge moves to the next row in its group. It says whether the key shows, so a board can try
the next candidate where the filter or a fold hides one. A key that changed what the board holds
calls `Rebuild` first, so the key is looked for in the new frame.

`Model.ShownRows` answers the key of every row on the table, in order, for a key that records
where its row stood among the rows in the reader's sight. It leaves out a row that the filter
hides or that sits in a folded group or a closed fold. A filter holds every group open, so a fold
hides nothing while one stands. A row scrolled off the screen stays among them.

`Model.HoldLine` keeps the cursor on its line when its row next moves, for a key whose write sorts
the row elsewhere once a later read lands, as marking a mail read moves it out of the unread. The
row that takes the line is under the cursor then, as in a mail client. Otherwise the cursor follows
its row's key wherever a frame puts it. The hold is spent on the first frame that moves the row,
and moving the cursor first ends it.

A program that draws its own screen rather than a board builds its key table from the same rows.
`KeyAction[H]` is a row for a screen of type `H`, and `Action` is a `Model`'s. `UniversalActions`
is the rows for moving, opening a row, the `?` overlay and quitting, each bound where its
`Applies` holds. `esc` stays the host's, because what it backs out of is the host's. The `Host`
answers how to move, scroll, jump, open a row, show the keys and quit.
`ActionsNow(host, own, UniversalActions[H]())` is every row that applies now, with each of the
host's keys hiding the universal one while it applies. `RunKey` runs a pressed key from those
rows, and `FooterHints` is their footer's words in order. The universal rows carry no footer
words, apart from `J/K scroll` over open text, because every board binds them and `?` lists them.
`Goes` marks a key that leaves the screen for another place. A footer that shows the key puts its
words ahead of every other's, while the key keeps its layer's precedence. When a `Model` draws a
header, it names the key on the header's go line instead of the footer.
`Count` gives a number after the words where it counts more than one. `FooterHintsFor(host,
rows)` is the footer's words with those counts, worded as a `Model`'s own footer words them.
`BySection` puts the rows under their
`Section`, each where its first row stands, for an overlay that heads them. A `Model`'s overlay
lists its rows in one run.

## `floortest.Check` fails a program whose own key hides a shared one

`floortest` holds a program to the keys that every board shares, as `testing/fstest.TestFS` holds
a file system to `fs.FS`. A program's test builds its model as the program does, sizes it, delivers
what its `Init` reads, then calls the check:

```go
tabs.Update(tea.WindowSizeMsg{Width: 200, Height: 60})
floortest.Check(t, tabs, floortest.Has{Views: true, List: true})
```

| Key | The check passes when |
| --- | --- |
| `?` | the keys show on an overlay that names `q`. `esc` closes it |
| enter, then `esc` | enter changes the screen. `esc` then puts back the screen before enter, or leaves it as enter left it |
| `/` | where `Has.List` is set, a prompt opens: what is typed shows and hides rows, and `esc` clears it, once or twice |
| `q` | the program quits |
| tab | where `Has.Views` is set, another view shows |

`Has` says what the program holds for tab and `/`, because a `tea.Model` cannot say. Without it,
a tab that does nothing would pass as a program with one view. No key but `q` may quit. tab goes
last, so every other key acts on the opening view. enter acts on the cursor's starting line. So the
check fails at enter when the test starts the cursor on a line that neither opens nor folds. The
check presses no other key.

The check runs each command a key returns, as the event loop does, and hands its message back
before it reads the screen. It follows `tea.Batch` and `tea.Sequence`, and reads a `tea.QuitMsg`
as a quit. When enter's reader opens only once its read answers, enter passes. When `q` quits
through the program's own closure, `q` passes. The check abandons a command still running after
200 ms, as a clock's `tea.Tick` is. When a floor key's command writes, it writes in the test.

The check compares two screens with each run of digits read as one character and each run of
spaces as one space. A clock on the screen then moves nothing between two reads. It stops at the
first key that fails, and prints the screen.

## A key can ask on the footer for a line of text, a box of lines, or one key from a menu

`Model.Ask` puts a `Question` on the footer's lines. With `Typed` set, a person types the answer
under the question. `enter` hands `Answer` what was typed, trimmed. Without it `enter` alone answers,
for an act that takes no text. `esc` or `ctrl+c` takes the question away and runs `Cancel` where it
is set, so a board can say that nothing was done. Until one of them every key goes to the question:
`q` and `?` type themselves, `tab` does nothing, and a paste lands as one line.

```go
{Keys: []string{"m"}, Label: "merge the row into a key you type", Footer: "m merge", Run: func(m *gotermboard.Model) tea.Cmd {
 key := m.Cursor()
 m.Ask(gotermboard.Question{Text: "merge " + key + " into:", Typed: true, Answer: func(into string) tea.Cmd {
  m.Say(merge(key, into))
  return nil
 }})
 return nil
}}
```

The question draws in bold as written, so its own punctuation ends it. It wraps rather than being
cut, and so does what `Say` puts on the footer. The question's text takes the room that its answer
and a line of its `Listing` leave, and ends in `…` where more was left. What `Say` puts there stops
at a few lines. Where more was left, the last ends in `… ctrl+o reads it whole`, and `ctrl+o` opens
all of it on a `Reader`. The typed answer wraps at its spaces as it grows, each further line
indented under the first. So a long note reads whole while the table stays above it. The answer takes at
most a third of the screen. Past that it shows its last lines, the first opening on `…`, so the
end and the cursor stay on the screen. The filter and the reader's search stay one line, cut from
the left. When a key or a paste grows the footer, the cursor's row stays in view. The answer runs after the question closes, so it can `Say` what it did, ask another question,
or return a command, such as one that opens an editor.

For an answer of several lines, `Box` sets how many lines tall a bordered box under the question
is. `shift+enter` or `alt+enter` starts a new line in it, and the footer names `shift+enter`. Some
terminals send shift+enter as escape then enter. The program reads those two bytes as `alt+enter`.
A paste keeps its newlines. `enter`
hands `Answer` every line, trimmed at its ends. The box takes at most half of the question's room,
so the open row's text stays readable above it. Past its height the box shows its last lines, so
the end and the cursor stay in view. `Kept` takes what was typed when `esc` closes the question,
and `Draft` starts the next question on that text. So a reply left unsent is still there when the
key is pressed again.

A question about several things names each one in its `Listing`, a `Line` each, drawn above the
question and cut at the screen's edge. The listing takes the screen above the footer and leaves the
table one line, which the cursor's row holds. A listing longer than that ends on how many more it
held.

A question with `Choices` is a menu. Each `Choice` draws under the question as its key and a label,
and pressing that key answers at once, handing `Answer` the key. Every other key does nothing,
`enter` included, so a reflex press picks nothing, and `esc` cancels as it does any question. The
choices are never cut, so the listing gives way to them.

```go
m.Ask(gotermboard.Question{
 Listing: []gotermboard.Line{{gotermboard.C("#13 conflicts with main in 2 files", "")}},
 Text:    "fix #13:",
 Choices: []gotermboard.Choice{{Key: "n", Label: "resolve in nvim"}, {Key: "c", Label: "hand to claude"}},
 Answer:  func(key string) tea.Cmd { return fixes[key](m) },
})
```

## A key's command reports back to its board

A key's `Run` returns a command, and a command that runs in the background ends in a message. A
board implementing `ReceivingBoard` is handed every message the model does not handle itself, with
the model, so it can `Say` what came of the command, `Rebuild`, or return the next command. `Tabs`
hands such a message to every tab, because the tab that started the command may be hidden by the
time it ends, so a board switches on its own types.

A board implementing `BusyBoard` names its work under way from `UnderWay()`. The footer draws it
after a spinner, above what the last key did, and a key does not clear it. The spinner turns only
while the tab shows and no `Reader` is open over the board. It keeps turning under the `?` overlay
and an open question, because the footer still shows there.

```go
func (b *board) merge(m *gotermboard.Model) tea.Cmd {
 b.underWay = "merging #12"
 return func() tea.Msg { return mergedMsg{err: exec.Command("gh", "pr", "merge", "12", "--merge").Run()} }
}

func (b *board) UnderWay() string { return b.underWay }

func (b *board) Receive(m *gotermboard.Model, msg tea.Msg) tea.Cmd {
 if merged, ok := msg.(mergedMsg); ok {
  b.underWay = ""
  m.Say(mergeResult(merged.err))
 }
 return nil
}
```

## A key's write runs off the loop, one at a time, and `Await` holds the exit for it

`keywrites.Writes` is a board's queue of the writes its keys start. `Start` queues a `Write` and
returns the drain that runs the queue, or nil where one already runs, so the next key never waits.
Writes run one at a time, in the order the keys started them, and one read follows the drain.

A write's `Row` stays pending from its key until a read that began after the write ended lands.
`Settle(readFrom)` lets those rows go. A key reads its row with `p, ok := Pending(row)`, and acts
where `ok` is false. Otherwise `p.Refusal()` is what the key says instead of acting. A refused
write keeps its row with its error. Its `Refusal()` is empty, so that row takes its next key.
`Line` is the strip's line about the writes, and `SayEnded` puts the newest answer on the
footer as a frame is built.

The table's `q` does not wait for a write. So the program calls `Await` once its Bubble Tea program
returns, and exits after that. If it skips the call, it can exit under a write half sent, or before
one still queued has run.

```go
func (b *board) place(m *gotermboard.Model, key string) tea.Cmd {
 return b.writes.Start(m, keywrites.Write{Doing: "placing " + key, Row: key, Run: func() (string, error) {
  return b.service.Place(key)
 }}, b.readAgain)
}
```

## A key leaves the board for another program and comes back

`Model.HandOver(cmd, then)` gives the terminal to `cmd` until it exits, and `then` gets how it ended
and the end of what it wrote to stderr. `LastLine(stderr, err)` is the sentence a failure says: the
last line it wrote, or its error where it wrote nothing.

A handed-over program's stderr is not a terminal, because the board keeps the end of it. A caller
handing over a program that asks, as `git` does before drawing progress, sets `cmd.Stderr`, such as
to `os.Stderr`, and keeps nothing. `HandOver`'s doc comment says how that stderr reaches the
terminal.

Before `then` runs, the board receives a `HandedBack` through `ReceivingBoard`, to read again what
the program may have changed. Only the tab whose key handed the terminal over receives it, hidden or
not. `EditorCommand(ctx, path)` is the user's editor on a file, ready to hand over.

```go
func (b *board) edit(m *gotermboard.Model) tea.Cmd {
 return m.HandOver(gotermboard.EditorCommand(context.Background(), b.path), func(m *gotermboard.Model, err error, stderr []byte) tea.Cmd {
  if err != nil {
   m.Say("the editor failed: " + gotermboard.LastLine(stderr, err))
  }
  return nil
 })
}

func (b *board) Receive(m *gotermboard.Model, msg tea.Msg) tea.Cmd {
 if _, ok := msg.(gotermboard.HandedBack); ok {
  b.source.Force()
 }
 return nil
}
```

`OpenWindow(name, dir, argv, needs...)` opens `argv` in a new tmux window, which tmux makes current,
while the board keeps running in its own. It checks `dir` and the programs it runs before tmux opens
anything, so a lone argument holding a shell command names the programs it runs in `needs`. Its doc
comment says what it checks and why. Outside tmux it opens nothing and says why.
`OpenWindowBehind` takes the same arguments and leaves the board's window current, for a command
that runs on its own while the board stays in front.

`NvimDiff{Subject, Tabs, Document, Threads}.Write()` writes what nvim's Diffview is handed into a
directory of its own: a script opening a tab for each `NvimDiffTab`, trying each open twice, and a
document and threads file. The `NvimDiffHandover` it returns gives nvim's `Argv`, `Dir` and `Env`,
or `Command` for `HandOver`. `NameWindow` names the tmux window `diff <Subject>` while nvim has it.
nvim listens on `$TMPDIR/prs-diff-<stem>.sock`, so a program in a window named for the subject finds
it. The stem is the subject with each run of characters other than letters, digits, `.`, `_` and
`-` made one `-`, as `LC_ALL=C sed 's/[^A-Za-z0-9._-]\{1,\}/-/g; s/^-*//; s/-*$//'` makes it.
`Write` refuses a subject whose nvim still listens. A socket path longer than a unix socket takes
gets no socket, and the diff opens without one. `Ended(status)` reads each tab Diffview opened none
for, says why nvim showed no diff where its status is `NvimDiffNoDiffview` or `NvimDiffNoTab`, and
removes the files.
`NvimDiffDocumentVariable` and `NvimDiffThreadsVariable` name the variables an nvim config reads,
and `NvimDiffThreadsSchema` is the threads file's JSON Schema, `nvim-diff-threads.schema.json`.

```go
handover, err := gotermboard.NvimDiff{Subject: "widget #13", Tabs: tabs, Document: doc, Threads: threads}.Write()
if err != nil {
 m.Say("the diff did not open: " + err.Error())
 return nil
}
restore := handover.NameWindow()
return m.HandOver(handover.Command(context.Background()), func(m *gotermboard.Model, err error, stderr []byte) tea.Cmd {
 restore()
 var exit *exec.ExitError
 status := 0
 if errors.As(err, &exit) {
  status = exit.ExitCode()
 }
 if ended := handover.Ended(status); ended.NoDiff != "" {
  m.Say(ended.NoDiff)
 }
 return nil
})
```

`OpenClaudeSession(ClaudeSession{On, Dir, Fallback, Brief, Ask, Note, Env})` is a key that opens a
Claude session on a record. Inside tmux it opens in a window named `claude <On>`, and outside tmux
it holds the terminal until it ends. `Brief` says what the record is and asks nothing. `Ask` says
what to do with it, such as a skill to run. Without one the brief asks the session to say what it
would do and wait. With a `Fallback`, a bare clause such as `12 names no one repo`, it then says
where the session runs and why. `Note` is what a person typed for the session, such as at a
`Typed` question the key asked first. It ends the message after a blank line, so the session reads
it last and takes it as the direction. A note never rides in a skill's arguments, because Claude
Code puts every line after a slash command into them. `Env` reaches the session
inside tmux too, through `env`, because a window takes the tmux server's environment. The command
ends in a `ClaudeSessionOutcome` either way, whose `Said` says what came of it. Inside tmux that
is only that the window opened, because tmux answers before claude starts. Outside it, a failed
session's `Said` carries its last stderr line. A `Model` shows `Said` on the footer of the tab showing, then hands the outcome to its
`ReceivingBoard`. `HeldTerminal` says the session held the terminal and ended, so what it changed
is there to read again. A program that draws its own screen shows `Said` itself.
