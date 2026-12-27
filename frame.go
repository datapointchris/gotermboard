package gotermboard

import (
	"slices"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"
	"github.com/datapointchris/gotermboard/terminalcontrol"
	"github.com/datapointchris/gotermstyle"
	"github.com/datapointchris/gotermstyle/tuitheme"
)

// The codes a view colors a cell with, all in ANSI 0-15 so they follow the theme.
const (
	Red     = gotermstyle.CodeRed
	Yellow  = gotermstyle.CodeYellow
	Green   = gotermstyle.CodeGreen
	Cyan    = gotermstyle.CodeCyan
	Blue    = gotermstyle.CodeBlue
	Magenta = gotermstyle.CodeMagenta
	White   = gotermstyle.CodeWhite
	Bold    = gotermstyle.CodeBold

	BoldRed     = "\033[1;91m"
	BoldYellow  = "\033[1;93m"
	BoldGreen   = "\033[1;92m"
	BoldCyan    = "\033[1;96m"
	BoldBlue    = "\033[1;94m"
	BoldMagenta = "\033[1;95m"
	Reverse     = "\033[7m"
)

// columnGap is the two spaces between columns, as go-gh's table printer has them.
const columnGap = "  "

// Cell is text and its color. Ticks says the text follows the clock, as an age does,
// so its changing is no change to the row, though its color changing still is.
type Cell struct {
	Text string
	Code string
	// Role is the TUI theme role the cell draws in, such as syntax.keyword, with Code's
	// attributes over it. A board, its tabs and a Reader resolve it in their live theme wherever
	// they draw the cell, so a reload recolors it. Line.Paint resolves it in the built-in theme.
	Role string
	// Tint is a TUI theme role whose color the cell's background takes, as a diff's added line
	// sits on a green band. Where the role sets no background, its color is faded into the
	// panel's background, so text in any role still reads over it. It resolves at draw time, as
	// Role does.
	Tint  string
	Ticks bool
	// Section says this cell starts the words of a heading, where a Reader's [ and ] land, and
	// how deep the heading sits: 1 is outermost, and 0 is no heading. A heading closes every
	// open one at its depth or deeper, which is the path a Reader's top line draws.
	Section int
	// item says the cell is one of an Items line's, which the draw may leave out.
	item bool
}

// C is a Cell.
func C(text, code string) Cell { return Cell{Text: text, Code: code} }

// Plain says the cell names neither a Code nor a Role, so it draws in the terminal's own text
// color. A caller tinting a Document's uncolored words tests this rather than Code alone.
func (c Cell) Plain() bool { return c.Code == "" && c.Role == "" }

// Ticking is a Cell whose text follows the clock.
func Ticking(text, code string) Cell { return Cell{Text: text, Code: code, Ticks: true} }

// Line is cells drawn one after another.
type Line []Cell

// Text is the line with its colors out.
func (l Line) Text() string {
	var b strings.Builder
	for _, c := range l {
		b.WriteString(c.Text)
	}
	return b.String()
}

// width is the cells the line takes. Cells that count add up, and a line holding any other text is
// measured as one run, because a grapheme can span two cells' texts.
func (l Line) width() int {
	width := 0
	for _, c := range l {
		cells, ok := counted(c.Text)
		if !ok {
			return ansi.StringWidth(l.Text())
		}
		width += cells
	}
	return width
}

// Items is a line of a Group's Below that the draw cuts to the items that fit, ending in
// +N for the rest, rather than letting the screen's edge cut one in half. The width it
// has moves with the side panel, so only the draw knows it. The filter and the change cue
// read every item, shown or not.
func Items(code string, items ...string) Line {
	line := make(Line, 0, len(items))
	for i, item := range items {
		if i < len(items)-1 {
			item += ", "
		}
		line = append(line, Cell{Text: item, Code: code, item: true})
	}
	return line
}

// elided is an Items line within room. Any other line stays whole, for the edge to cut.
func (l Line) elided(room int) Line {
	if len(l) == 0 || !l[0].item || l.width() <= room {
		return l
	}
	more := func(kept int) Line { return Line{l[0].withText("+" + strconv.Itoa(len(l)-kept))} }
	for kept := len(l) - 1; kept > 0; kept-- {
		if l[:kept].width()+more(kept).width() <= room {
			return append(slices.Clone(l[:kept]), more(kept)...)
		}
	}
	return more(0)
}

// cut is the line within width, ending in an ellipsis where anything was cut.
func (l Line) cut(width int) Line {
	if l.width() <= width {
		return l
	}
	if width < 1 {
		return nil
	}
	out := make(Line, 0, len(l))
	room := width
	for _, c := range l {
		if w := ansi.StringWidth(c.Text); w < room {
			out = append(out, c)
			room -= w
			continue
		}
		return append(out, c.withText(ansi.Truncate(c.Text, room, "…")))
	}
	return out
}

// Paint is the line as text in its cells' colors, so a TallyBar can print outside a board. A
// cell's Role draws in the built-in theme.
func (l Line) Paint(pal gotermstyle.Palette) string { return l.paint(pal, builtInTheme) }

// paint is the line as text in its cells' colors, each Role drawn in theme. Each cell's text
// loses its terminal controls before its color goes on.
func (l Line) paint(pal gotermstyle.Palette, theme *tuitheme.Theme) string {
	var b strings.Builder
	for _, c := range l {
		b.WriteString(pal.Paint(c.code(theme), terminalcontrol.Strip(c.Text)))
	}
	return b.String()
}

// withText is a piece of the cell. It copies the whole cell, so a piece keeps every field.
func (c Cell) withText(text string) Cell {
	c.Text = text
	return c
}

// code is what the cell draws in: its Role in theme, then its Code. The role's code leads,
// because it opens with a reset that would undo an attribute set before it.
func (c Cell) code(theme *tuitheme.Theme) string {
	code := c.Code
	if c.Tint != "" {
		code = tintCode(theme, c.Tint) + code
	}
	if c.Role == "" {
		return code
	}
	return theme.Code(c.Role) + code
}

// tintShare is how much of a tint role's color a faded tint holds, in percent, the rest being the
// panel's background.
const tintShare = 25

// tintCode is role's color as a background only: the role's own background where the theme sets
// one, else its color faded into the panel's background. A color held as an ANSI slot has no
// value to fade, and its own background would drown the text, so it tints nothing.
func tintCode(theme *tuitheme.Theme, role string) string {
	style := theme.Style(role)
	if code := style.Bg.BackgroundCode(); code != "" {
		return code
	}
	r, g, b, ok := style.Fg.RGB()
	if !ok {
		return ""
	}
	baseR, baseG, baseB, _ := theme.Style("ui.panel").Bg.RGB()
	fade := func(color, base uint8) int { return (int(color)*tintShare + int(base)*(100-tintShare)) / 100 }
	return "\033[48;2;" + strconv.Itoa(fade(r, baseR)) + ";" + strconv.Itoa(fade(g, baseG)) + ";" + strconv.Itoa(fade(b, baseB)) + "m"
}

// emboldened is a color in bold. The color leads, because each code opens with a reset
// that would undo a bold set before it.
func emboldened(code string) string { return code + Bold }

// emboldened is the line in bold over each cell's own color.
func (l Line) emboldened() Line {
	out := slices.Clone(l)
	for i := range out {
		out[i].Code = emboldened(out[i].Code)
	}
	return out
}

// Column is one column of the table. The last is unpadded, so the screen's edge cuts it
// first, unless a column is marked Cut. Max caps its width, where one long value must not
// take the row.
type Column struct {
	Title string
	// Min holds the column at least this wide, for what a group's Beside fits into.
	Min   int
	Max   int
	Right bool
	// Cut marks the column that holds each row's Cut, so a title can sit before other columns.
	// Every row's and group's Cells fill the columns around it. It is as wide as its widest Cut,
	// within what the other columns leave, and a narrow screen cuts it before them. Only the first
	// column marked past the first counts, because the first holds each row's indent.
	Cut bool
	// NarrowsLast keeps the column's width while a narrow screen can take width from the other
	// columns, for the column that names each row. The others give way first, each down to its
	// Min, so a column that must stay legible sets one.
	NarrowsLast bool
	// gap is the spaces the layout leaves ahead of the column, where Look.Spread deals it more
	// than columnGap's two.
	gap int
}

// spacer is the blank ahead of the column.
func (c Column) spacer() string {
	if c.gap == 0 {
		return columnGap
	}
	return strings.Repeat(" ", c.gap)
}

// start is where column at starts, past the columns ahead of it and their gaps.
func start(columns []Column, widths []int, at int) int {
	sum := 0
	for i := range at {
		sum += widths[i] + len(columns[i+1].spacer())
	}
	return sum
}

// Document is text that lays itself out at a width, for what only the draw can place:
// hanging bullets, tables and boxes of code. Its lines are drawn as they come. It is read once
// per layout, and again after each message a ReceivingBoard receives.
type Document func(width int) []Line

