package profile

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/charmbracelet/huh"
	"github.com/urfave/cli/v3"

	output "github.com/openstatusHQ/cli/internal/cli"
	"github.com/openstatusHQ/cli/internal/config"
	"github.com/openstatusHQ/cli/internal/wizard"
)

// Entry describes one stored workspace profile for display or JSON output.
type Entry struct {
	Name          string `json:"name"`
	Active        bool   `json:"active"`
	WorkspaceName string `json:"workspace_name,omitempty"`
	WorkspaceSlug string `json:"workspace_slug,omitempty"`
	Auth          string `json:"auth"`
	APIURL        string `json:"api_url,omitempty"`
}

func ProfileCmd() *cli.Command {
	return &cli.Command{
		Name:    "profile",
		Aliases: []string{"profiles", "ctx"},
		Usage:   "Manage workspace profiles",
		Description: `Switch between multiple OpenStatus workspaces (e.g. prod and staging)
or pass --profile / -p <name> on any command.

Create a named profile with:
  openstatus -p staging login`,
		Commands: []*cli.Command{
			listCmd(),
			useCmd(),
			removeCmd(),
		},
	}
}

func listCmd() *cli.Command {
	return &cli.Command{
		Name:      "list",
		Aliases:   []string{"ls"},
		Usage:     "List configured workspace profiles",
		UsageText: "openstatus profile list",
		Action: func(ctx context.Context, cmd *cli.Command) error {
			entries, err := LoadEntries()
			if err != nil {
				return err
			}

			if output.IsJSONOutput() {
				return output.PrintJSON(entries)
			}

			if output.IsQuiet() {
				for _, e := range entries {
					fmt.Println(e.Name)
				}
				return nil
			}

			if len(entries) == 0 {
				fmt.Println("No saved profiles found")
				output.PrintHint("Run 'openstatus login' or 'openstatus -p <name> login' to save a workspace login.")
				return nil
			}

			tbl := output.NewTable("Active", "Name", "Workspace", "Auth", "API URL")
			for _, e := range entries {
				marker := ""
				if e.Active {
					marker = "*"
				}
				ws := "—"
				switch {
				case e.WorkspaceName != "" && e.WorkspaceSlug != "":
					ws = fmt.Sprintf("%s (%s)", e.WorkspaceName, e.WorkspaceSlug)
				case e.WorkspaceName != "":
					ws = e.WorkspaceName
				case e.WorkspaceSlug != "":
					ws = e.WorkspaceSlug
				}
				apiURL := e.APIURL
				if apiURL == "" {
					apiURL = "—"
				}
				tbl.AddRow(marker, e.Name, ws, e.Auth, apiURL)
			}
			tbl.Print()
			return nil
		},
	}
}

func useCmd() *cli.Command {
	return &cli.Command{
		Name:      "use",
		Usage:     "Switch the active workspace profile",
		UsageText: "openstatus profile use [<name>]",
		Action: func(ctx context.Context, cmd *cli.Command) error {
			name := strings.TrimSpace(cmd.Args().Get(0))
			profiles, err := config.ListProfiles()
			if err != nil {
				return err
			}

			if name == "" {
				if !wizard.CanPrompt() {
					return output.UsageErrorf("profile name is required.\n\nUsage: openstatus profile use <name>")
				}
				if len(profiles) == 0 {
					return output.NewError(output.KindNotFound, "no saved profiles found. Run 'openstatus login' first")
				}
				active, _ := config.ActiveProfile()
				activeName := active
				if activeName == "" {
					activeName = config.DefaultProfileName
				}
				opts := make([]huh.Option[string], 0, len(profiles))
				for _, p := range profiles {
					label := p
					if meta, _ := config.LoadProfileMeta(p); meta != nil && meta.WorkspaceName != "" {
						label = fmt.Sprintf("%s — %s (%s)", p, meta.WorkspaceName, meta.WorkspaceSlug)
					}
					if p == activeName {
						label += " [active]"
					}
					opts = append(opts, huh.NewOption(label, p))
				}
				name, err = wizard.PickOne("Select a workspace profile", opts)
				if err != nil {
					return err
				}
			}

			if err := config.ValidateProfileName(name); err != nil {
				return output.UsageErrorf("%v", err)
			}
			if !slices.Contains(profiles, name) {
				return output.NewError(output.KindNotFound, "profile %q not found. Run 'openstatus -p %s login' to create it", name, name)
			}

			if err := config.SaveActiveProfile(name); err != nil {
				return err
			}
			config.SetActiveProfileOverride("")

			if output.IsJSONOutput() {
				return output.PrintJSON(struct {
					ActiveProfile string `json:"active_profile"`
				}{ActiveProfile: name})
			}

			if !output.IsQuiet() {
				meta, _ := config.LoadProfileMeta(name)
				if meta != nil && meta.WorkspaceName != "" {
					output.PrintSuccess("Switched active profile to %s (%s)", name, meta.WorkspaceName)
				} else {
					output.PrintSuccess("Switched active profile to %s", name)
				}
			}
			if envProf := os.Getenv("OPENSTATUS_PROFILE"); envProf != "" && envProf != name {
				output.PrintWarning("OPENSTATUS_PROFILE=%s is set and takes priority over this selection until you unset it", envProf)
			}
			return nil
		},
	}
}

