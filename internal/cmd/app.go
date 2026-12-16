package cmd

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"

	"github.com/urfave/cli/v3"

	"github.com/openstatusHQ/cli/internal/api"
	"github.com/openstatusHQ/cli/internal/check"
	output "github.com/openstatusHQ/cli/internal/cli"
	"github.com/openstatusHQ/cli/internal/config"
	"github.com/openstatusHQ/cli/internal/incident"
	"github.com/openstatusHQ/cli/internal/login"
	"github.com/openstatusHQ/cli/internal/maintenance"
	"github.com/openstatusHQ/cli/internal/monitors"
	"github.com/openstatusHQ/cli/internal/notification"
	"github.com/openstatusHQ/cli/internal/privatelocation"
	"github.com/openstatusHQ/cli/internal/profile"
	"github.com/openstatusHQ/cli/internal/run"
	"github.com/openstatusHQ/cli/internal/status"
	"github.com/openstatusHQ/cli/internal/statuspage"
	"github.com/openstatusHQ/cli/internal/statusreport"
	"github.com/openstatusHQ/cli/internal/terraform"
	"github.com/openstatusHQ/cli/internal/version"
	"github.com/openstatusHQ/cli/internal/whoami"
)

func NewApp() *cli.Command {
	app := &cli.Command{
		Name:                       "openstatus",
		Suggest:                    true,
		EnableShellCompletion:      true,
		ShellCompletionCommandName: internalCompletionCmdName,
		Usage:                      "Monitor your services, respond to incidents, and keep your users informed",
		Description: `OpenStatus CLI brings the whole incident lifecycle to your terminal:

  Monitor      Check your endpoints from 28 regions and manage monitors as code
  Respond      Declare incidents, run them to resolution and write the postmortem
  Communicate  Keep your users informed with status reports and maintenance windows

Get started:
  openstatus login                      Log in with your browser
  openstatus check https://openstat.us  Check a URL from every region
  openstatus monitors list              List your monitors
  openstatus incident declare           Declare an incident
  openstatus status-report create       Post a public status update

https://docs.openstatus.dev  |  https://github.com/openstatusHQ/cli/issues/new`,
		Version:        version.Version,
		ExitErrHandler: output.HandleExitError,
		Flags: []cli.Flag{
			&cli.BoolFlag{
				Name:  "json",
				Usage: "Output results as JSON",
			},
			&cli.BoolFlag{
				Name:  "no-color",
				Usage: "Disable colored output",
			},
			&cli.BoolFlag{
				Name:    "quiet",
				Usage:   "Suppress non-error output",
				Aliases: []string{"q"},
			},
			&cli.BoolFlag{
				Name:  "debug",
				Usage: "Enable debug output",
			},
			&cli.StringFlag{
				Name:    "access-token",
				Usage:   "OpenStatus API Access Token",
				Aliases: []string{"t"},
				Sources: cli.EnvVars("OPENSTATUS_API_TOKEN"),
			},
			&cli.StringFlag{
				Name:    "profile",
				Usage:   "Named workspace profile to use",
				Aliases: []string{"p"},
				Sources: cli.EnvVars("OPENSTATUS_PROFILE"),
			},
		},
		Before: func(ctx context.Context, cmd *cli.Command) (context.Context, error) {
			output.SetJSONOutput(cmd.Bool("json"))
			output.SetQuietMode(cmd.Bool("quiet"))
			output.SetDebugMode(cmd.Bool("debug"))
			output.InitColorSettings(cmd.Bool("no-color"))
			if prof := cmd.String("profile"); prof != "" {
				if err := config.ValidateProfileName(prof); err != nil {
					return ctx, output.UsageErrorf("%v", err)
				}
				config.SetActiveProfileOverride(prof)
			} else {
				config.SetActiveProfileOverride("")
			}
			if os.Getenv("OPENSTATUS_API_URL") == "" {
				if active, err := config.ActiveProfile(); err == nil {
					if meta, err := config.LoadProfileMeta(active); err == nil && meta != nil && meta.APIURL != "" {
						if err := api.SetBaseURL(meta.APIURL); err != nil {
							output.PrintWarning("ignoring invalid API URL in profile %q: %v", active, err)
						}
					}
				}
			}
			return ctx, nil
		},
		CustomRootCommandHelpTemplate: rootHelpTemplate,
		Commands: slices.Concat(
			withCategory(categoryMonitor,
				status.StatusCmd(),
				monitors.MonitorsCmd(),
				check.CheckCmd(),
				run.RunCmd(),
				privatelocation.PrivateLocationsCmd(),
			),
			withCategory(categoryRespond,
				incident.IncidentCmd(),
				notification.NotificationCmd(),
			),
			withCategory(categoryCommunicate,
				statuspage.StatusPageCmd(),
				statusreport.StatusReportCmd(),
				maintenance.MaintenanceCmd(),
			),
			withCategory(categoryIaC,
				terraform.TerraformCmd(),
			),
			withCategory(categoryAccount,
				whoami.WhoamiCmd(),
				login.LoginCmd(),
				login.LogoutCmd(),
				profile.ProfileCmd(),
				openCmd(),
			),
			[]*cli.Command{
				versionCmd(),
				completionCmd(),
			},
		),
	}
	handleUsage([]*cli.Command{app})
	attachEnumCompletions(app.Commands)
	trackInvocation(app.Commands)
	return app
}

// trackInvocation records the canonical command path (aliases resolve to the
// full name) for API requests. It hooks each runnable command's Before, which
// urfave/cli runs after its parents' Before hooks and ahead of flag actions and
// the command's own Action, so requests made from any of those carry it.
func trackInvocation(cmds []*cli.Command) {
	for _, c := range cmds {
		trackInvocation(c.Commands)
		if c.Action == nil {
			continue
		}
		before := c.Before
		c.Before = func(ctx context.Context, cmd *cli.Command) (context.Context, error) {
			path := strings.TrimPrefix(cmd.FullName(), cmd.Root().Name+" ")
			api.SetCommand(path)
			output.SetCommandPath(path)
			if before == nil {
				return ctx, nil
			}
			return before(ctx, cmd)
		}
	}
}

func versionCmd() *cli.Command {
	return &cli.Command{
		Name:      "version",
		Usage:     "Print the CLI version",
		UsageText: "openstatus version",
		Action: func(ctx context.Context, cmd *cli.Command) error {
			if output.IsJSONOutput() {
				return output.PrintJSON(struct {
					Version string `json:"version"`
				}{version.Version})
			}
			fmt.Printf("openstatus version %s\n", version.Version)
			return nil
		},
	}
}

func RunApp(app *cli.Command) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go func() {
		<-ctx.Done()
		stop()
		// Second signal: force exit
		sigCh := make(chan os.Signal, 1)
		signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
		<-sigCh
		os.Exit(130)
	}()

	return app.Run(ctx, os.Args)
}