// Row is one line of the table: Cells on the columns, or Span across them.
type Row struct {
	Key string
	// Symbol is a glyph ahead of the row's first cell or its Span, such as the mark of a state.
	Symbol Cell
	Cells  []Cell
	Span   Line
	// WrapLast is the last column as cells of their own colors. It continues on
	// further lines at that column, where a cell in Cells is cut at the screen's edge.
	WrapLast Line
	// CutLast is the last column as cells of their own colors, cut at the screen's edge
	// with an ellipsis as a cell in Cells is. The cut takes its end, so what must show leads.
	CutLast Line
	// Cut is the column marked Column.Cut, as cells of their own colors cut as CutLast is. In a
	// table that marks no column, Cut draws in the last in CutLast's place.
	Cut Line
	// Under is the row's summary, drawn on a └─ row while those are on.
	Under Cell
	// Second is a line the row draws under its first, always. Its first cell sits in the first
	// column under the row's first cell, and the rest draw one after another from the second
	// column, cut at the table's edge. The cursor's row wears its look across both lines. A
	// row's Under draws after it.
	Second Line
	// Paragraph draws the row as prose in place of its cells: wrapped at spaces across the whole
	// table, from the cell after the chevron's, with a blank line above and below that the cursor
	// passes over. Two paragraph rows next to each other share one blank. The cursor keeps every
	// line of it in view, and its Document opens beside Bar under it.
	Paragraph Line
	// Bar runs down a Paragraph row's left edge in the chevron's cell, so prose stands apart from
	// the rows around it. On a row that opens, the chevron takes its place on the first line.
	Bar Cell
	// UnderWhereCut draws Under only where the last column is too narrow for the row's cell
	// there, for a summary that repeats that cell. Only the draw knows the column's width.
	UnderWhereCut bool
	// Detail is what the side panel shows while the cursor is on the row, and what opens
	// under the row. Each cell is a paragraph that wraps. A row holding Detail or a
	// Document draws a chevron in its indent.
	Detail []Cell
	// Document is what opens under the row and the side panel shows, in Detail's place.
	Document Document
	// ReaderTitle heads the Reader enter opens on a tall Document, and the side panel where
	// it draws the Document. Empty, the row's own words head the Reader.
	ReaderTitle string
	// StartsOpen shows the row's Detail or Document under it until a key closes it, so a
	// view can draw its newest entry whole and still fold it to its first line. A row whose
	// Document the side panel draws starts folded while the panel shows, since the panel
	// draws it whole beside the table.
	StartsOpen bool
	// Panel is what the side panel shows in place of both, each line wrapping at spaces
	// with its cells' own colors. Without one, the panel draws the Document.
	Panel Document
	// Text is more the filter matches beyond what the row draws.
	Text string
	// Marked draws MarkGlyph in the row's indent and its first cell in MarkCode. No
	// column moves for it.
	Marked bool
	// Entities is what the row is about, which JumpKey lists and a jump's cursor looks for.
	Entities []EntityRef
	// Fold folds the row with the rows beside it in its group sharing it: two or more in a row draw
	// as the one row the frame's FoldRow makes of them, until RawRowsKey shows the raw rows. Empty
	// folds nothing, and so does a frame with no FoldRow.
	Fold string
	// changed is set while the row wears the change cue.
	changed bool
}

// opens says the row holds text the toggle shows under it.
func (r *Row) opens() bool { return len(r.Detail) > 0 || r.Document != nil }

// lead is what the row takes of the first column ahead of its first cell: the indent at its
// depth, the blank after its chevron, and its Symbol and a space. symbols is the frame's
// SymbolWidth.
func (r *Row) lead(depth, symbols int) int {
	lead := indentOf(depth) + 1
	if w := r.symbolWidth(symbols); w > 0 {
		lead += w + 1
	}
	return lead
}

// symbolWidth is how wide the row's Symbol draws: as wide as its glyph, or as the frame's
// SymbolWidth where that is wider.
func (r *Row) symbolWidth(symbols int) int { return max(textWidth(r.Symbol.Text), symbols) }

// cellRoom is the width the draw gives the row's cell in column at.
func (r *Row) cellRoom(depth, at int, widths []int, symbols int) int {
	if at > 0 {
		return widths[at]
	}
	return max(widths[0]-r.lead(depth, symbols), 1)
}

// showsUnder says the row at depth has a summary to draw at these column widths, in a table whose
// cut column is cut.
func (r *Row) showsUnder(depth int, widths []int, symbols, cut int) bool {
	if r.Under.Text == "" {
		return false
	}
	if !r.UnderWhereCut {
		return true
	}
	last := len(widths) - 1
	if last < 0 || len(r.WrapLast) > 0 || (cut < 0 && len(r.Cut) > 0) {
		return false
	}
	c, ok := cellIn(r.Cells, 0, last, cut)
	return ok && textWidth(c.Text) > r.cellRoom(depth, last, widths, symbols)
}

// cutColumn is the column marked Cut past the first, which holds each row's Cut, and -1 where the
// table marks none.
func cutColumn(columns []Column) int {
	for i := 1; i < len(columns); i++ {
		if columns[i].Cut {
			return i
		}
	}
	return -1
}

// cellIn is the cell of cells that draws in column at, where cells[0] draws in column from and the
// table's cut column is cut. Cells go around the cut column, so it holds none.
func cellIn(cells []Cell, from, at, cut int) (Cell, bool) {
	i := at - from
	switch {
	case cut >= 0 && at == cut:
		return Cell{}, false
	case cut >= 0 && at > cut:
		i--
	}
	if i < 0 || i >= len(cells) {
		return Cell{}, false
	}
	return cells[i], true
}

// panelSource is the row's own text for the side panel: its Panel or else its Document, and
// the Detail that shows where it holds neither.
func (r *Row) panelSource() (Document, []Cell) {
	if r.Panel != nil {
		return r.Panel, r.Detail
	}
	return r.Document, r.Detail
}

// panelDrawsDocument says the side panel draws the row's own Document, which a Panel would
// replace.
func (r *Row) panelDrawsDocument() bool { return r.Panel == nil && r.Document != nil }

// hasPanelText says the side panel has something of the row's own to show.
func (r *Row) hasPanelText() bool {
	authored, cells := r.panelSource()
	return authored != nil || len(cells) > 0
}

// The mark a Marked row draws.
const (
	MarkGlyph = "◆"
	MarkCode  = BoldMagenta
)

// The mark a row naming what the tabs are locked to draws in MarkGlyph's cell, in its place.
const (
	LockGlyph = "●"
	LockCode  = BoldCyan
)

// Group is a header carrying its count, with rows and groups under it.
type Group struct {
	Key   string
	Title Line
	// Count is drawn after the title as " · n", where Counted says to.
	Count   int
	Counted bool
	// Cells draw on the columns past the first, which holds the title, so a group's
	// totals line up with the rows under it.
	Cells []Cell
	// WrapLast is the last column as Row.WrapLast has it.
	WrapLast Line
	// Below are lines drawn under the header whether the group is folded or not. The
	// cursor moves past them as one node.
	Below []Line
	// Span draws whole past the title on the header's line, wrapping under itself, so a
	// long value never sets the first column's width. The cells then take a line of their
	// own beneath it, and Beside sits ahead of them in the first column.
	Span Line
	// Beside is what the first column holds on a Span group's line of cells, under the
	// Span's start. An Items line there is cut to fit.
	Beside Line
	// Under is the group's summary, wrapping on a └─ row under Below while those are on.
	Under Cell
	// Document draws under Below whether the group is folded or not, so a view can open
	// a group's text in place. The cursor moves past it too.
	Document Document
	// Summary is drawn past the title, or past the Span and wrapping with it, while the group
	// is folded.
	Summary Line
	Folded  bool
	// Gap draws a blank line after the group.
	Gap bool
	// Rule draws a thin line after the group, in place of Gap's blank one.
	Rule bool
	// BlankAboveRule draws a blank line between the group's last line and its Rule.
	BlankAboveRule bool
	// BetweenRows draws a blank line and then a rule of this weight between each two of the
	// group's rows, so rows of more than one line read as blocks.
	BetweenRows RuleWeight
	// Tone is the code the group's overline and underline draw in, where not the rule gray.
	Tone string
	// Overline draws a line across the table above the header.
	Overline RuleWeight
	// Underline draws a line across the table under the header, ahead of Below.
	Underline RuleWeight
	// Still keeps the header open with no fold mark, and the cursor passes over it. At
	// the top of a frame it stays on screen with the column titles while the table scrolls.
	Still bool
	// Heading says the title only labels what sits under it, so the filter looks past it.
	Heading bool
	// FilterOnly keeps the group out of the table until a filter is typed, so a search
	// reaches past what a view shows.
	FilterOnly bool
	Rows       []Row
	Groups     []Group
	Detail     []Cell
	// Panel is what the side panel shows in Detail's place, as Row.Panel has it.
	Panel Document
	// Text is more the filter matches beyond what the group draws.
	Text string
	// Entities is what the group is about, as Row.Entities has it.
	Entities []EntityRef
	// changed is set while the header wears the change cue.
	changed bool
}

