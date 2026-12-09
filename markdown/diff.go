package markdown

import (
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"
	"github.com/charmbracelet/x/ansi"
	"github.com/yuin/goldmark/ast"

	"github.com/datapointchris/gotermboard"
)

// diffLanguage opens the info of a fence holding a unified diff. A second word names the language
// of the lines it changes.
const diffLanguage = "diff"

// The roles of an added line and a removed one: its sign's color, and its row's tint.
const (
	diffAddedRole   = "syntax.diff.plus"
	diffRemovedRole = "syntax.diff.minus"
	diffHunkRole    = "syntax.attribute"
)

// DiffFence is a unified diff as a fenced block whose changed lines are language's code. The
// renderer colors each line as that language and lays each added or removed line on its role's
// tint, as delta draws a diff. Every other markdown reader sees a diff fence, because the
// language is the info's second word. An empty language is a plain diff fence.
func DiffFence(language, diff string) string {
	if language == "" || strings.ContainsAny(language, " `\n") {
		return Fence(diffLanguage, diff)
	}
	return Fence(diffLanguage+" "+language, diff)
}

// languages holds LanguageOf's answer for each file name asked. chroma matches a name against
// every lexer's patterns, so a table of a few hundred edits spent seconds asking again.
var languages sync.Map

// LanguageOf is the language a fence names for the file at path, from its name, or "" where
// no lexer knows the name.
func LanguageOf(path string) string {
	name := filepath.Base(path)
	if known, ok := languages.Load(name); ok {
		return known.(string)
	}
	language := matchLanguage(name)
	languages.Store(name, language)
	return language
}

// LanguageOfSource is LanguageOf's answer for path, else the language that source's shebang
// names, as an editor reads a script with no extension.
func LanguageOfSource(path, source string) string {
	if language := LanguageOf(path); language != "" {
		return language
	}
	first, _, _ := strings.Cut(source, "\n")
	program, ok := strings.CutPrefix(first, "#!")
	if !ok {
		return ""
	}
	words := strings.Fields(program)
	if len(words) == 0 {
		return ""
	}
	program = filepath.Base(words[0])
	if program == "env" {
		program = ""
		for _, word := range words[1:] {
			if !strings.HasPrefix(word, "-") && !strings.Contains(word, "=") {
				program = filepath.Base(word)
				break
			}
		}
	}
	if program == "uv" {
		program = "python"
	}
	return aliasOf(lexerOf(program))
}

// languageOfExtension maps an extension that no chroma lexer claims to the language that an
// editor reads it as.
var languageOfExtension = map[string]string{".bats": "bash", ".gitconfig": "ini"}

// templateSuffixes end a template that renders the file the rest of its name names, as
// gateway.yaml.j2 renders gateway.yaml. chroma reads .tmpl as Cheetah and .tpl as Smarty,
// while a .tmpl or .tpl file is far more often a Go template.
var templateSuffixes = []string{".j2", ".jinja", ".jinja2", ".tmpl", ".tpl"}

func matchLanguage(name string) string {
	extension := filepath.Ext(name)
	if slices.Contains(templateSuffixes, extension) {
		return matchLanguage(strings.TrimSuffix(name, extension))
	}
	if lexer := lexers.Match(name); lexer != nil {
		return aliasOf(lexer)
	}
	return languageOfExtension[extension]
}

// aliasOf names lexer's language as a fence's info does, or is "" for no lexer.
func aliasOf(lexer chroma.Lexer) string {
	if lexer == nil {
		return ""
	}
	if config := lexer.Config(); len(config.Aliases) > 0 {
		return config.Aliases[0]
	} else if config.Name != "" {
		return strings.ToLower(config.Name)
	}
	return ""
}

// fenceInfo is a fenced block's whole info, of which Language reads only the first word.
func fenceInfo(block *ast.FencedCodeBlock, source []byte) string {
	if block.Info == nil {
		return ""
	}
	return string(block.Info.Segment.Value(source))
}

// diffLine is one line of a unified diff: its op, '+', '-', ' ' or '@' for a hunk's header, and
// its text without the op.
type diffLine struct {
	op   byte
	text string
}

func diffLines(source string) []diffLine {
	var lines []diffLine
	for line := range strings.SplitSeq(strings.TrimRight(source, "\n"), "\n") {
		switch {
		case strings.HasPrefix(line, "@@"):
			lines = append(lines, diffLine{op: '@', text: line})
		case line == "":
			lines = append(lines, diffLine{op: ' '})
		case line[0] == '+', line[0] == '-', line[0] == ' ':
			lines = append(lines, diffLine{op: line[0], text: line[1:]})
		default:
			lines = append(lines, diffLine{op: ' ', text: line})
		}
	}
	return lines
}

// diff draws a unified diff as language's code. The old text, its kept and removed lines, and
// the new text, its kept and added lines, each highlight whole, so a string or a comment that
// spans lines colors as it would in the file. A kept line reads as it does in the new text. An
// added or removed line leads with its sign in its role's color, and its row lies on that role's
// tint across the box, wrapped rows included.
func (l *layout) diff(language, source string, first, rest gotermboard.Line, width int) {
	lines := diffLines(source)
	var older, newer []string
	for _, line := range lines {
		switch line.op {
		case '+':
			newer = append(newer, line.text)
		case '-':
			older = append(older, line.text)
		case ' ':
			older, newer = append(older, line.text), append(newer, line.text)
		}
	}
	oldCode, newCode := highlightedEach(language, older), highlightedEach(language, newer)
	bar := gotermboard.Line{inRole("│ ", borderRole)}
	rows := []gotermboard.Line{{inRole("╭─ "+language+" diff", borderRole)}}
	room := width - 2
	atOld, atNew := 0, 0
	for _, line := range lines {
		var code gotermboard.Line
		sign, tint := gotermboard.Cell{Text: "  "}, ""
		switch line.op {
		case '@':
			rows = append(rows, slices.Concat(bar, clipped(gotermboard.Line{inRole(line.text, diffHunkRole)}, room)))
			continue
		case '+':
			code, tint = newCode[atNew], diffAddedRole
			sign = inRole("+ ", diffAddedRole)
			atNew++
		case '-':
			code, tint = oldCode[atOld], diffRemovedRole
			sign = inRole("- ", diffRemovedRole)
			atOld++
		default:
			code = newCode[atNew]
			atOld++
			atNew++
		}
		for _, piece := range codeRows(slices.Concat(gotermboard.Line{sign}, code), room) {
			rows = append(rows, slices.Concat(bar, tinted(piece, tint, room)))
		}
	}
	l.emit(first, rest, append(rows, gotermboard.Line{inRole("╰─", borderRole)}))
}

// highlightedEach is texts as language's code, one line each, highlighted as one source.
func highlightedEach(language string, texts []string) []gotermboard.Line {
	if len(texts) == 0 {
		return nil
	}
	lines := highlighted(language, strings.Join(texts, "\n"))
	for len(lines) < len(texts) {
		lines = append(lines, nil)
	}
	return lines
}

// tinted is line on tint's background, padded to width so the tint runs across the box. An empty
// tint leaves the line as it is.
func tinted(line gotermboard.Line, tint string, width int) gotermboard.Line {
	if tint == "" {
		return line
	}
	out := slices.Clone(line)
	for i := range out {
		out[i].Tint = tint
	}
	if pad := width - ansi.StringWidth(line.Text()); pad > 0 {
		out = append(out, gotermboard.Cell{Text: strings.Repeat(" ", pad), Tint: tint})
	}
	return out
}
