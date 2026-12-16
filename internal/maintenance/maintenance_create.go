package maintenance

import (
	"context"
	"net/http"
	"strings"
	"time"

	"buf.build/gen/go/openstatus/api/connectrpc/gosimple/openstatus/maintenance/v1/maintenancev1connect"
	maintenancev1 "buf.build/gen/go/openstatus/api/protocolbuffers/go/openstatus/maintenance/v1"
	"github.com/urfave/cli/v3"

	"github.com/openstatusHQ/cli/internal/auth"
	output "github.com/openstatusHQ/cli/internal/cli"
	"github.com/openstatusHQ/cli/internal/wizard"
)

func CreateMaintenance(ctx context.Context, client maintenancev1connect.MaintenanceServiceClient, title, message, from, to, pageId string, componentIds []string, notify bool) (*maintenancev1.Maintenance, error) {
	req := &maintenancev1.CreateMaintenanceRequest{
		Title:   title,
		Message: message,
		From:    from,
		To:      to,
		PageId:  pageId,
	}

	if len(componentIds) > 0 {
		req.SetPageComponentIds(componentIds)
	}

	if notify {
		req.SetNotify(true)
	}

	resp, err := client.CreateMaintenance(ctx, req)
	if err != nil {
		return nil, output.FormatError(err, "maintenance", "")
	}

	return resp.GetMaintenance(), nil
}

func CreateMaintenanceWithHTTPClient(ctx context.Context, httpClient *http.Client, apiKey string, title, message, from, to, pageId string, componentIds []string, notify bool) (string, error) {
	client := NewMaintenanceClientWithHTTPClient(httpClient, apiKey)
	m, err := CreateMaintenance(ctx, client, title, message, from, to, pageId, componentIds, notify)
	if err != nil {
		return "", err
	}
	return m.GetId(), nil
}

func GetMaintenanceCreateCmd() *cli.Command {
	return &cli.Command{
		Name:      "create",
		Usage:     "Create a maintenance window",
		UsageText: "openstatus maintenance create --title \"DB Migration\" --message \"Upgrading database\" --from 2026-04-01T10:00:00Z --to 2026-04-01T12:00:00Z --page-id 123",
		Flags: []cli.Flag{
			&cli.StringFlag{
				Name:    "access-token",
				Usage:   "OpenStatus API Access Token",
				Aliases: []string{"t"},
			},
			&cli.StringFlag{
				Name:  "title",
				Usage: "Title of the maintenance",
			},
			&cli.StringFlag{
				Name:  "message",
				Usage: "Message describing the maintenance",
			},
			&cli.StringFlag{
				Name:  "from",
				Usage: "Start time (RFC 3339 or relative, e.g. now, +1h)",
			},
			&cli.StringFlag{
				Name:  "to",
				Usage: "End time (RFC 3339 or relative, e.g. +2h; mutually exclusive with --duration)",
			},
			&cli.StringFlag{
				Name:  "duration",
				Usage: "Maintenance duration from --from, e.g. 90m, 2h (mutually exclusive with --to)",
			},
			&cli.StringFlag{
				Name:  "page-id",
				Usage: "Status page ID to associate with this maintenance",
			},
			&cli.StringFlag{
				Name:  "component-ids",
				Usage: "Comma-separated page component IDs",
			},
			&cli.BoolFlag{
				Name:  "notify",
				Usage: "Notify subscribers about this maintenance",
			},
		},
		Action: func(ctx context.Context, cmd *cli.Command) error {
			apiKey, err := auth.ResolveAccessToken(ctx, cmd)
			if err != nil {
				return err
			}

			if cmd.IsSet("duration") && cmd.IsSet("to") {
				return output.UsageErrorf("--to and --duration are mutually exclusive")
			}

			now := time.Now().UTC()
			var dur time.Duration
			if cmd.IsSet("duration") {
				dur, err = output.ParseDuration(cmd.String("duration"))
				if err != nil {
					return err
				}
			}

			inputs := &createInputs{
				PageID:  cmd.String("page-id"),
				Title:   cmd.String("title"),
				Message: cmd.String("message"),
				From:    cmd.String("from"),
				To:      cmd.String("to"),
				Notify:  cmd.Bool("notify"),
			}

			var fromSet, toSet bool
			var parsedFrom time.Time
			if inputs.From != "" {
				parsedFrom, err = output.ParseRelativeOrRFC3339(inputs.From, now, false)
				if err != nil {
					return err
				}
				inputs.From = parsedFrom.Format(time.RFC3339)
				fromSet = true
				if dur > 0 {
					inputs.To = parsedFrom.Add(dur).Format(time.RFC3339)
					toSet = true
				}
			}
			if inputs.To != "" && dur == 0 {
				base := now
				if fromSet {
					base = parsedFrom
				}
				parsedTo, err := output.ParseRelativeOrRFC3339(inputs.To, base, false)
				if err != nil {
					return err
				}
				inputs.To = parsedTo.Format(time.RFC3339)
				toSet = true
			}
			if ids := cmd.String("component-ids"); ids != "" {
				inputs.ComponentIDs = output.SplitList(ids)
			}

			needsWizard := inputs.Title == "" || inputs.Message == "" ||
				inputs.PageID == "" || (!fromSet && dur == 0) || (dur == 0 && !toSet)

			if needsWizard {
				if !wizard.CanPrompt() {
					if dur > 0 && !fromSet {
						inputs.From = now.Format(time.RFC3339)
						inputs.To = now.Add(dur).Format(time.RFC3339)
					}
					var missing []string
					if inputs.Title == "" {
						missing = append(missing, "--title")
					}
					if inputs.Message == "" {
						missing = append(missing, "--message")
					}
					if inputs.From == "" {
						missing = append(missing, "--from")
					}
					if inputs.To == "" && dur == 0 {
						missing = append(missing, "--to")
					}
					if inputs.PageID == "" {
						missing = append(missing, "--page-id")
					}
					return output.UsageErrorf("missing required flags: %s", strings.Join(missing, ", "))
				}
				inputs, err = runCreateWizard(ctx, apiKey, inputs, dur)
				if err != nil {
					return err
				}
			}

			// Re-read current time after wizard prompts so "now" reflects completion time.
			postNow := time.Now().UTC()
			if !fromSet && inputs.From == "" && dur > 0 {
				inputs.From = postNow.Format(time.RFC3339)
			}
			fromTime, err := output.ParseRelativeOrRFC3339(inputs.From, postNow, false)
			if err != nil {
				return err
			}
			if dur > 0 {
				inputs.To = fromTime.Add(dur).Format(time.RFC3339)
			}
			toTime, err := output.ParseRelativeOrRFC3339(inputs.To, fromTime, false)
			if err != nil {
				return err
			}
			if !toTime.After(fromTime) {
				return output.UsageErrorf("--to must be after --from")
			}
			inputs.From = fromTime.Format(time.RFC3339)
			inputs.To = toTime.Format(time.RFC3339)

			client := NewMaintenanceClient(apiKey)
			s := output.StartSpinner("Creating maintenance...")
			m, err := CreateMaintenance(
				ctx,
				client,
				inputs.Title,
				inputs.Message,
				inputs.From,
				inputs.To,
				inputs.PageID,
				inputs.ComponentIDs,
				inputs.Notify,
			)
			output.StopSpinner(s)
			if err != nil {
				return err
			}

			return renderMaintenanceResult(m, "created")
		},
	}
}
