package cli_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/fatih/color"

	"github.com/openstatusHQ/cli/internal/cli"
)

func Test_VisibleWidth(t *testing.T) {
	t.Parallel()

	plain := "hello"
	colored := "\x1b[32m● active\x1b[0m"
	if got := cli.VisibleWidth(plain); got != 5 {
		t.Errorf("VisibleWidth(%q) = %d, want 5", plain, got)
	}
	if got := cli.VisibleWidth(colored); got != 8 {
		t.Errorf("VisibleWidth(%q) = %d, want 8", colored, got)
	}
}

func Test_Truncate(t *testing.T) {
	t.Parallel()

	cases := []struct {
		in   string
		max  int
		want string
	}{
		{"hello", 10, "hello"},
		{"hello", 5, "hello"},
		{"hello world", 6, "hello…"},
		{"héllo wörld", 5, "héll…"},
		{"日本語テスト", 4, "日本語…"},
		{"ab", 1, "a"},
		{"ab", 0, ""},
	}
	for _, tc := range cases {
		if got := cli.Truncate(tc.in, tc.max); got != tc.want {
			t.Errorf("Truncate(%q, %d) = %q, want %q", tc.in, tc.max, got, tc.want)
		}
	}
}

func Test_RenderKeyValueTo(t *testing.T) {
	prev := color.NoColor
	color.NoColor = true
	t.Cleanup(func() { color.NoColor = prev })

	var buf bytes.Buffer
	cli.RenderKeyValueTo(&buf, "Monitor:", [][]string{
		{"ID", "101"},
		{"Endpoint", "https://api.example.com"},
		{"Body", "line1\nline2"},
	})

	out := buf.String()
	for _, want := range []string{
		"Monitor:",
		"  ID        101",
		"  Endpoint  https://api.example.com",
		"  Body      line1\n            line2",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("RenderKeyValueTo output missing %q:\n%s", want, out)
		}
	}
}

func Test_NewTableTo_ANSIAlignment(t *testing.T) {
	prev := color.NoColor
	color.NoColor = false
	t.Cleanup(func() { color.NoColor = prev })

	var buf bytes.Buffer
	tbl := cli.NewTableTo(&buf, "ID", "Status", "Name")
	tbl.AddRow("1", cli.StatusBadge("active"), "API")
	tbl.AddRow("2", "plain", "Web")
	tbl.Print()

	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 3 {
		t.Fatalf("expected 3 lines, got %d:\n%s", len(lines), buf.String())
	}
	// Strip ANSI escapes and verify "API" and "Web" start at the same column.
	w1 := cli.VisibleWidth(strings.Split(lines[1], "API")[0])
	w2 := cli.VisibleWidth(strings.Split(lines[2], "Web")[0])
	if w1 != w2 {
		t.Errorf("column alignment mismatch: row1 width=%d, row2 width=%d\n%s", w1, w2, buf.String())
	}
}

func Test_InitColorSettings(t *testing.T) {
	prev := color.NoColor
	t.Cleanup(func() { color.NoColor = prev })

	cases := []struct {
		name       string
		noColorFlg bool
		env        map[string]string
		wantNoClr  bool
	}{
		{"FORCE_COLOR=1 forces color on", false, map[string]string{"FORCE_COLOR": "1"}, false},
		{"FORCE_COLOR=0 does not force color", false, map[string]string{"FORCE_COLOR": "0"}, true},
		{"FORCE_COLOR=false does not force color", false, map[string]string{"FORCE_COLOR": "false"}, true},
		{"CLICOLOR_FORCE=0 does not force color", false, map[string]string{"CLICOLOR_FORCE": "0"}, true},
		{"NO_COLOR overrides FORCE_COLOR", false, map[string]string{"NO_COLOR": "1", "FORCE_COLOR": "1"}, true},
		{"flag overrides FORCE_COLOR", true, map[string]string{"FORCE_COLOR": "1"}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("NO_COLOR", tc.env["NO_COLOR"])
			t.Setenv("FORCE_COLOR", tc.env["FORCE_COLOR"])
			t.Setenv("CLICOLOR_FORCE", tc.env["CLICOLOR_FORCE"])
			t.Setenv("TERM", "xterm-256color")
			color.NoColor = true
			cli.InitColorSettings(tc.noColorFlg)
			if color.NoColor != tc.wantNoClr {
				t.Errorf("color.NoColor = %t, want %t", color.NoColor, tc.wantNoClr)
			}
		})
	}
}

func Test_FormatHyperlink(t *testing.T) {
	t.Parallel()

	if got := cli.FormatHyperlink("https://openstatus.dev/x", "View", true); got != "\x1b]8;;https://openstatus.dev/x\x1b\\View\x1b]8;;\x1b\\" {
		t.Errorf("valid hyperlink got %q", got)
	}
	for _, unsafe := range []string{
		"https://openstatus.dev/\x1b]0;pwn\x07",
		"javascript:alert(1)",
		"file:///etc/passwd",
		"-flag",
	} {
		if got := cli.FormatHyperlink(unsafe, "View", true); got != "View" {
			t.Errorf("FormatHyperlink(%q) = %q, want plain %q", unsafe, got, "View")
		}
	}
}