// panelSource is the group's own text for the side panel. The label and summary the panel
// falls back on repeat what the table already draws, so they are not part of it.
func (g *Group) panelSource() (Document, []Cell) { return g.Panel, g.Detail }

// hasPanelText says the side panel has something of the group's own to show.
func (g *Group) hasPanelText() bool {
	authored, cells := g.panelSource()
	return authored != nil || len(cells) > 0
}

func (g *Group) cursorLands() bool { return !g.Still }

// anyPanelText says a row, or a group the cursor can land on, anywhere in the frame, shown or
// not, has text of its own for the side panel.
func anyPanelText(groups []Group) bool {
	for i := range groups {
		g := &groups[i]
		rowSays := func(r Row) bool { return r.hasPanelText() }
		if (g.cursorLands() && g.hasPanelText()) || slices.ContainsFunc(g.Rows, rowSays) || anyPanelText(g.Groups) {
			return true
		}
	}
	return false
}

// Frame is one screen of a view, before it is laid out to a size.
type Frame struct {
	// Where is the path down to what the screen shows, after the tab's name, such as a customer's
	// name, then "orders". A Model draws it bold as the header's first line, so a person always
	// knows which screen they are on.
	Where []string
	// About says in a sentence what the screen shows, on the header's second line. Empty uses the
	// tab's Purpose.
	About string
	// HeaderHidden leaves the header's where and about lines out, for a screen whose tab line
	// already names it. The line of keys that Go still draws.
	HeaderHidden bool
	Strip        []Line
	// Charts is drawn under the strip at the screen's width, for what has to be laid out at the
	// width it gets, as a chart is. It is handed the screen's height too, so a board can keep it to
	// a share of a short screen. A moving strip leaves it as the frame drew it.
	Charts func(width, height int) []Line
	// ChartsOverColumns is Charts handed the cell at which each of the table's columns starts
	// too, so a chart can line up with the columns under it. It is laid out again whenever the
	// columns move, as opening a group with a longer name moves them. Where both are set, it
	// draws and Charts does not.
	ChartsOverColumns func(width, height int, columnStarts []int) []Line
	Columns           []Column
	Groups            []Group
	// SymbolWidth reserves this many cells for each row's Symbol, so a row with none, or with a
	// narrower one, starts its first cell where the rest do. A board whose Symbol marks only some
	// rows, such as the failed ones, sets it to its glyph's width. Zero keeps each row's own. It
	// counts toward Revision, as Columns and Groups do.
	SymbolWidth int
	// StartAt is the key the cursor starts on. Until that key shows, as on a frame drawn while
	// its reads land, the cursor waits on the first line holding cells, or the last on a
	// TailBoard, past any group with no panel text. With no such line it waits on the first
	// line with text to read. The first frame showing the key moves the cursor to it. These end
	// the wait first, leaving the cursor where it is: any key pressed on the table, a click that
	// moves the cursor, MoveCursorTo, and a frame drawn once every source has read without
	// failing, none still under way.
	StartAt string
	// Revision is a number the board changes whenever Columns or Groups would draw differently
	// from the frame it returned before, a Document's text included. A tick or a read whose frame
	// carries the last frame's Revision keeps the last frame's Columns and Groups, their layout and
	// their change cues, and takes every other field from the new frame. Zero makes no claim, so the
	// frame is laid out as new. A board whose cells show the clock's text leaves it zero.
	Revision uint64
	// FoldRow is the row a fold draws as, made from its rows in order: consecutive rows of one
	// group sharing a Fold. It says what they share and what varies among them, and its cells hold
	// their count and the time from the first to the last where its columns have room, since only
	// the board knows when a row happened. The fold opens in place on enter or space, as a group
	// does, so its own Detail, Document and Panel show only in the side panel, and StartsOpen is
	// not read. Its Entities are what a key on its row acts on, and a lock or a jump finds the fold
	// through its rows. A Key it sets that none of its rows holds keys the fold. Otherwise the fold
	// keeps the key of the fold in the last frame holding one of the same rows, so the key holds as
	// rows join and leave either end. The rows it makes count toward Revision. Without it, no row
	// folds.
	FoldRow func(rows []Row) Row
}

// nodeKind is what one laid-out line of the table is.
type nodeKind int

const (
	nodeGroup nodeKind = iota
	nodeRow
	nodeUnder
	nodeDetail
	nodeDocument
	nodeBlank
	nodeRule
)

// node is one line of the table as folds and the filter leave it.
type node struct {
	kind  nodeKind
	key   string
	depth int
	group *Group
	row   *Row
	cell  Cell
	open  bool
	// toggles says folding or opening the node changes what shows, so it draws a chevron, unless
	// unmarked says the board's Look draws none beside a row.
	toggles  bool
	unmarked bool
	// drawsRows says the table draws a row somewhere under a group, so the group's Summary
	// gives way to the rows and the column titles are of use on its header.
	drawsRows bool
	// wraps says an Under line runs on past the screen's edge, where a row's is cut.
	wraps bool
	// document is what a nodeDocument draws.
	document Document
	// weight is how heavy a nodeRule draws.
	weight RuleWeight
	// column is where an Under line's text or a document starts, where that is not its depth's.
	column int
	// parent is the index of the node this one sits inside, and -1 at the top. A node's Under
	// line and its rule or gap are its own lines, so they sit where it sits.
	parent int
	// pinned says the node and every one before it stay on screen above the table that scrolls.
	pinned bool
	// names says the node scrolls and has words to name what sits inside it, so the sticky band
	// and a reader's path both name it.
	names bool
	// locked says the row names what the tabs are locked to, so it wears LockGlyph.
	locked bool
	// fold is the fold a row node draws, and nil for a row of the frame's own.
	fold *rowFold
	// symbols is the frame's SymbolWidth, which a row's first cell starts past.
	symbols int
	// bar is a Paragraph row's Bar, which its open document draws beside each line.
	bar Cell
}

func (n node) selectable() bool {
	return (n.kind == nodeGroup && n.group.cursorLands()) || n.kind == nodeRow
}

// staysOnScreen says the node can hold its place above a table that scrolls.
func (n node) staysOnScreen() bool {
	return n.kind == nodeBlank || (n.kind == nodeGroup && n.group.Still && n.depth == 0)
}

// foldMark is what a node's chevron cell holds: blank where the toggle would change nothing.
func (n node) foldMark() string {
	switch {
	case !n.toggles || n.unmarked:
		return " "
	case n.open:
		return "▾"
	}
	return "▸"
}

func (n node) wearsCue() bool {
	switch n.kind {
	case nodeGroup:
		return n.group.changed
	case nodeRow:
		return n.row.changed
	}
	return false
}

// display is what the folds, the filter and the toggles leave showing.
type display struct {
	folded map[string]bool
	opened map[string]bool
	under  bool
	filter string
	// lock is what the tabs are locked to, which Tabs and each of its tabs share, and nil
	// outside Tabs.
	lock *tabLock
	// wholePage says this is the entity page, which shows one thing whole, so a lock marks the
	// lines naming what is locked and hides none.
	wholePage bool
	// matched keeps what the filter reads of each row, because one draw walks the rows several
	// times, the clock draws a frame a second, and a row's text can run to pages.
	matched *rowMatches
	// panelShown says the side panel is drawn beside the table.
	panelShown bool
	// raw says RawRowsKey shows the raw rows rather than each fold as one row.
	raw bool
	// rowFolds is every group's folds in the frame.
	rowFolds *frameFolds
	// toggles counts every write to folded, opened and raw, so a kept layout knows it is stale
	// without comparing the maps, which grow to a key a row once every row has been opened.
	toggles uint64
	// everyOpen walks as though every group and fold were open, so a fold key reaches what a
	// folded group hides. Only a copy a fold key walks sets it.
	everyOpen bool
}

// fold, open and showRaw are the only writers of folded, opened and raw.
func (d *display) fold(key string, folded bool) {
	d.folded[key] = folded
	d.toggles++
}

func (d *display) open(key string, opened bool) {
	d.opened[key] = opened
	d.toggles++
}

func (d *display) showRaw(raw bool) {
	d.raw = raw
	d.toggles++
}

// foldsOf is g's folds while the board folds rows.
func (d display) foldsOf(g *Group) []rowFold {
	if d.raw {
		return nil
	}
	return d.rowFolds.in(g)
}

// foldHolding is the key of the fold holding the row keyed key while the board folds rows.
func (d display) foldHolding(key string) (string, bool) {
	if d.raw {
		return "", false
	}
	return d.rowFolds.foldHolding(key)
}

