package markdown

import (
	"strings"

	"github.com/datapointchris/gotermboard/terminalcontrol"
)

// Fence is code as a fenced block named info, which no line of the code can close. Its fence is
// a run of backticks longer than any in the code, and three at the least. The code loses its
// terminal controls before the count, as the renderer strips them before it parses, so no control
// between two runs of backticks joins them into a closing fence once it is drawn. info names the
// block's language or kind, then any words after a space, as DiffFence's does, and the caller
// gives one with no backtick or line break.
func Fence(info, code string) string {
	code = strings.TrimRight(terminalcontrol.Strip(code), "\n")
	longest, run := 0, 0
	for _, r := range code {
		if r == '`' {
			run++
			longest = max(longest, run)
		} else {
			run = 0
		}
	}
	fence := strings.Repeat("`", max(3, longest+1))
	return fence + info + "\n" + code + "\n" + fence
}
