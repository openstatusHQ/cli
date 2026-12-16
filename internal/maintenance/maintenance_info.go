package maintenance

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"strings"

	"buf.build/gen/go/openstatus/api/connectrpc/gosimple/openstatus/maintenance/v1/maintenancev1connect"
	maintenancev1 "buf.build/gen/go/openstatus/api/protocolbuffers/go/openstatus/maintenance/v1"
	"github.com/charmbracelet/huh"
	"github.com/urfave/cli/v3"

	"github.com/openstatusHQ/cli/internal/api"
	"github.com/openstatusHQ/cli/internal/auth"
	output "github.com/openstatusHQ/cli/internal/cli"
	"github.com/openstatusHQ/cli/internal/wizard"
)

type maintenanceDetail struct {
	ID         string   `json:"id"`
	Title      string   `json:"title"`
	Message    string   `json:"message"`
	Status     string   `json:"status"`
	From       string   `json:"from"`
	To         string   `json:"to"`
	PageID     string   `json:"page_id"`
	Components []string `json:"components,omitempty"`
	CreatedAt  string   `json:"created_at"`
	UpdatedAt  string   `json:"updated_at"`
}

func toMaintenanceDetail(m *maintenancev1.Maintenance) maintenanceDetail {
	return maintenanceDetail{
		ID:         m.GetId(),
		Title:      m.GetTitle(),
		Message:    m.GetMessage(),
		Status:     timeWindowStatus(m.GetFrom(), m.GetTo()),
		From:       m.GetFrom(),
		To:         m.GetTo(),
		PageID:     m.GetPageId(),
		Components: m.GetPageComponentIds(),
		CreatedAt:  m.GetCreatedAt(),
		UpdatedAt:  m.GetUpdatedAt(),
	}
}

// renderMaintenanceResult reports a created or updated maintenance; verb is
// "created" or "updated".
func renderMaintenanceResult(m *maintenancev1.Maintenance, verb string) error {
	if output.IsJSONOutput() {
		return output.PrintJSON(toMaintenanceDetail(m))
	}
	if output.IsQuiet() {
		fmt.Println(m.GetId())
		return nil
	}
	fmt.Printf("Maintenance %s successfully (ID: %s)\n", verb, m.GetId())
	fmt.Printf("Run 'openstatus maintenance info %s' to see details\n", m.GetId())
	return nil
}

func GetMaintenanceInfo(ctx context.Context, client maintenancev1connect.MaintenanceServiceClient, maintenanceId string, s *output.Spinner) error {
	if maintenanceId == "" {
		output.StopSpinner(s)
		fmt.Fprintln(os.Stderr, "Usage: openstatus maintenance info <maintenance-id>")
		fmt.Fprintln(os.Stderr, "")
		fmt.Fprintln(os.Stderr, "Example: openstatus maintenance info 12345")
		return output.UsageErrorf("maintenance ID is required")
	}

	resp, err := client.GetMaintenance(ctx, &maintenancev1.GetMaintenanceRequest{
		Id: maintenanceId,
	})
	output.StopSpinner(s)
	if err != nil {
		return output.FormatError(err, "maintenance", maintenanceId)
	}

	m := resp.GetMaintenance()

	if output.IsJSONOutput() {
		return output.PrintJSON(toMaintenanceDetail(m))
	}

	data := [][]string{
		{"ID", m.GetId()},
		{"Title", m.GetTitle()},
		{"Message", m.GetMessage()},
		{"Status", statusColor(timeWindowStatus(m.GetFrom(), m.GetTo()))},
		{"From", output.FormatHumanTimestamp(m.GetFrom())},
		{"To", output.FormatHumanTimestamp(m.GetTo())},
	}

	if len(m.GetPageComponentIds()) > 0 {
		data = append(data, []string{"Components", strings.Join(m.GetPageComponentIds(), ", ")})
	}

	data = append(data, []string{"Created", output.FormatTimestamp(m.GetCreatedAt())})
	data = append(data, []string{"Updated", output.FormatTimestamp(m.GetUpdatedAt())})

	output.RenderKeyValue("Maintenance:", data)

	return nil
}

func GetMaintenanceInfoWithHTTPClient(ctx context.Context, httpClient *http.Client, apiKey string, maintenanceId string) error {
	client := NewMaintenanceClientWithHTTPClient(httpClient, apiKey)
	return GetMaintenanceInfo(ctx, client, maintenanceId, nil)
}

func GetMaintenanceInfoCmd() *cli.Command {
	return &cli.Command{
		Name:  "info",
		Usage: "Get maintenance window details",
		UsageText: `openstatus maintenance info <MaintenanceID>
  openstatus maintenance info 12345`,
		Flags: []cli.Flag{
			&cli.StringFlag{
				Name:    "access-token",
				Usage:   "OpenStatus API Access Token",
				Aliases: []string{"t"},
			},
		},
		Action: func(ctx context.Context, cmd *cli.Command) error {
			apiKey, err := auth.ResolveAccessToken(ctx, cmd)
			if err != nil {
				return err
			}
			maintenanceId := cmd.Args().Get(0)
			client := NewMaintenanceClient(apiKey)
			if maintenanceId == "" && wizard.CanPrompt() {
				ms := output.StartSpinner("Fetching maintenances...")
				items, _, listErr := api.List(ctx, 50, func(ctx context.Context, limit, offset int32) ([]*maintenancev1.MaintenanceSummary, int32, error) {
					req := &maintenancev1.ListMaintenancesRequest{}
					req.SetLimit(limit)
					req.SetOffset(offset)
					resp, err := client.ListMaintenances(ctx, req)
					if err != nil {
						return nil, 0, err
					}
					return resp.GetMaintenances(), resp.GetTotalSize(), nil
				})
				output.StopSpinner(ms)
				if listErr != nil {
					return output.FormatError(listErr, "maintenance", "")
				}
				if len(items) == 0 {
					return output.NewError(output.KindNotFound, "no maintenances found")
				}
				opts := make([]huh.Option[string], 0, len(items))
				for _, m := range items {
					opts = append(opts, huh.NewOption(fmt.Sprintf("%s (%s · %s)", m.GetTitle(), m.GetId(), timeWindowStatus(m.GetFrom(), m.GetTo())), m.GetId()))
				}
				maintenanceId, err = wizard.PickOne("Select a maintenance window", opts)
				if err != nil {
					return err
				}
			}
			s := output.StartSpinner("Fetching maintenance...")
			err = GetMaintenanceInfo(ctx, client, maintenanceId, s)
			if err != nil {
				return err
			}
			return nil
		},
	}
}