// holdsEveryOpen says a filter or a lock holds every group and fold open.
func (d display) holdsEveryOpen() bool { return d.filter != "" || d.narrowsTo() != nil }

func (d display) isFoldOpen(f *rowFold) bool {
	return d.everyOpen || d.holdsEveryOpen() || d.opened[f.row.Key]
}

// showsFold says the table draws the fold: its row or one of its rows matches the filter, and one
// of its rows names what the lock keeps. Only its rows answer to a lock, as entityLine reads them.
func (d display) showsFold(f *rowFold, held bool) bool {
	matches, kept := d.matches(&f.row), false
	for i := range f.rows {
		matches = matches || d.matches(&f.rows[i])
		kept = kept || d.keepsRow(&f.rows[i], held)
	}
	return matches && kept
}

// namesLock says the row names what the tabs are locked to, or a thing its cover answered.
func (d display) namesLock(r *Row) bool {
	return d.lockedTo() != nil && d.lock.keeps(r.Entities)
}

// rowMatches is each row's answer to the filter and its text lowercased. Answers and the rows
// they belong to are this frame's. The lowercased text is keyed by the text, so a new frame
// whose rows say the same thing lowercases nothing, and it is kept for two frames.
type rowMatches struct {
	filter     string
	answers    map[*Row]bool
	lowered    map[*Row]string
	kept, last map[string]string
}

func newRowMatches() *rowMatches {
	return &rowMatches{answers: map[*Row]bool{}, lowered: map[*Row]string{}, kept: map[string]string{}}
}

func (rm *rowMatches) newFrame() {
	if rm == nil {
		return
	}
	clear(rm.answers)
	clear(rm.lowered)
	rm.last, rm.kept = rm.kept, map[string]string{}
}

func (rm *rowMatches) lowercase(r *Row) string {
	if low, known := rm.lowered[r]; known {
		return low
	}
	text := rowText(r)
	low, known := rm.kept[text]
	if !known {
		if low, known = rm.last[text]; !known {
			low = strings.ToLower(text)
		}
		rm.kept[text] = low
	}
	rm.lowered[r] = low
	return low
}

func (d display) contains(text string) bool {
	return strings.Contains(strings.ToLower(text), strings.ToLower(d.filter))
}

func (d display) matches(r *Row) bool {
	if d.filter == "" {
		return true
	}
	if d.matched == nil {
		return d.contains(rowText(r))
	}
	if d.matched.filter != d.filter {
		d.matched.filter = d.filter
		clear(d.matched.answers)
	}
	got, known := d.matched.answers[r]
	if !known {
		got = strings.Contains(d.matched.lowercase(r), strings.ToLower(d.filter))
		d.matched.answers[r] = got
	}
	return got
}

// rowText is everything of a row the filter reads.
func rowText(r *Row) string {
	var b strings.Builder
	b.WriteString(r.Span.Text() + " " + r.Under.Text + " " + r.Text)
	if len(r.Paragraph) > 0 {
		b.WriteString(" " + r.Paragraph.Text())
	}
	if len(r.CutLast) > 0 {
		b.WriteString(" " + r.CutLast.Text())
	}
	if len(r.Cut) > 0 {
		b.WriteString(" " + r.Cut.Text())
	}
	if len(r.Second) > 0 {
		b.WriteString(" " + r.Second.Text())
	}
	for _, c := range r.Cells {
		b.WriteString(" " + c.Text)
	}
	for _, c := range r.Detail {
		b.WriteString(" " + c.Text)
	}
	return b.String()
}

func (d display) groupMatches(g *Group) bool {
	own := g.Text + " " + g.Under.Text + " " + g.Span.Text() + " " + g.Beside.Text()
	if !g.Heading {
		own += " " + g.Title.Text()
	}
	if d.contains(own) || slices.ContainsFunc(g.Below, func(l Line) bool { return d.contains(l.Text()) }) {
		return true
	}
	for i := range g.Rows {
		if d.matches(&g.Rows[i]) {
			return true
		}
	}
	for _, f := range d.foldsOf(g) {
		if d.matches(&f.row) {
			return true
		}
	}
	for i := range g.Groups {
		if d.groupMatches(&g.Groups[i]) {
			return true
		}
	}
	return false
}

// heldOpen says nothing can fold the group: it is Still, or a filter or a lock holds every
// group open.
func (d display) heldOpen(g *Group) bool { return d.holdsEveryOpen() || g.Still }

// namesLocked says the group itself names what the tabs are locked to, which keeps every line
// under it.
func (d display) namesLocked(g *Group) bool {
	return d.narrowsTo() != nil && d.lock.keeps(g.Entities)
}

// keepsRow says the lock leaves the row: nothing is locked, a group above names it, or the row
// names it, or a thing its cover answered, itself.
func (d display) keepsRow(r *Row, held bool) bool {
	return d.narrowsTo() == nil || held || d.lock.keeps(r.Entities)
}

// lockedTo is what the tabs are locked to, and nil with no lock.
func (d display) lockedTo() *EntityRef {
	if d.lock == nil {
		return nil
	}
	return d.lock.ref
}

// narrowsTo is the lock this table keeps only the lines of, which the entity page never has.
func (d display) narrowsTo() *EntityRef {
	if d.wholePage {
		return nil
	}
	return d.lockedTo()
}

func (d display) isOpen(g *Group) bool {
	if d.everyOpen || d.heldOpen(g) {
		return true
	}
	if folded, set := d.folded[g.Key]; set {
		return !folded
	}
	return !g.Folded
}

// shows says the table draws the group at all.
func (d display) shows(g *Group) bool { return d.showsUnder(g, false) }

// showsUnder is shows for a group whose parent the lock may already keep whole. A lock keeps a
// group that holds a line naming what is locked, as a filter keeps one holding a match.
func (d display) showsUnder(g *Group, held bool) bool {
	locked := d.narrowsTo()
	if locked != nil && !held {
		if _, _, holds := entityLine([]Group{*g}, d.lock.keeps, nil); !holds {
			return false
		}
	}
	if d.filter == "" {
		return !g.FilterOnly || locked != nil
	}
	return d.groupMatches(g)
}

// folds says folding the group changes what shows: it holds a row or a group the table
// draws, and nothing holds it open.
func (d display) folds(g *Group) bool {
	if d.heldOpen(g) {
		return false
	}
	return len(g.Rows) > 0 || slices.ContainsFunc(g.Groups, func(child Group) bool { return d.shows(&child) })
}

// drawsRows says a row sits somewhere under the group, counting only the groups the table
// draws. An empty group under it folds and still draws no row, so this is not folds.
func (d display) drawsRows(g *Group) bool {
	return len(g.Rows) > 0 || slices.ContainsFunc(g.Groups, func(child Group) bool { return d.shows(&child) && d.drawsRows(&child) })
}

func (d display) isRowOpen(r *Row) bool {
	if !r.opens() {
		return false
	}
	if opened, set := d.opened[r.Key]; set {
		return opened
	}
	return r.StartsOpen && (!d.panelShown || !r.panelDrawsDocument())
}

// anyUnder says whether any group, row or fold's row, folded or not, has a summary to draw at these
// column widths. A folded row has no node, so this reads the groups rather than the nodes. folds is
// each group's folds as the board draws them, symbols the frame's SymbolWidth, and cut its cut
// column.
func anyUnder(groups []Group, widths []int, depth int, folds func(*Group) []rowFold, symbols, cut int) bool {
	for i := range groups {
		g := &groups[i]
		hasUnder := func(r Row) bool { return r.showsUnder(depth+1, widths, symbols, cut) }
		foldHasUnder := func(f rowFold) bool { return hasUnder(f.row) }
		if g.Under.Text != "" || slices.ContainsFunc(g.Rows, hasUnder) || slices.ContainsFunc(folds(g), foldHasUnder) ||
			anyUnder(g.Groups, widths, depth+1, folds, symbols, cut) {
			return true
		}
	}
	return false
}

// nodes is what shows of groups on a table this wide, the columns with the gaps the layout
// leaves ahead of them, and the width each column takes for it. Each node is marked with
// whether it stays on screen and whether it names what sits inside it.
func (d display) nodes(groups []Group, columns []Column, width int, look Look, symbols, hint int) ([]node, []Column, []int) {
	nodes := d.walk(groups, 0, -1, false, make([]node, 0, hint))
	for i := range nodes {
		nodes[i].symbols = symbols
	}
	columns, widths := layout(columns, nodes, width, look)
	nodes = withoutHiddenUnders(nodes, widths, cutColumn(columns))
	pinned := true
	for i := range nodes {
		n := &nodes[i]
		pinned = pinned && n.staysOnScreen()
		n.pinned = pinned
		n.names = !pinned && n.holdsNamedLines()
		n.unmarked = n.kind == nodeRow && n.fold == nil && look.NoRowChevrons
	}
	return nodes, columns, widths
}

