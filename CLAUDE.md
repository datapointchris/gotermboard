# gotermboard — Claude Code instructions

A Go library that Go command-line tools import, shipped as git tags. Its one `main` package,
`cmd/read-markdown`, puts a file on the reader and holds no logic the library lacks.

## Never write the breaking-change trailer in a commit message

The words `BREAKING CHANGE` — either number, colon or not, subject or body — ask the release for a
major. `commit-analyzer-cz` matches them unanchored against the raw message and ORs the result with
the configured major rules, so no config stops it, and it majors even a `fix:` commit.

While the release workflow passes `allow-initial-development-versions: true`, that major is cut as
a minor. The day the module leaves 0.x, the same words cut a major. The module path carries no
`/vN` suffix, so `go get …@latest` cannot see the major, and every caller stays on the old line
while the release looks shipped.

**The ban covers a commit that merely discusses the trailer.** Name it some other way — "that
marker" — and never quote it.

## Every subprocess has one door

The library starts other programs through two functions, so a timeout or an error's wording is
set in one place.

- **`tmux` in `hand_over.go` runs every tmux call the library makes itself.** `OpenWindow`,
  `OpenWindowBehind`, the nvim diff handover's `NameWindow` and `ReadPaneVisibility` reach tmux
  only through it, and it holds `windowTimeout`. `insideTmux` beside it is the one test of
  whether the program runs inside tmux, and `openWindow`, `nameWindow`, `OpenClaudeSession` and
  `ReadPaneVisibility` each ask it.
- **`handOver` runs every program that takes the terminal.** A caller passes `HandOver` the
  command. `usereditor.Command` and `NvimDiffHandover.Command` build the `*exec.Cmd` it is handed,
  and a program that draws no board runs `usereditor.Command` itself. `OpenClaudeSession` hands its
  own command to `handOver` outside tmux.

`exec.LookPath` only looks a program up, so it may be called anywhere.

## Constraints that must not regress

- **A major here is an outage rather than a version**, because the module path carries
  no `/vN` suffix. A breaking change ships as a minor while the module is on 0.x.
- **It knows nothing of what its callers show.** A row, a group and a column are
  generic. A caller's domain words never reach this package, except in the nvim diff
  handover below, whose threads file is the contract its callers share with an nvim config.
- **The nvim diff handover is a contract with every nvim config that reads it.** The
  variables are `PRS_DIFF_DOCUMENT` and `PRS_DIFF_THREADS`, the names an nvim config reads.
  The socket is `$TMPDIR/prs-diff-<stem>.sock`, because a program in a window named for the
  subject, `diff <subject>` or a caller's own such as `explain <subject>`, derives the socket
  from that name. Every other file sits in a directory of its own per handover, so two diffs
  never share one. `nvim-diff-threads.schema.json` is the threads file's shape, and a test
  holds each kind `Write` writes to it.
- **Stored or remote text reaches the terminal only through `terminalcontrol.Strip`**, because
  such text otherwise drives the terminal: OSC 52 sets the clipboard, and CSI hides lines. The
  model strips a board's frame as it reads it, and a document as it lays one out, so the layout
  measures what draws. The painter's `line`, `cell` and `bold` strip again before a color goes
  on. A footer or overlay line paints a caller's string as a cell through the painter rather
  than stripping it by hand. Text that wraps before it draws, as a question and a board's purpose
  do, strips before the wrap, so the wrap measures what draws. A typed line strips each key and
  paste as it enters. So a new place that draws such text paints it through the painter. Key
  hints, a tab's name and a source's name are not stripped, because a program writes them in its
  own code. The stored value keeps its bytes. `terminal_controls_test.go` draws each place.
- **`floortest.Check` presses only `?`, enter, `esc`, `/`, `q` and tab.** Every board already
  binds those keys, so the check forces none on a program. Each further key it asked for would
  force that key on every program that calls it.
- **`floortest.Check` runs each key's commands and hands their messages back before it reads the
  screen.** Bubble Tea keeps I/O out of `Update`. So when enter reads a record, the reader opens
  only once that command answers. The check abandons a command still running after 200 ms, as a
  clock's `tea.Tick` is. A read slower than that fails at enter.
- **Colors come from the TUI theme file through gotermstyle, or ANSI 0–15 without one**, so
  a board follows the terminal's theme. A color named as a theme role reads the file. A color
  given as an ANSI code stays that code.
- **Every cell inside a board paints at draw time through its painter's `line` or `cell`**, so
  a Role resolves in the live theme and a reload recolors it. The palette the painter holds is
  reachable anywhere in the package, so the reload test over every surface holds this, and a
  new surface adds its cell there.
- **A hidden tab starts no read and moves no strip.** It builds a frame only where its board's
  `Receive` calls `Rebuild` on a message every tab is handed. A tab's return draws its last good
  read first, then reads what is due.
- **A board asks tmux before each due read, and sleeps as a hidden tab does while no client shows
  its pane.** The read starts on the answer, so no tick reads straight from a source. A sleeping
  board asks once per its shortest source interval, at least every `asleepAsksWithin`, whether
  or not a read is due. A focus change asks at once and still reaches each board's `Receive`. A
  key, a paste or the pointer wakes the board before it acts. An unread answer counts as shown,
  so a tmux that fails never stops a read. The tabs of a `Tabs` share one `windowWatch`, which
  the `Tabs` asks once per focus change. Only the tab showing hears the answer, so a tab behind
  another stays hidden when the window shows again.
- **No cue or mark moves a column.** A change cue sits in the pointer's column, and a mark
  and a chevron each in a cell of a row's indent, so a table never shifts under the eye.
- **The sticky band covers lines and never moves them,** so the text under it holds still as
  it grows and shrinks.
- **Every piece of a board's look is off in its zero value, and a board that sets none draws
  the default look byte for byte.** Each other board's frames rest on that, so a new piece
  of a look adds nothing until a board sets it.
- **A moving strip redraws only itself.** A beat builds no frame and draws no table, and only
  the tab showing runs one.
- **A draw paints only the nodes the screen cuts, and finds them through the line index.** The
  cursor, the reveal and the sticky band read the index and paint nothing, so a redraw costs
  what the screen shows rather than what the board holds. `table_reference_test.go` keeps the
  whole-table draw, and `TestMain`'s hooks hold every draw, follow and reveal to it byte for
  byte, and `paintHook` holds the lines each node paints to the height the index measured.
