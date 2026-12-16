package wizard

import (
	"github.com/charmbracelet/huh"

	output "github.com/openstatusHQ/cli/internal/cli"
)

// CanPrompt reports whether interactive terminal prompts are appropriate.
func CanPrompt() bool {
	return output.IsStdinTerminal() && output.IsStderrTerminal() && !output.IsJSONOutput() && !output.IsQuiet()
}

// CanEdit reports whether launching an interactive $EDITOR on the terminal is safe.
func CanEdit() bool {
	return CanPrompt() && output.IsTerminal()
}

// PickOne shows a filterable select prompt and returns the chosen value.
func PickOne(title string, options []huh.Option[string]) (string, error) {
	var selected string
	form := huh.NewForm(
		huh.NewGroup(
			huh.NewSelect[string]().
				Title(title).
				Options(options...).
				Filtering(true).
				Height(12).
				Value(&selected),
		),
	).WithTheme(Theme())
	if err := form.Run(); err != nil {
		return "", HandleFormError(err)
	}
	return selected, nil
}