// withoutHiddenUnders drops each row's Under line that has no summary to draw at these widths.
// No node sits inside an Under line, so a parent never drops, and the nodes after one move up.
func withoutHiddenUnders(nodes []node, widths []int, cut int) []node {
	hidden := func(n node) bool {
		return n.kind == nodeUnder && n.row != nil && !n.row.showsUnder(n.depth, widths, n.symbols, cut)
	}
	if !slices.ContainsFunc(nodes, hidden) {
		return nodes
	}
	kept := make([]node, 0, len(nodes))
	at := make([]int, len(nodes))
	for i, n := range nodes {
		at[i] = len(kept)
		if hidden(n) {
			continue
		}
		if n.parent >= 0 {
			n.parent = at[n.parent]
		}
		kept = append(kept, n)
	}
	return kept
}

// holdsNamedLines says lines can sit inside the node and it has words to name them by. A group
// with none would spend a line of the band on a chevron.
func (n node) holdsNamedLines() bool {
	switch n.kind {
	case nodeGroup:
		return len(groupWords(n.group)) > 0
	case nodeRow:
		return n.open
	}
	return false
}

// walk is the nodes of groups. held says a group above names what is locked, so every line
// under it stays.
func (d display) walk(groups []Group, depth, parent int, held bool, out []node) []node {
	for i := range groups {
		g := &groups[i]
		if !d.showsUnder(g, held) {
			continue
		}
		heldHere := held || d.namesLocked(g)
		open := d.isOpen(g)
		self := len(out)
		out = append(out, node{kind: nodeGroup, key: g.Key, depth: depth, group: g, open: open, toggles: d.folds(g), drawsRows: d.drawsRows(g), parent: parent})
		if d.under && g.Under.Text != "" {
			out = append(out, node{kind: nodeUnder, depth: depth + 1, cell: g.Under, wraps: true, column: spanColumn(depth, g), parent: parent})
		}
		if g.Document != nil {
			column := spanColumn(depth, g)
			if column == 0 {
				column = indentOf(depth + 2)
			}
			out = append(out, node{kind: nodeDocument, depth: depth + 2, document: g.Document, column: column, parent: self})
		}
		if open {
			rows := groupRows{d: d, g: g, held: heldHere}
			folds := d.foldsOf(g)
			for j := 0; j < len(g.Rows); j++ {
				if len(folds) > 0 && folds[0].from == j {
					out = rows.fold(&folds[0], depth+1, self, out)
					j, folds = folds[0].to-1, folds[1:]
					continue
				}
				if r := &g.Rows[j]; d.matches(r) && d.keepsRow(r, heldHere) {
					out = rows.row(r, depth+1, self, out)
				}
			}
			out = d.walk(g.Groups, depth+1, self, heldHere, out)
		}
		switch {
		case g.Rule:
			if g.BlankAboveRule {
				out = append(out, node{kind: nodeBlank, parent: parent})
			}
			out = append(out, node{kind: nodeRule, depth: depth, weight: RuleThin, parent: parent})
		case g.Gap:
			out = append(out, node{kind: nodeBlank, parent: parent})
		}
	}
	return out
}

// groupRows walks one open group's rows and folds. drawn counts the rows it drew, which a
// BetweenRows group rules apart.
type groupRows struct {
	d     display
	g     *Group
	held  bool
	drawn int
}

// ruled is the blank and the rule a BetweenRows group draws ahead of every row past its first.
func (w *groupRows) ruled(parent int, out []node) []node {
	if w.g.BetweenRows != RuleNone && w.drawn > 0 {
		out = append(out, node{kind: nodeBlank, parent: parent}, node{kind: nodeRule, weight: w.g.BetweenRows, parent: parent})
	}
	w.drawn++
	return out
}

// row is a row's node, its summary, and what opens under it. A Paragraph row sits between blank
// lines, sharing the one above with a paragraph row just before it.
func (w *groupRows) row(r *Row, depth, parent int, out []node) []node {
	out = w.ruled(parent, out)
	paragraph := len(r.Paragraph) > 0
	if paragraph && (len(out) == 0 || out[len(out)-1].kind != nodeBlank) {
		out = append(out, node{kind: nodeBlank, parent: parent})
	}
	out = w.rowAndWhatOpens(r, depth, parent, out)
	if paragraph {
		out = append(out, node{kind: nodeBlank, parent: parent})
	}
	return out
}

func (w *groupRows) rowAndWhatOpens(r *Row, depth, parent int, out []node) []node {
	open := w.d.isRowOpen(r)
	self := len(out)
	out = append(out, node{kind: nodeRow, key: r.Key, depth: depth, row: r, open: open, toggles: r.opens(), parent: parent, locked: w.d.namesLock(r)})
	if w.d.under && r.Under.Text != "" {
		out = append(out, node{kind: nodeUnder, depth: depth, row: r, cell: r.Under, column: rowUnderColumn(depth), parent: parent})
	}
	if !open {
		return out
	}
	if r.Document != nil {
		document := node{kind: nodeDocument, depth: depth + 1, document: r.Document, column: indentOf(depth + 1), parent: self}
		if len(r.Paragraph) > 0 {
			document.column, document.bar = paragraphColumn(depth), r.Bar
		}
		return append(out, document)
	}
	for _, c := range r.Detail {
		out = append(out, node{kind: nodeDetail, depth: depth + 1, cell: c, parent: self})
	}
	return out
}

// fold is a fold's row, its summary, and the rows it folds where it is open, one level in.
func (w *groupRows) fold(f *rowFold, depth, parent int, out []node) []node {
	if !w.d.showsFold(f, w.held) {
		return out
	}
	out = w.ruled(parent, out)
	open := w.d.isFoldOpen(f)
	self := len(out)
	out = append(out, node{
		kind: nodeRow, key: f.row.Key, depth: depth, row: &f.row, fold: f, open: open, toggles: !w.d.holdsEveryOpen(),
		parent: parent, locked: w.d.namesLock(&f.row),
	})
	if w.d.under && f.row.Under.Text != "" {
		out = append(out, node{kind: nodeUnder, depth: depth, row: &f.row, cell: f.row.Under, column: rowUnderColumn(depth), parent: parent})
	}
	if !open {
		return out
	}
	for i := range f.rows {
		if r := &f.rows[i]; w.d.matches(r) && w.d.keepsRow(r, w.held) {
			out = w.row(r, depth+1, self, out)
		}
	}
	return out
}

// indentOf is where a depth's text starts, past the pointer's one column.
func indentOf(depth int) int { return 1 + 2*depth }

// rowUnderColumn is where the summary under a row at depth starts, so its └─ sits under the
// row's first cell, past the blank after the chevron.
func rowUnderColumn(depth int) int { return indentOf(depth) + 1 + underMarkWidth }

// paragraphColumn is where a Paragraph row at depth starts its prose: past its Bar in the
// chevron's cell and the blank after it, where a row's Symbol would sit.
func paragraphColumn(depth int) int { return indentOf(depth) + 1 }

// spanColumn is where a Span group's Span starts, and zero for a group with none.
func spanColumn(depth int, g *Group) int {
	if len(g.Span) == 0 {
		return 0
	}
	return indentOf(depth) + 2 + groupLabel(g).width() + len(columnGap)
}

// spanLine is a Span group's Span, then its Summary while the group is folded or draws no row
// under it, as a group with no Span shows its Summary past its title.
func (n node) spanLine() Line {
	if len(n.group.Summary) == 0 || (n.open && n.drawsRows) {
		return n.group.Span
	}
	return slices.Concat(n.group.Span, Line{C(columnGap, "")}, n.group.Summary)
}

// layout is the width each column takes for what shows, within width, and the columns with
// the gaps ahead of them. The last column takes what is left and is never padded, unless
// look spreads the columns and no row or group wraps or cuts a line. A column marked Cut
// takes its widest Cut, and gives way first where the columns are too wide.
func layout(columns []Column, nodes []node, width int, look Look) ([]Column, []int) {
	widths := make([]int, len(columns))
	for i, c := range columns {
		widths[i] = textWidth(c.Title)
	}
	cut := cutColumn(columns)
	lastLines, cuts := false, false
	for _, n := range nodes {
		switch {
		case n.kind == nodeGroup && len(n.group.Cells) > 0:
			widths[0] = max(widths[0], indentOf(n.depth)+2+groupLabel(n.group).width())
			for at := 1; at < len(widths); at++ {
				if c, ok := cellIn(n.group.Cells, 1, at, cut); ok {
					widths[at] = max(widths[at], textWidth(c.Text))
				}
			}
		// A top group's label fills the first column, so the titles or a folded group's
		// summary after it start on the second.
		case n.kind == nodeGroup && n.depth == 0:
			widths[0] = max(widths[0], indentOf(0)+2+groupLabel(n.group).width())
		case n.kind == nodeRow && len(n.row.Cells) > 0:
			for at := range widths {
				if c, ok := cellIn(n.row.Cells, 0, at, cut); ok {
					w := textWidth(c.Text)
					if at == 0 {
						w += n.row.lead(n.depth, n.symbols)
					}
					widths[at] = max(widths[at], w)
				}
			}
			if len(n.row.Second) > 0 {
				widths[0] = max(widths[0], n.row.lead(n.depth, n.symbols)+textWidth(n.row.Second[0].Text))
			}
			if cut >= 0 && len(n.row.Cut) > 0 {
				widths[cut] = max(widths[cut], n.row.Cut.width())
			}
		}
		switch n.kind {
		case nodeRow:
			cuts = cuts || len(n.row.Cut) > 0
			lastLines = lastLines || len(n.row.WrapLast) > 0 || len(n.row.CutLast) > 0
		case nodeGroup:
			lastLines = lastLines || len(n.group.WrapLast) > 0
		}
	}
	for i, c := range columns {
		widths[i] = max(widths[i], c.Min)
		if c.Max > 0 {
			widths[i] = min(widths[i], c.Max)
		}
	}
	order := narrowOrderOf(columns)
	if look.Spread && !lastLines && !cuts {
		return spread(columns, widths, width, order)
	}
	return columns, squeeze(widths, width, cut, lastLines, order)
}

