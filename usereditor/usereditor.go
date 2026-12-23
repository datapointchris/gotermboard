// Package usereditor is the editor the user chose: $VISUAL, then $EDITOR, then vi, split on
// spaces, so EDITOR="code --wait" works. No shell reads it. The package imports nothing that
// draws, so a command that opens an editor and shows no board pays for no board.
package usereditor

import (
	"context"
	"os"
	"os/exec"
	"strings"
)

// Args is the user's editor on path, as its words.
func Args(path string) []string {
	command := []string{"vi"}
	for _, variable := range []string{"VISUAL", "EDITOR"} {
		if configured := strings.Fields(os.Getenv(variable)); len(configured) > 0 {
			command = configured
			break
		}
	}
	return append(command, path)
}

// Command runs Args. An editor waits on a person, so ctx is usually context.Background().
func Command(ctx context.Context, path string) *exec.Cmd {
	args := Args(path)
	return exec.CommandContext(ctx, args[0], args[1:]...)
}
