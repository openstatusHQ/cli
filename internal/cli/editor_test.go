package cli_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/openstatusHQ/cli/internal/cli"
)

func Test_EditInEditor(t *testing.T) {
	dir := t.TempDir()
	spacedDir := filepath.Join(dir, "my editor")
	if err := os.MkdirAll(spacedDir, 0o755); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(spacedDir, "fake-editor.sh")
	err := os.WriteFile(script, []byte("#!/bin/sh\nfor a in \"$@\"; do last=\"$a\"; done\nprintf '\\nAdded line\\n' >> \"$last\"\n"), 0o755)
	if err != nil {
		t.Fatal(err)
	}

	t.Run("quoted path with spaces and flag argument", func(t *testing.T) {
		t.Setenv("VISUAL", "")
		t.Setenv("EDITOR", `"`+script+`" --wait`)

		got, err := cli.EditInEditor("Initial", ".md")
		if err != nil {
			t.Fatalf("EditInEditor failed: %v", err)
		}
		if got != "Initial\nAdded line" {
			t.Errorf("got %q, want %q", got, "Initial\nAdded line")
		}
	})

	t.Run("unquoted path with spaces", func(t *testing.T) {
		t.Setenv("VISUAL", "")
		t.Setenv("EDITOR", script)

		got, err := cli.EditInEditor("Initial", ".md")
		if err != nil {
			t.Fatalf("EditInEditor failed: %v", err)
		}
		if got != "Initial\nAdded line" {
			t.Errorf("got %q, want %q", got, "Initial\nAdded line")
		}
	})

	t.Run("unterminated quote errors cleanly", func(t *testing.T) {
		t.Setenv("VISUAL", "")
		t.Setenv("EDITOR", `"unclosed`)
		if _, err := cli.EditInEditor("Initial", ".md"); err == nil {
			t.Fatal("expected error for unterminated quote")
		}
	})
}

func Test_StripEditorComments(t *testing.T) {
	t.Parallel()
	in := "# Summary Heading\r\nRolled back deploy\r\n<!-- ignored instruction -->\r\n    # indented bash comment\r\nAll green"
	got := cli.StripEditorComments(in)
	want := "# Summary Heading\nRolled back deploy\n    # indented bash comment\nAll green"
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