// narrowOrder is which columns a narrow screen narrows last, and how far it takes the others
// first.
type narrowOrder struct {
	// later is the index of each column marked NarrowsLast.
	later []int
	// mins is each column's Min, which the others keep while a later column can still give way.
	mins []int
}

func narrowOrderOf(columns []Column) narrowOrder {
	var order narrowOrder
	for i, c := range columns {
		order.mins = append(order.mins, c.Min)
		if c.NarrowsLast {
			order.later = append(order.later, i)
		}
	}
	return order
}

// spread fills width with the columns at their own widths, dealing what they leave out
// between them a column at a time from the left, so the table ends on its edge rather than
// its last column taking the slack. A column with no title continues the one before it, so
// it keeps columnGap and takes none of the slack. Columns wider than width give way through
// narrowWidest, and the last is cut to what is left.
func spread(columns []Column, widths []int, width int, order narrowOrder) ([]Column, []int) {
	last := len(widths) - 1
	if last < 1 {
		return columns, squeeze(widths, width, -1, false, order)
	}
	used := func() int {
		sum := len(columnGap) * last
		for _, w := range widths {
			sum += w
		}
		return sum
	}
	narrowWidest(widths, func() bool { return used() > width }, order)
	slack := width - used()
	if slack <= 0 {
		widths[last] = max(widths[last]+slack, 0)
		return columns, widths
	}
	var titled []int
	for i := 1; i <= last; i++ {
		if columns[i].Title != "" {
			titled = append(titled, i)
		}
	}
	if len(titled) == 0 {
		return columns, widths
	}
	columns = slices.Clone(columns)
	each, extra := slack/len(titled), slack%len(titled)
	for k, i := range titled {
		columns[i].gap = len(columnGap) + each
		if k < extra {
			columns[i].gap++
		}
	}
	return columns, widths
}

// cutColumnFloor is what a column whose text the screen's edge cuts keeps before the columns
// beside it give way.
const cutColumnFloor = 24

// squeeze fits the columns in width, the last taking what the others leave. Where the table cuts
// a column short of the last, that column keeps its widest Cut while it fits, and otherwise gives
// way first, down to cutColumnFloor. The last column then keeps its own width, or the floor where
// lastLines says a row or group wraps or cuts a line there. With no such column, the last keeps
// the floor. A column marked NarrowsLast gives way only once the others have.
func squeeze(widths []int, width, cut int, lastLines bool, order narrowOrder) []int {
	last := len(widths) - 1
	if last < 0 {
		return widths
	}
	fixed := func() int {
		sum := len(columnGap) * last
		for i, w := range widths[:last] {
			if i != cut {
				sum += w
			}
		}
		return sum
	}
	if cut < 0 || cut == last {
		narrowWidest(widths, func() bool { return fixed()+cutColumnFloor > width }, order, last)
		widths[last] = max(width-fixed(), 0)
		return widths
	}
	lastLeast := widths[last]
	if lastLines {
		lastLeast = max(lastLeast, cutColumnFloor)
	}
	cutLeast := min(widths[cut], cutColumnFloor)
	narrowWidest(widths, func() bool { return fixed()+cutLeast+lastLeast > width }, order, cut, last)
	widths[cut] = max(min(widths[cut], width-fixed()-lastLeast), cutLeast)
	widths[last] = max(width-fixed()-widths[cut], 0)
	return widths
}

// narrowestColumn is as far as narrowWidest takes a column.
const narrowestColumn = 6

// narrowWidest takes a column at a time from the widest of widths but those at kept while over
// holds, stopping once the widest is down to narrowestColumn. Where order names columns to narrow
// last, the others first give way only down to their Min.
func narrowWidest(widths []int, over func() bool, order narrowOrder, kept ...int) {
	if len(order.later) > 0 {
		takeFromWidest(widths, over, slices.Concat(kept, order.later), order.mins)
	}
	takeFromWidest(widths, over, kept, nil)
}

// takeFromWidest narrows the widest column above its floor: its entry in mins, and never less
// than narrowestColumn.
func takeFromWidest(widths []int, over func() bool, kept, mins []int) {
	floor := func(i int) int {
		if i < len(mins) {
			return max(mins[i], narrowestColumn)
		}
		return narrowestColumn
	}
	for over() {
		widest := -1
		for i, w := range widths {
			if !slices.Contains(kept, i) && w > floor(i) && (widest < 0 || w > widths[widest]) {
				widest = i
			}
		}
		if widest < 0 {
			return
		}
		widths[widest]--
	}
}

// groupLabel is the group's title, then its count in the color of the title's first cell.
func groupLabel(g *Group) Line {
	label := slices.Clone(g.Title)
	if g.Counted {
		count := Cell{Text: " · " + strconv.Itoa(g.Count)}
		if len(g.Title) > 0 {
			count.Code, count.Role = g.Title[0].Code, g.Title[0].Role
		}
		label = append(label, count)
	}
	return label
}

// groupWords is the group's label and its Span, for a path to name it by.
func groupWords(g *Group) Line {
	words := groupLabel(g)
	if len(g.Span) > 0 {
		words = append(append(words, C(columnGap, "")), g.Span...)
	}
	return words
}

// fit is text cut to width with an ellipsis, then padded to it.
func fit(text string, width int, right bool) string {
	at := textWidth(text)
	if at > width {
		text = ansi.Truncate(text, width, "…")
		at = textWidth(text)
	}
	pad := strings.Repeat(" ", max(width-at, 0))
	if right {
		return pad + text
	}
	return text + pad
}

// drawn is one laid-out line and the key the cursor lands on there. pinned says it stays
// on screen above the lines that scroll.
type drawn struct {
	text   string
	key    string
	pinned bool
	// whole is a Span group's first line with nothing wrapped away, for the band.
	whole string
	// owners are the first lines of what this line sits inside, outermost first. A node's own
	// lines sit in its parent, so a node holding nothing under it never joins a band.
	owners []string
	// continues says the line is a row's Second, which the cursor keeps in view with the row.
	continues bool
}

// The band holds at most this many lines, and at most this share of what scrolls.
const (
	bandMost     = 5
	bandPerLines = 3
)

// firstLine is the line a node shows in the band, past a group's overline.
func firstLine(lines []drawn, n node) string {
	line := lines[0]
	if n.kind == nodeGroup && n.group.Overline != RuleNone {
		line = lines[1]
	}
	if line.whole != "" {
		return line.whole
	}
	return line.text
}

// drawNode is the lines one node takes, painted from its parts.
func drawNode(p painter, n node, columns []Column, widths []int, width int, cursor string, look cursorLook, wantsTitles bool) []drawn {
	parts := partsOf(n, widths, width)
	lines := drawNodeBody(p, n, parts, columns, widths, width, cursor, look, wantsTitles)
	if parts.overline {
		lines = append([]drawn{{text: n.group.Overline.line(p, width, n.group.Tone)}}, lines...)
	}
	return lines
}

// RuleWeight is how heavy a line across the table is drawn.
type RuleWeight int

// The weights a rule takes. RuleDotted is the lightest, for between rows.
const (
	RuleNone RuleWeight = iota
	RuleThin
	RuleDouble
	RuleDotted
)

// line is the rule a group draws, one column short of width.
func (w RuleWeight) line(p painter, width int, tone string) string {
	return w.across(p, width-1, tone)
}

func (w RuleWeight) across(p painter, n int, tone string) string {
	if tone == "" {
		tone = RuleCode
	}
	glyph := "─"
	switch w {
	case RuleDouble:
		glyph = "═"
	case RuleDotted:
		glyph = "┈"
	}
	return p.cell(C(strings.Repeat(glyph, max(n, 0)), tone))
}

