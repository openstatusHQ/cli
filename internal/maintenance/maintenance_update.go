package maintenance

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"time"

	"buf.build/gen/go/openstatus/api/connectrpc/gosimple/openstatus/maintenance/v1/maintenancev1connect"
	maintenancev1 "buf.build/gen/go/openstatus/api/protocolbuffers/go/openstatus/maintenance/v1"
	"github.com/urfave/cli/v3"

	"github.com/openstatusHQ/cli/internal/auth"
	output "github.com/openstatusHQ/cli/internal/cli"
)

func UpdateMaintenance(ctx context.Context, client maintenancev1connect.MaintenanceServiceClient, id, title, message, from, to string, componentIds []string, hasTitle, hasMessage, hasFrom, hasTo, hasComponents bool) (*maintenancev1.Maintenance, error) {
	if id == "" {
		fmt.Fprintln(os.Stderr, "Usage: openstatus maintenance update <maintenance-id> [--title ...] [--message ...] [--from ...] [--to ...]")
		fmt.Fprintln(os.Stderr, "")
		fmt.Fprintln(os.Stderr, "Example: openstatus maintenance update 12345 --title \"Updated title\"")
		return nil, output.UsageErrorf("maintenance ID is required")
	}

	if !hasTitle && !hasMessage && !hasFrom && !hasTo && !hasComponents {
		return nil, output.UsageErrorf("at least one of --title, --message, --from, --to, or --component-ids must be provided")
	}

	req := &maintenancev1.UpdateMaintenanceRequest{
		Id: id,
	}

	if hasTitle {
		req.SetTitle(title)
	}
	if hasMessage {
		req.SetMessage(message)
	}
	if hasFrom {
		req.SetFrom(from)
	}
	if hasTo {
		req.SetTo(to)
	}
	if hasComponents {
		req.SetPageComponentIds(componentIds)
	}

	resp, err := client.UpdateMaintenance(ctx, req)
	if err != nil {
		return nil, output.FormatError(err, "maintenance", id)
	}

	return resp.GetMaintenance(), nil
}

func UpdateMaintenanceWithHTTPClient(ctx context.Context, httpClient *http.Client, apiKey string, id, title, message, from, to string, componentIds []string, hasTitle, hasMessage, hasFrom, hasTo, hasComponents bool) error {
	client := NewMaintenanceClientWithHTTPClient(httpClient, apiKey)
	_, err := UpdateMaintenance(ctx, client, id, title, message, from, to, componentIds, hasTitle, hasMessage, hasFrom, hasTo, hasComponents)
	return err
}

func GetMaintenanceUpdateCmd() *cli.Command {
	return &cli.Command{
		Name:      "update",
		Usage:     "Update a maintenance window",
		UsageText: "openstatus maintenance update <MaintenanceID> [--title \"New title\"] [--message \"New message\"] [--from ...] [--to ...]",
		Flags: []cli.Flag{
			&cli.StringFlag{
				Name:    "access-token",
				Usage:   "OpenStatus API Access Token",
				Aliases: []string{"t"},
			},
			&cli.StringFlag{
				Name:  "title",
				Usage: "New title for the maintenance",
			},
			&cli.StringFlag{
				Name:  "message",
				Usage: "New message for the maintenance",
			},
			&cli.StringFlag{
				Name:  "from",
				Usage: "New start time (RFC 3339 or relative, e.g. now, +1h)",
			},
			&cli.StringFlag{
				Name:  "to",
				Usage: "New end time (RFC 3339 or relative, e.g. +2h)",
			},
			&cli.StringFlag{
				Name:  "component-ids",
				Usage: "Comma-separated page component IDs (replaces existing list)",
			},
		},
		Action: func(ctx context.Context, cmd *cli.Command) error {
			apiKey, err := auth.ResolveAccessToken(ctx, cmd)
			if err != nil {
				return err
			}
			maintenanceId := cmd.Args().Get(0)

			hasTitle := cmd.IsSet("title")
			hasMessage := cmd.IsSet("message")
			hasFrom := cmd.IsSet("from")
			hasTo := cmd.IsSet("to")
			now := time.Now().UTC()
			fromVal := cmd.String("from")
			if hasFrom {
				t, err := output.ParseRelativeOrRFC3339(fromVal, now, false)
				if err != nil {
					return err
				}
				fromVal = t.Format(time.RFC3339)
			}
			toVal := cmd.String("to")
			if hasTo {
				t, err := output.ParseRelativeOrRFC3339(toVal, now, false)
				if err != nil {
					return err
				}
				toVal = t.Format(time.RFC3339)
			}
			componentIds, hasComponents, err := output.ParseIDList("component-ids", cmd.String("component-ids"))
			if err != nil {
				return err
			}

			client := NewMaintenanceClient(apiKey)
			s := output.StartSpinner("Updating maintenance...")
			m, err := UpdateMaintenance(ctx, client, maintenanceId, cmd.String("title"), cmd.String("message"), fromVal, toVal, componentIds, hasTitle, hasMessage, hasFrom, hasTo, hasComponents)
			output.StopSpinner(s)
			if err != nil {
				return err
			}
			return renderMaintenanceResult(m, "updated")
		},
	}
}
