package cmd

import (
	"slices"
	"testing"
)

func Test_CompleteEnumValues(t *testing.T) {
	t.Parallel()

	app := NewApp()
	checkCmd := app.Command("check")
	if checkCmd == nil {
		t.Fatal("check command not found")
	}
	versionCmd := app.Command("version")
	if versionCmd == nil {
		t.Fatal("version command not found")
	}

	// Bash/Zsh: trailing flag before --generate-shell-completion
	vals, ok := completeEnumValues(checkCmd, []string{"check", "example.com", "--sort", "--generate-shell-completion"})
	if !ok || !slices.Equal(vals, []string{"arrival", "latency", "region", "status"}) {
		t.Errorf("check --sort = (%v, %t)", vals, ok)
	}

	// Fish: trailing empty or partial token before --generate-shell-completion
	vals, ok = completeEnumValues(checkCmd, []string{"check", "example.com", "--sort", "", "--generate-shell-completion"})
	if !ok || !slices.Equal(vals, []string{"arrival", "latency", "region", "status"}) {
		t.Errorf("fish empty prefix = (%v, %t)", vals, ok)
	}
	vals, ok = completeEnumValues(checkCmd, []string{"check", "example.com", "--sort", "l", "--generate-shell-completion"})
	if !ok || !slices.Equal(vals, []string{"latency"}) {
		t.Errorf("fish 'l' prefix = (%v, %t)", vals, ok)
	}

	// Unscoped flag on command that does not declare --sort or -X should return false
	if vals, ok := completeEnumValues(versionCmd, []string{"version", "--sort", "--generate-shell-completion"}); ok || len(vals) > 0 {
		t.Errorf("version --sort should not suggest values, got (%v, %t)", vals, ok)
	}
	if vals, ok := completeEnumValues(versionCmd, []string{"version", "-X", "--generate-shell-completion"}); ok || len(vals) > 0 {
		t.Errorf("version -X should not suggest values, got (%v, %t)", vals, ok)
	}

	// Short flag -X on check
	vals, ok = completeEnumValues(checkCmd, []string{"check", "example.com", "-X", "--generate-shell-completion"})
	if !ok || !slices.Contains(vals, "POST") {
		t.Errorf("check -X = (%v, %t)", vals, ok)
	}
}
