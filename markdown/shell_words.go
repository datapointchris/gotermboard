package markdown

import (
	"strings"
	"unicode"

	"github.com/alecthomas/chroma/v2"

	"github.com/datapointchris/gotermboard"
)

// The roles of a shell command's name and of a flag passed to it, as nvim-treesitter's bash
// captures name them. chroma's Bash lexer leaves both in Text, beside every other argument.
const (
	shellCommandRole = "syntax.function.call"
	shellFlagRole    = "syntax.variable.parameter"
)

// shellLexers are the lexers whose Text holds each command's words.
var shellLexers = map[string]bool{"Bash": true, "Bash Session": true}

// keywordsBeforeACommand are the keywords that a command follows, as in `then make` or `$(date)`.
var keywordsBeforeACommand = map[string]bool{
	"$(": true, "`": true, "!": true, "{": true, "if": true, "then": true, "else": true,
	"elif": true, "do": true, "while": true, "until": true, "time": true,
}

// shellCells is a shell's tokens as cells. Each command's first word draws in shellCommandRole,
// and each word that opens with a dash in shellFlagRole. A command opens the source, a prompt, a
// line that no backslash carries on from, and the text after a pipe, a list operator, an open
// parenthesis or a keyword such as then. After an assignment such as `FOO=1`, the next word is
// still the command.
func shellCells(tokens []chroma.Token) []gotermboard.Cell {
	var cells []gotermboard.Cell
	atCommand, assigning := true, false
	carriedOn := false
	for i, token := range tokens {
		if token.Type == chroma.Text || token.Type == chroma.TextWhitespace {
			for _, run := range spaceRuns(token.Value) {
				role := codeTextRole
				switch {
				case strings.TrimSpace(run) == "":
					if assigning {
						assigning, atCommand = false, true
					}
					if strings.Contains(run, "\n") && !carriedOn {
						atCommand = true
					}
				case assigning:
				case atCommand:
					role, atCommand = shellCommandRole, false
				case strings.HasPrefix(run, "-"):
					role = shellFlagRole
				}
				if strings.TrimSpace(run) != "" {
					carriedOn = run == `\`
				}
				cells = append(cells, inRole(run, role))
			}
			continue
		}
		value := strings.TrimSpace(token.Value)
		switch {
		case value == "":
		case token.Type == chroma.GenericPrompt:
			atCommand = true
		case token.Type == chroma.NameVariable && atCommand && i+1 < len(tokens) && tokens[i+1].Value == "=":
			assigning, atCommand = true, false
		case token.Type.InCategory(chroma.Keyword):
			atCommand = keywordsBeforeACommand[value]
		case token.Type.InCategory(chroma.Operator), token.Type.InCategory(chroma.Punctuation):
			if strings.ContainsAny(value, "|;&(") {
				atCommand, assigning = true, false
			} else if value != "=" {
				atCommand = false
			}
		case token.Type.InCategory(chroma.Comment):
			atCommand = atCommand || strings.Contains(token.Value, "\n")
		case !assigning:
			atCommand = false
		}
		if value != "" {
			carriedOn = false
		}
		cells = append(cells, inRole(token.Value, tokenRole(token.Type)))
	}
	return cells
}

// spaceRuns is text cut into its runs of space and its runs of anything else, in order.
func spaceRuns(text string) []string {
	var runs []string
	start, inSpace := 0, false
	for at, r := range text {
		space := unicode.IsSpace(r)
		if at > start && space != inSpace {
			runs = append(runs, text[start:at])
			start = at
		}
		inSpace = space
	}
	if start < len(text) {
		runs = append(runs, text[start:])
	}
	return runs
}
