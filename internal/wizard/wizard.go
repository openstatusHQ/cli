package wizard

import (
	"errors"
	"fmt"
	"strings"

	"github.com/charmbracelet/huh"
	"github.com/charmbracelet/lipgloss"
	"github.com/fatih/color"

	output "github.com/openstatusHQ/cli/internal/cli"
)

func NotEmpty(fieldName string) func(string) error {
	return func(s string) error {
		if strings.TrimSpace(s) == "" {
			return fmt.Errorf("%s cannot be empty", fieldName)
		}
		return nil
	}
}

// Theme returns an OpenStatus-styled huh theme that respects --no-color / NO_COLOR.
func Theme() *huh.Theme {
	if color.NoColor {
		return huh.ThemeBase()
	}
	t := huh.ThemeCharm()
	emerald := lipgloss.Color("#10B981")
	cyan := lipgloss.Color("#06B6D4")
	t.Focused.Title = t.Focused.Title.Foreground(emerald).Bold(true)
	t.Focused.SelectSelector = t.Focused.SelectSelector.Foreground(cyan)
	t.Focused.SelectedOption = t.Focused.SelectedOption.Foreground(emerald)
	t.Focused.FocusedButton = t.Focused.FocusedButton.Background(emerald).Foreground(lipgloss.Color("#000000")).Bold(true)
	return t
}

func HandleFormError(err error) error {
	if errors.Is(err, huh.ErrUserAborted) {
		return output.NewError(output.KindCancelled, "Aborted.")
	}
	return err
}

func BuildSummary(lines [][2]string) string {
	var sb strings.Builder
	for _, line := range lines {
		fmt.Fprintf(&sb, "  %s: %s\n", line[0], line[1])
	}
	return sb.String()
}
