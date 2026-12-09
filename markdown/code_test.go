package markdown

import (
	"strings"
	"testing"
)

func TestHighlightedCodeGivesEachWordTheRoleOfItsKindAndNoneTheRawBlocks(t *testing.T) {
	for _, test := range []struct {
		language, source string
		want             map[string]string
	}{
		{"go", `x := fmt.Sprintf("%d", n); return x, nil`, map[string]string{
			"x": "syntax.variable", "Sprintf": "syntax.function", "nil": "syntax.constant.builtin",
		}},
		{"bash", "FOO=1 git commit --message \"x\" | jq -r .a && cd /tmp\nsudo systemctl restart x \\\n  --now", map[string]string{
			"git": shellCommandRole, "commit": codeTextRole, "--message": shellFlagRole, "jq": shellCommandRole,
			"-r": shellFlagRole, "sudo": shellCommandRole, "systemctl": codeTextRole, "--now": shellFlagRole,
		}},
		{"yaml", "name: board", map[string]string{"name": "syntax.tag", "board": "syntax.string"}},
	} {
		roles := map[string]string{}
		for _, line := range highlighted(test.language, test.source) {
			for _, cell := range line {
				if cell.Role == blockRole {
					t.Errorf("%s: %q draws as a raw block, which many themes color as a string", test.language, cell.Text)
				}
				roles[strings.TrimSpace(cell.Text)] = cell.Role
			}
		}
		for word, role := range test.want {
			if roles[word] != role {
				t.Errorf("%s: %q draws in %q, want %q", test.language, word, roles[word], role)
			}
		}
	}
}
