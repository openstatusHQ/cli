package cli

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
)

func resolveEditor() string {
	for _, key := range []string{"VISUAL", "EDITOR"} {
		if v := strings.TrimSpace(os.Getenv(key)); v != "" {
			return v
		}
	}
	if runtime.GOOS == "windows" {
		return "notepad"
	}
	return "vi"
}

// splitEditorCommand splits an editor command string into executable + arguments,
// respecting single quotes, double quotes, and backslash escapes. An exact match
// to a regular file is returned unsplit so unquoted paths with spaces also work.
func splitEditorCommand(raw string) ([]string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, UsageErrorf("no editor configured; set $EDITOR or $VISUAL")
	}
	if info, err := os.Stat(raw); err == nil && !info.IsDir() {
		return []string{raw}, nil
	}

	var (
		args    []string
		cur     strings.Builder
		inToken bool
		quote   rune
		escaped bool
	)
	flush := func() {
		if inToken {
			args = append(args, cur.String())
			cur.Reset()
			inToken = false
		}
	}

	for _, r := range raw {
		if escaped {
			cur.WriteRune(r)
			escaped = false
			inToken = true
			continue
		}
		if quote != 0 {
			switch {
			case r == quote:
				quote = 0
			case r == '\\' && quote == '"':
				escaped = true
			default:
				cur.WriteRune(r)
			}
			inToken = true
			continue
		}
		switch r {
		case '\\':
			escaped = true
			inToken = true
		case '\'', '"':
			quote = r
			inToken = true
		case ' ', '\t', '\n', '\r':
			flush()
		default:
			cur.WriteRune(r)
			inToken = true
		}
	}
	if escaped || quote != 0 {
		return nil, UsageErrorf("invalid $EDITOR command %q: unterminated quote or escape", raw)
	}
	flush()
	if len(args) == 0 {
		return nil, UsageErrorf("no editor configured; set $EDITOR or $VISUAL")
	}
	return args, nil
}

// EditInEditor writes initial content to a temporary file with the given
// extension (e.g. ".md"), opens the user's editor, and returns the resulting text.
func EditInEditor(initial, ext string) (string, error) {
	if ext == "" {
		ext = ".md"
	}
	f, err := os.CreateTemp("", "openstatus-*"+ext)
	if err != nil {
		return "", fmt.Errorf("create temp file: %w", err)
	}
	path := f.Name()
	defer os.Remove(path)

	if _, err := f.WriteString(initial); err != nil {
		f.Close()
		return "", fmt.Errorf("write temp file: %w", err)
	}
	if err := f.Close(); err != nil {
		return "", fmt.Errorf("close temp file: %w", err)
	}

	parts, err := splitEditorCommand(resolveEditor())
	if err != nil {
		return "", err
	}
	cmd := exec.Command(parts[0], append(parts[1:], path)...) //nolint:gosec // G204: launching user-configured $VISUAL/$EDITOR is intentional
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("editor exited with error: %w", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("read edited file: %w", err)
	}
	return strings.TrimSuffix(strings.TrimSuffix(string(data), "\n"), "\r"), nil
}

// StripEditorComments normalizes CRLF newlines and strips full-line HTML
// instruction comments (<!-- ... -->) while preserving Markdown headings and code.
func StripEditorComments(raw string) string {
	normalized := strings.ReplaceAll(raw, "\r\n", "\n")
	var kept []string
	for _, line := range strings.Split(normalized, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "<!--") && strings.HasSuffix(trimmed, "-->") {
			continue
		}
		kept = append(kept, line)
	}
	return strings.TrimSpace(strings.Join(kept, "\n"))
}
