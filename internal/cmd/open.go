package cmd

import (
	"context"
	"strings"

	"github.com/urfave/cli/v3"

	output "github.com/openstatusHQ/cli/internal/cli"
	"github.com/openstatusHQ/cli/internal/config"
	"github.com/openstatusHQ/cli/internal/whoami"
)

func openCmd() *cli.Command {
	return &cli.Command{
		Name:      "open",
		Usage:     "Open OpenStatus dashboard or docs in your browser",
		UsageText: "openstatus open [dashboard|docs]",
		Description: `Launch the OpenStatus web dashboard (for the active profile workspace, if known)
or documentation in your default browser.`,
		ShellComplete: func(ctx context.Context, cmd *cli.Command) {
			for _, t := range []string{"dashboard", "docs"} {
				_, _ = cmd.Root().Writer.Write([]byte(t + "\n"))
			}
		},
		Action: func(ctx context.Context, cmd *cli.Command) error {
			target := strings.ToLower(strings.TrimSpace(cmd.Args().Get(0)))
			var urlStr string
			switch target {
			case "", "dashboard", "app":
				slug := ""
				if p, err := config.ActiveProfile(); err == nil {
					if meta, err := config.LoadProfileMeta(p); err == nil && meta != nil {
						slug = meta.WorkspaceSlug
					}
				}
				urlStr = output.DashboardResourceURL(slug, "", "")
			case "docs", "doc":
				urlStr = output.DocsURL
			default:
				return output.UsageErrorf("unknown target %q: must be dashboard or docs", target)
			}
			if output.IsJSONOutput() {
				if err := output.PrintJSON(struct {
					URL string `json:"url"`
				}{URL: urlStr}); err != nil {
					return err
				}
				return whoami.OpenURL(urlStr)
			}
			return whoami.OpenURL(urlStr)
		},
	}
}