func removeCmd() *cli.Command {
	return &cli.Command{
		Name:      "remove",
		Aliases:   []string{"rm", "delete"},
		Usage:     "Remove a saved workspace profile",
		UsageText: "openstatus profile remove <name> [-y]",
		Flags: []cli.Flag{
			&cli.BoolFlag{
				Name:    "yes",
				Aliases: []string{"y"},
				Usage:   "Skip confirmation prompt",
			},
		},
		Action: func(ctx context.Context, cmd *cli.Command) error {
			name := strings.TrimSpace(cmd.Args().Get(0))
			if name == "" {
				return output.UsageErrorf("profile name is required.\n\nUsage: openstatus profile remove <name> [-y]")
			}
			if err := config.ValidateProfileName(name); err != nil {
				return output.UsageErrorf("%v", err)
			}

			profiles, err := config.ListProfiles()
			if err != nil {
				return err
			}
			if !slices.Contains(profiles, name) {
				return output.NewError(output.KindNotFound, "profile %q not found", name)
			}

			if !cmd.Bool("yes") {
				if !wizard.CanPrompt() {
					return output.UsageErrorf("pass --yes to remove profile %q non-interactively", name)
				}
				confirmed := false
				form := huh.NewForm(huh.NewGroup(
					huh.NewConfirm().
						Title(fmt.Sprintf("Remove saved credentials for profile %q?", name)).
						Affirmative("Remove").
						Negative("Cancel").
						Value(&confirmed),
				)).WithTheme(wizard.Theme())
				if err := form.Run(); err != nil {
					return wizard.HandleFormError(err)
				}
				if !confirmed {
					return nil
				}
			}

			if err := config.RemoveProfile(name); err != nil {
				return err
			}
			return output.RenderDeleted(name, fmt.Sprintf("Profile %q removed", name))
		},
	}
}

// LoadEntries inspects configured profiles along with their auth type and saved metadata.
func LoadEntries() ([]Entry, error) {
	names, err := config.ListProfiles()
	if err != nil {
		return nil, err
	}
	active, err := config.ActiveProfile()
	if err != nil {
		return nil, err
	}
	activeName := active
	if activeName == "" {
		activeName = config.DefaultProfileName
	}

	entries := make([]Entry, 0, len(names))
	for _, name := range names {
		e := Entry{
			Name:   name,
			Active: name == activeName,
			Auth:   detectAuthType(name),
		}
		if meta, err := config.LoadProfileMeta(name); err == nil && meta != nil {
			e.WorkspaceName = meta.WorkspaceName
			e.WorkspaceSlug = meta.WorkspaceSlug
			e.APIURL = meta.APIURL
		}
		entries = append(entries, e)
	}
	return entries, nil
}

func detectAuthType(profile string) string {
	if p, err := config.ProfileOAuthPath(profile); err == nil {
		if _, statErr := os.Stat(p); statErr == nil {
			return "oauth"
		}
	}
	if p, err := config.ProfileTokenPath(profile); err == nil {
		if _, statErr := os.Stat(p); statErr == nil {
			return "token"
		}
	}
	return "—"
}