func drawNodeBody(p painter, n node, parts nodeParts, columns []Column, widths []int, width int, cursor string, look cursorLook, wantsTitles bool) []drawn {
	pointer := " "
	selected := n.selectable() && n.key == cursor
	wear := func(lines []drawn) []drawn {
		if selected {
			return look.wear(lines, width)
		}
		return lines
	}
	switch {
	case selected:
		pointer = look.pointer()
	case n.wearsCue():
		pointer = p.cell(C(CueGlyph, CueCode))
	}
	var text string
	switch n.kind {
	case nodeBlank:
		text = ""
	case nodeRule:
		return []drawn{{text: n.weight.line(p, width, "")}}
	case nodeGroup:
		if len(n.group.Span) > 0 {
			return append(wear(spanLines(p, n, parts, pointer, columns, widths, width)), belowLines(p, n, parts, width)...)
		}
		text = pointer + drawGroup(p, n, columns, widths, wantsTitles)
	case nodeRow:
		if len(n.row.Paragraph) > 0 {
			return wear(paragraphLines(p, n, parts, pointer, selected, look))
		}
		text = pointer + drawRow(p, n, columns, widths)
	case nodeUnder:
		return underLines(p, n, parts, width)
	case nodeDetail:
		var lines []drawn
		for _, piece := range parts.pieces {
			lines = append(lines, drawn{text: strings.Repeat(" ", indentOf(n.depth)) + p.cell(n.cell.withText(piece))})
		}
		return lines
	case nodeDocument:
		var lines []drawn
		for _, line := range parts.document {
			lines = append(lines, drawn{text: documentLine(p, n, line, width)})
		}
		return lines
	}
	lines := []drawn{{text: cut(text, width), key: selectableKey(n)}}
	lines = append(lines, continuedLines(p, parts.continued, columns, widths)...)
	if parts.second {
		for i := 1; i < len(lines); i++ {
			lines[i].continues = true
		}
		second := " "
		if selected {
			second = look.pointer()
		}
		lines = append(lines, drawn{text: cut(second+secondLine(p, n, columns, widths), width), continues: true})
	}
	lines = wear(lines)
	if n.kind == nodeGroup {
		lines = append(lines, belowLines(p, n, parts, width)...)
	}
	return lines
}

// secondLine is a row's Second past the pointer's column: its first cell where the row's first
// sits, then the rest from the second column's start.
func secondLine(p painter, n node, columns []Column, widths []int) string {
	second := n.row.Second
	lead := strings.Repeat(" ", n.row.lead(n.depth, n.symbols)-1)
	text := lead + p.cell(second[0].withText(fit(second[0].Text, n.row.cellRoom(n.depth, 0, widths, n.symbols), false)))
	if len(second) == 1 {
		return text
	}
	spacer := columnGap
	if len(columns) > 1 {
		spacer = columns[1].spacer()
	}
	return text + spacer + p.line(second[1:])
}

// underLines is a summary on its └─ row, running on under it where it wraps.
func underLines(p painter, n node, parts nodeParts, width int) []drawn {
	lead := strings.Repeat(" ", indentOf(n.depth)) + "└─ "
	if n.column >= ansi.StringWidth(lead)-indentOf(n.depth) {
		lead = strings.Repeat(" ", n.column-ansi.StringWidth("└─ ")) + "└─ "
	}
	if parts.head {
		return []drawn{{text: cut(lead+p.cell(n.cell), width)}}
	}
	var lines []drawn
	for i, piece := range parts.pieces {
		if i == 1 {
			lead = strings.Repeat(" ", ansi.StringWidth(lead))
		}
		lines = append(lines, drawn{text: lead + p.cell(n.cell.withText(piece))})
	}
	return lines
}

func selectableKey(n node) string {
	if n.selectable() {
		return n.key
	}
	return ""
}

// columnTitles is every title past the first column's, on the shared columns.
func columnTitles(p painter, columns []Column, widths []int) string {
	var b strings.Builder
	for i := 1; i < len(columns); i++ {
		title := columns[i].Title
		if i == len(columns)-1 {
			b.WriteString(columns[i].spacer() + p.bold(title))
			break
		}
		b.WriteString(columns[i].spacer() + p.bold(fit(title, widths[i], columns[i].Right)))
	}
	return b.String()
}

// columnCells draws cells on the columns from one on, cells[0] in column from, around the table's
// cut column. That column draws cutting, and the last draws last where it is set, each fitted to
// its column already. A blank column draws only where something follows it.
func columnCells(p painter, cells []Cell, from int, cutting, last Line, columns []Column, widths []int) string {
	end := len(widths) - 1
	cutAt := cutColumn(columns)
	var b strings.Builder
	blank := ""
	for at := from; at <= end; at++ {
		c, ok := cellIn(cells, from, at, cutAt)
		var text string
		switch {
		case at == cutAt && len(cutting) > 0:
			text = p.line(cutting)
		case at == end && len(last) > 0:
			text = p.line(last)
		case ok && at == end:
			text = p.cell(c.withText(cut(c.Text, widths[at])))
		case ok:
			text = p.cell(c.withText(fit(c.Text, widths[at], columns[at].Right)))
		default:
			blank += columns[at].spacer() + strings.Repeat(" ", widths[at])
			continue
		}
		b.WriteString(blank + columns[at].spacer() + text)
		blank = ""
		if at == cutAt && len(cutting) > 0 {
			blank = strings.Repeat(" ", max(widths[at]-cutting.width(), 0))
		}
	}
	return b.String()
}

// lastColumn is what a row's or group's last column draws on its own line: cutting cut to
// the column with an ellipsis, or the first line wrapped breaks into there.
func lastColumn(wrapped, cutting Line, widths []int) Line {
	if len(widths) == 0 {
		return nil
	}
	room := widths[len(widths)-1]
	if len(cutting) > 0 {
		return cutting.cut(room)
	}
	if pieces := wrapLine(wrapped, room); len(pieces) > 0 {
		return pieces[0]
	}
	return nil
}

// continuedLines paints a wrapping last column's lines past its first, each starting at that
// column.
func continuedLines(p painter, pieces []Line, columns []Column, widths []int) []drawn {
	if len(pieces) == 0 {
		return nil
	}
	indent := strings.Repeat(" ", start(columns, widths, len(widths)-1))
	lines := make([]drawn, 0, len(pieces))
	for _, piece := range pieces {
		lines = append(lines, drawn{text: indent + p.line(piece)})
	}
	return lines
}

// wrapLine breaks a line into lines of at most width, each cell keeping its color.
func wrapLine(line Line, width int) []Line {
	if width < 2 {
		return []Line{line}
	}
	var out []Line
	var current Line
	room := width
	for _, c := range line {
		for text := c.Text; text != ""; {
			w := ansi.StringWidth(text)
			if w <= room {
				current = append(current, c.withText(text))
				room -= w
				break
			}
			current = append(current, c.withText(ansi.Cut(text, 0, room)))
			text = ansi.Cut(text, room, w)
			out = append(out, current)
			current, room = nil, width
		}
	}
	if len(current) > 0 {
		out = append(out, current)
	}
	return out
}

// belowLines are the lines a group keeps under its header, at its title's column.
func belowLines(p painter, n node, parts nodeParts, width int) []drawn {
	lines := make([]drawn, 0, len(parts.below)+1)
	if parts.underline {
		lines = append(lines, drawn{text: n.group.Underline.line(p, width, n.group.Tone)})
	}
	indent := strings.Repeat(" ", indentOf(n.depth)+2)
	for _, line := range parts.below {
		lines = append(lines, drawn{text: ansi.Truncate(indent+p.line(line.elided(width-len(indent))), width, "…")})
	}
	return lines
}

// groupHead is a group's indent and fold mark, then its label as this frame wears it.
func groupHead(n node) (string, Line) {
	label := groupLabel(n.group)
	if n.group.changed {
		label = label.emboldened()
	}
	return strings.Repeat(" ", indentOf(n.depth)-1) + n.foldMark() + " ", label
}

// spanLines is a Span group: its label and Span, wrapping under the Span's start, then
// Beside and the cells on their own line.
func spanLines(p painter, n node, parts nodeParts, pointer string, columns []Column, widths []int, width int) []drawn {
	head, label := groupHead(n)
	column := spanColumn(n.depth, n.group)
	indent := strings.Repeat(" ", column)
	var lines []drawn
	opening := pointer + head + p.line(label) + columnGap
	for i, piece := range parts.span {
		if i == 0 {
			lines = append(lines, drawn{
				text: ansi.Truncate(opening+p.line(piece), width, "…"), key: selectableKey(n),
				whole: ansi.Truncate(opening+p.line(n.spanLine()), width, "…"),
			})
			continue
		}
		lines = append(lines, drawn{text: ansi.Truncate(indent+p.line(piece), width, "…")})
	}
	if !parts.head {
		return lines
	}
	room := max(widths[0]-column, 0)
	beside := n.group.Beside.elided(room)
	first := strings.Repeat(" ", min(column, widths[0])) + ansi.Truncate(p.line(beside), room, "…")
	first += strings.Repeat(" ", max(widths[0]-ansi.StringWidth(first), 0))
	text := first + columnCells(p, n.group.Cells, 1, nil, lastColumn(n.group.WrapLast, nil, widths), columns, widths)
	lines = append(lines, drawn{text: ansi.Truncate(text, width, "…")})
	return append(lines, continuedLines(p, parts.continued, columns, widths)...)
}

