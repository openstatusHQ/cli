package cli_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/openstatusHQ/cli/internal/cli"
)

func Test_EditInEditor(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "fake-editor.sh")
	err := os.WriteFile(script, []byte("#!/bin/sh\nprintf '\\nAdded line\\n' >> \"$1\"\n"), 0o755)
	if err != nil {
		t.Fatal(err)
	}

	t.Setenv("VISUAL", "")
	t.Setenv("EDITOR", script)

	got, err := cli.EditInEditor("Initial", ".md")
	if err != nil {
		t.Fatalf("EditInEditor failed: %v", err)
	}
	if got != "Initial\nAdded line" {
		t.Errorf("got %q, want %q", got, "Initial\nAdded line")
	}
}

func Test_StripEditorComments(t *testing.T) {
	t.Parallel()
	in := "# Enter note below\nRolled back deploy\n# another comment\nAll green"
	got := cli.StripEditorComments(in)
	if got != "Rolled back deploy\nAll green" {
		t.Errorf("got %q", got)
	}
}
