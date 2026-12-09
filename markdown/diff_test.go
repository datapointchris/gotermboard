package markdown

import "testing"

func TestAFileTakesTheLanguageOfWhatItsTemplateRendersOrOfItsShebang(t *testing.T) {
	for _, test := range []struct{ path, source, want string }{
		{"deploy/gateway.yaml.j2", "", "yaml"},
		{"config.toml.tmpl", "", "toml"},
		{"prompt.tmpl", "", ""},
		{"tests/registry.bats", "", "bash"},
		{"bin/deploy", "#!/usr/bin/env bash\nset -euo pipefail\n", "bash"},
		{"bin/report", "#!/usr/bin/env -S uv run --script\n", "python"},
		{"bin/notes", "plain text\n", ""},
	} {
		if got := LanguageOfSource(test.path, test.source); got != test.want {
			t.Errorf("%s = %q, want %q", test.path, got, test.want)
		}
	}
}
