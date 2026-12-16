package cli

import (
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"
	"unicode/utf8"

	"github.com/charmbracelet/lipgloss"
	"github.com/fatih/color"
	"github.com/rodaine/table"
)

// VisibleWidth returns the rendered terminal column width of s, ignoring ANSI
// escape sequences and handling multi-byte runes.
func VisibleWidth(s string) int {
	return lipgloss.Width(s)
}

// Truncate shortens s to at most maxRunes runes, appending "…" if truncated.
func Truncate(s string, maxRunes int) string {
	if maxRunes <= 0 {
		return ""
	}
	if utf8.RuneCountInString(s) <= maxRunes {
		return s
	}
	runes := []rune(s)
	if maxRunes == 1 {
		return string(runes[:1])
	}
	return string(runes[:maxRunes-1]) + "…"
}

// NewTable returns a rodaine/table configured with consistent OpenStatus
// styling and ANSI-aware column width calculation.
func NewTable(columns ...any) table.Table {
	headerFmt := color.New(color.FgCyan, color.Bold, color.Underline).SprintfFunc()
	columnFmt := color.New(color.FgYellow).SprintfFunc()
	tbl := table.New(columns...)
	tbl.WithWidthFunc(VisibleWidth).
		WithHeaderFormatter(headerFmt).
		WithFirstColumnFormatter(columnFmt)
	return tbl
}

// NewTableTo returns a styled table writing to w.
func NewTableTo(w io.Writer, columns ...any) table.Table {
	tbl := NewTable(columns...)
	tbl.WithWriter(w)
	return tbl
}

// RenderKeyValue prints a titled key-value block to stdout.
func RenderKeyValue(title string, rows [][]string) {
	RenderKeyValueTo(os.Stdout, title, rows)
}

// RenderKeyValueTo prints a titled key-value block to w with aligned, dimmed
// labels and clean multi-line indentation.
func RenderKeyValueTo(w io.Writer, title string, rows [][]string) {
	if title != "" {
		fmt.Fprintln(w, Bold(title))
	}
	if len(rows) == 0 {
		return
	}

	maxLabel := 0
	for _, r := range rows {
		if len(r) == 0 {
			continue
		}
		if l := VisibleWidth(r[0]); l > maxLabel {
			maxLabel = l
		}
	}

	dim := color.New(color.Faint).SprintFunc()
	indent := strings.Repeat(" ", maxLabel+4)

	for _, r := range rows {
		if len(r) < 2 {
			continue
		}
		label := r[0]
		val := r[1]
		pad := strings.Repeat(" ", maxLabel-VisibleWidth(label))
		labelText := label + pad
		if !color.NoColor {
			labelText = dim(labelText)
		}
		lines := strings.Split(val, "\n")
		fmt.Fprintf(w, "  %s  %s\n", labelText, lines[0])
		for _, extra := range lines[1:] {
			fmt.Fprintf(w, "%s%s\n", indent, extra)
		}
	}
}

// StatusBadge formats a status string with a semantic dot and color.
func StatusBadge(status string) string {
	label := "● " + status
	switch status {
	case "active", "resolved", "operational", "completed", "pass", "success":
		return color.GreenString(label)
	case "degraded", "mitigated", "identified", "in_progress", "minor":
		return color.YellowString(label)
	case "monitoring", "scheduled":
		return color.CyanString(label)
	case "partial_outage", "major":
		return color.MagentaString(label)
	case "critical":
		return color.New(color.FgRed, color.Bold).Sprint(label)
	case "error", "open", "investigating", "major_outage", "fail":
		return color.RedString(label)
	case "canceled", "unknown":
		return color.New(color.Faint).Sprint(label)
	default:
		return label
	}
}

// PrintSuccess prints a confirmation line to stdout.
func PrintSuccess(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	if !color.NoColor {
		fmt.Println(color.GreenString("✓ ") + msg)
		return
	}
	fmt.Println(msg)
}

// PrintWarning prints a warning line to stderr.
func PrintWarning(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	if !color.NoColor {
		fmt.Fprintln(os.Stderr, color.YellowString("⚠ Warning:")+" "+msg)
		return
	}
	fmt.Fprintln(os.Stderr, "Warning: "+msg)
}

// PrintHint prints a secondary next-step hint to stdout.
func PrintHint(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	if !color.NoColor {
		fmt.Println(color.New(color.Faint).Sprint(msg))
		return
	}
	fmt.Println(msg)
}

// PrintStderrHint prints a secondary hint to stderr so stdout stays clean.
func PrintStderrHint(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	if !color.NoColor {
		fmt.Fprintln(os.Stderr, color.New(color.Faint).Sprint(msg))
		return
	}
	fmt.Fprintln(os.Stderr, msg)
}

// PaginationHint prints a pagination hint to stderr.
func PaginationHint(format string, args ...any) {
	PrintStderrHint(format, args...)
}

// Hyperlink wraps label in an OSC 8 terminal hyperlink pointing to target
// when stdout is a color-enabled terminal and target is a safe HTTP(S) URL.
func Hyperlink(target, label string) string {
	return FormatHyperlink(target, label, IsTerminal() && !color.NoColor)
}

// FormatHyperlink wraps label in an OSC 8 terminal hyperlink when enabled and
// target is a sanitized http/https URL.
func FormatHyperlink(target, label string, enabled bool) string {
	if label == "" {
		label = target
	}
	if !enabled || !isSafeHTTPURL(target) {
		return label
	}
	return fmt.Sprintf("\x1b]8;;%s\x1b\\%s\x1b]8;;\x1b\\", target, label)
}

func isSafeHTTPURL(raw string) bool {
	if raw == "" || strings.HasPrefix(raw, "-") {
		return false
	}
	for _, r := range raw {
		if r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f) {
			return false
		}
	}
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	return (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}