func drawGroup(p painter, n node, columns []Column, widths []int, titles bool) string {
	head, label := groupHead(n)
	if len(n.group.Cells) > 0 || len(n.group.WrapLast) > 0 {
		room := max(widths[0]-1-ansi.StringWidth(head), 1)
		painted := ansi.Truncate(p.line(label), room, "…")
		out := head + painted + strings.Repeat(" ", max(room-ansi.StringWidth(painted), 0))
		return out + columnCells(p, n.group.Cells, 1, nil, lastColumn(n.group.WrapLast, nil, widths), columns, widths)
	}
	if n.depth > 0 {
		out := head + p.line(label)
		if (!n.open || n.group.Still) && len(n.group.Summary) > 0 {
			out += "  " + p.line(n.group.Summary)
		}
		return out
	}
	pad := strings.Repeat(" ", max(labelRoom(n, widths), 0))
	out := head + p.line(label) + pad
	switch {
	case titles:
		out += columnTitles(p, columns, widths)
	case !n.open || !n.drawsRows:
		if len(n.group.Summary) > 0 {
			out += columnGap + p.line(n.group.Summary)
		}
	}
	return out
}

// labelRoom is the room left in the first column after a group's label. It is below zero where
// the label is wider than the column.
func labelRoom(n node, widths []int) int {
	head, label := groupHead(n)
	return widths[0] - 1 - ansi.StringWidth(head) - label.width()
}

// rowIndent is the cells ahead of a row's symbol. MarkGlyph and the chevron each take a cell
// of their own, so neither moves a column or takes the symbol's. The chevron sits one cell in
// from its parent's, so the nesting shows, and a blank follows it, as one follows a group's. A
// font that draws the chevron wider than its cell then draws it over the blank, not the text.
func rowIndent(p painter, n node) string {
	return strings.Repeat(" ", indentOf(n.depth)-3) + rowMark(p, n) + n.foldMark() + " "
}

// rowSymbol is a row's Symbol and the blank after it, padded to the frame's SymbolWidth, and
// nothing where neither sets one.
func rowSymbol(p painter, n node) string {
	w := n.row.symbolWidth(n.symbols)
	if w == 0 {
		return ""
	}
	symbol := strings.Repeat(" ", w-textWidth(n.row.Symbol.Text)) + " "
	if n.row.Symbol.Text != "" {
		symbol = p.cell(n.row.Symbol) + symbol
	}
	return symbol
}

// rowMark is the cell before a row's chevron: LockGlyph, MarkGlyph or a blank.
func rowMark(p painter, n node) string {
	switch {
	case n.locked:
		return p.cell(C(LockGlyph, LockCode))
	case n.row.Marked:
		return p.cell(C(MarkGlyph, MarkCode))
	}
	return " "
}

// paragraphLines is a Paragraph row: its prose wrapped beside Bar, which the chevron replaces on
// the first line of a row that opens. Every line past the first continues the row, so the cursor
// keeps them in view with it.
func paragraphLines(p painter, n node, parts nodeParts, pointer string, selected bool, look cursorLook) []drawn {
	r := n.row
	indent := strings.Repeat(" ", indentOf(n.depth)-3)
	bar := " "
	if r.Bar.Text != "" {
		bar = p.cell(r.Bar)
	}
	lines := make([]drawn, 0, len(parts.paragraph))
	for i, piece := range parts.paragraph {
		if r.changed {
			piece = piece.emboldened()
		}
		if i == 0 {
			edge := bar
			if n.toggles && !n.unmarked {
				edge = n.foldMark()
			}
			lines = append(lines, drawn{text: pointer + indent + rowMark(p, n) + edge + " " + p.line(piece), key: selectableKey(n)})
			continue
		}
		lead := " "
		if selected {
			lead = look.pointer()
		}
		lines = append(lines, drawn{text: lead + indent + " " + bar + " " + p.line(piece), continues: true})
	}
	return lines
}

func drawRow(p painter, n node, columns []Column, widths []int) string {
	r := n.row
	indent := rowIndent(p, n)
	if len(r.Cells) == 0 {
		span := r.Span
		if r.changed {
			span = span.emboldened()
		}
		return indent + rowSymbol(p, n) + p.line(span)
	}
	symbol := rowSymbol(p, n)
	first := r.Cells[0].withText(fit(r.Cells[0].Text, r.cellRoom(n.depth, 0, widths, n.symbols), false))
	if r.Marked {
		first.Code, first.Role = MarkCode, ""
	}
	if r.changed {
		first.Code = emboldened(first.Code)
	}
	cutting, cutLast := r.Cut, r.CutLast
	if cut := cutColumn(columns); cut < 0 && len(cutting) > 0 {
		cutting, cutLast = nil, r.Cut
	} else if len(cutting) > 0 {
		cutting = cutting.cut(widths[cut])
	}
	return indent + symbol + p.cell(first) + columnCells(p, r.Cells[1:], 1, cutting, lastColumn(r.WrapLast, cutLast, widths), columns, widths)
}

// wrapWords breaks a line at its line breaks, then at spaces to width, each cell keeping its
// color. A word wider than width is cut.
func wrapWords(line Line, width int) []Line {
	if parts := splitAtLineBreaks(line); len(parts) > 1 {
		var out []Line
		for _, part := range parts {
			out = append(out, wrapWords(part, width)...)
		}
		return out
	}
	if width < 2 || line.width() <= width {
		return []Line{line}
	}
	var out []Line
	var current Line
	room := width
	finish := func() {
		for len(current) > 1 && strings.TrimRight(current[len(current)-1].Text, " ") == "" {
			current = current[:len(current)-1]
		}
		current[len(current)-1].Text = strings.TrimRight(current[len(current)-1].Text, " ")
		out = append(out, current)
		current, room = nil, width
	}
	for _, c := range line {
		for _, word := range strings.SplitAfter(c.Text, " ") {
			if word == "" {
				continue
			}
			text := strings.TrimRight(word, " ")
			if ansi.StringWidth(text) > room && len(current) > 0 {
				finish()
			}
			spaces := word[len(text):]
			for w := ansi.StringWidth(text); w > width; w = ansi.StringWidth(text) {
				out = append(out, Line{c.withText(ansi.Cut(text, 0, width))})
				text = ansi.Cut(text, width, w)
			}
			current = append(current, c.withText(text+spaces))
			room = max(room-ansi.StringWidth(text+spaces), 0)
		}
	}
	if len(current) > 0 {
		finish()
	}
	return out
}

// splitAtLineBreaks cuts a line at each "\n" in its cells. A break reaching the terminal moves
// the cursor to column 0, outside the panel.
func splitAtLineBreaks(line Line) []Line {
	out := []Line{nil}
	for _, c := range line {
		for i, text := range strings.Split(c.Text, "\n") {
			if i > 0 {
				out = append(out, nil)
			}
			if text != "" {
				out[len(out)-1] = append(out[len(out)-1], c.withText(text))
			}
		}
	}
	return out
}

// wrap breaks text at spaces to width, so every line can be painted on its own.
func wrap(text string, width int) []string {
	var out []string
	for _, paragraph := range strings.Split(text, "\n") {
		out = append(out, strings.Split(ansi.Wrap(paragraph, width, "/"), "\n")...)
	}
	return out
}

// TallyBar is one cell per unit counted: done ▰ in green, under way ▱ in yellow, blocked ▱ in
// red and the rest ▱ plain. Its length shows how many there are, and one blocked unit among
// sixty still shows, where a fixed width would round it away. Without color only done is
// filled, so no unfinished unit reads as done. In a WrapLast it keeps every cell however
// narrow the row.
func TallyBar(done, underWay, blocked, rest int) Line {
	cells := func(glyph string, n int) string { return strings.Repeat(glyph, max(n, 0)) }
	return Line{
		C(cells("▰", done), Green),
		C(cells("▱", underWay), Yellow),
		C(cells("▱", blocked), Red),
		C(cells("▱", rest), ""),
	}
}

// RuleCode is the gray a rule draws in, which the terminal palette's theme sets.
const RuleCode = "\033[0;90m"

// lockAnswers is the lock's count of cover answers, and 0 for a table no tabs lock.
func (d display) lockAnswers() int {
	if d.lock == nil {
		return 0
	}
	return d.lock.answers
}
