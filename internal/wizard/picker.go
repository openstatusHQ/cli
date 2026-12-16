package wizard

import (
	"github.com/charmbracelet/huh"

	output "github.com/openstatusHQ/cli/internal/cli"
)

// CanPrompt reports whether interactive prompts are appropriate for the current invocation.
func CanPrompt() bool {
	return output.IsStdinTerminal() && !output.IsJSONOutput() && !output.IsQuiet()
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
