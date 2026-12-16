package statusreport

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"strings"

	"buf.build/gen/go/openstatus/api/connectrpc/gosimple/openstatus/status_report/v1/status_reportv1connect"
	status_reportv1 "buf.build/gen/go/openstatus/api/protocolbuffers/go/openstatus/status_report/v1"
	"github.com/charmbracelet/huh"
	"github.com/urfave/cli/v3"

	"github.com/openstatusHQ/cli/internal/api"
	"github.com/openstatusHQ/cli/internal/auth"
	output "github.com/openstatusHQ/cli/internal/cli"
	"github.com/openstatusHQ/cli/internal/whoami"
	"github.com/openstatusHQ/cli/internal/wizard"
)

type statusReportDetail struct {
	ID             string                `json:"id"`
	Title          string                `json:"title"`
	Status         string                `json:"status"`
	Components     []string              `json:"components,omitempty"`
	CurrentImpacts []componentImpactJSON `json:"current_impacts,omitempty"`
	IncidentID     string                `json:"incident_id,omitempty"`
	CreatedAt      string                `json:"created_at"`
	UpdatedAt      string                `json:"updated_at"`
	Updates        []statusReportUpdate  `json:"updates,omitempty"`
}

type statusReportUpdate struct {
	Date    string                `json:"date"`
	Status  string                `json:"status"`
	Message string                `json:"message"`
	Impacts []componentImpactJSON `json:"impacts,omitempty"`
}

type componentImpactJSON struct {
	ComponentID string `json:"component_id"`
	Impact      string `json:"impact"`
}

func toStatusReportDetail(report *status_reportv1.StatusReport, affected []string, current map[string]status_reportv1.PageComponentImpact) statusReportDetail {
	detail := statusReportDetail{
		ID:         report.GetId(),
		Title:      report.GetTitle(),
		Status:     statusToString(report.GetStatus()),
		Components: report.GetPageComponentIds(),
		IncidentID: report.GetIncidentId(),
		CreatedAt:  report.GetCreatedAt(),
		UpdatedAt:  report.GetUpdatedAt(),
	}
	for _, id := range affected {
		detail.CurrentImpacts = append(detail.CurrentImpacts, componentImpactJSON{
			ComponentID: id,
			Impact:      impactToString(current[id]),
		})
	}
	for _, u := range report.GetUpdates() {
		ue := statusReportUpdate{
			Date:    u.GetDate(),
			Status:  statusToString(u.GetStatus()),
			Message: u.GetMessage(),
		}
		for _, ci := range u.GetComponentImpacts() {
			ue.Impacts = append(ue.Impacts, componentImpactJSON{
				ComponentID: ci.GetPageComponentId(),
				Impact:      impactToString(ci.GetImpact()),
			})
		}
		detail.Updates = append(detail.Updates, ue)
	}
	return detail
}

func GetStatusReportInfo(ctx context.Context, client status_reportv1connect.StatusReportServiceClient, reportId string, s *output.Spinner) error {
	return getStatusReportInfo(ctx, client, "", reportId, s)
}

func getStatusReportInfo(ctx context.Context, client status_reportv1connect.StatusReportServiceClient, apiKey string, reportId string, s *output.Spinner) error {
	if reportId == "" {
		output.StopSpinner(s)
		fmt.Fprintln(os.Stderr, "Usage: openstatus status-report info <report-id>")
		fmt.Fprintln(os.Stderr, "")
		fmt.Fprintln(os.Stderr, "Example: openstatus status-report info 12345")
		return output.UsageErrorf("report ID is required")
	}

	resp, err := client.GetStatusReport(ctx, &status_reportv1.GetStatusReportRequest{
		Id: reportId,
	})
	if err != nil {
		output.StopSpinner(s)
		return output.FormatError(err, "status-report", reportId)
	}

	report := resp.GetStatusReport()

	affected := affectedOrder(report)
	current := currentImpacts(report.GetUpdates())

	if output.IsJSONOutput() {
		output.StopSpinner(s)
		return output.PrintJSON(toStatusReportDetail(report, affected, current))
	}

	var componentNames map[string]string
	if apiKey != "" && len(affected) > 0 {
		componentNames = wizard.ResolveComponentNames(ctx, apiKey, affected)
	}
	output.StopSpinner(s)
	compLabel := func(id string) string {
		if name := componentNames[id]; name != "" {
			return fmt.Sprintf("%s (%s)", name, id)
		}
		return id
	}

	data := [][]string{
		{"ID", report.GetId()},
		{"Title", report.GetTitle()},
		{"Status", statusColor(statusToString(report.GetStatus()))},
		{"Created", output.FormatHumanTimestamp(report.GetCreatedAt())},
		{"Updated", output.FormatHumanTimestamp(report.GetUpdatedAt())},
	}
	if report.HasIncidentId() {
		data = append(data, []string{"Incident", fmt.Sprintf("%s (openstatus inc info %s)", report.GetIncidentId(), report.GetIncidentId())})
	}

	output.RenderKeyValue("Status Report:", data)

	if len(affected) > 0 {
		printAffectedSection(report, affected, current, compLabel)
	}

	updates := report.GetUpdates()
	if len(updates) == 0 {
		fmt.Println("\nNo updates yet")
		return nil
	}

	fmt.Println(output.Bold("\nUpdate Timeline:"))
	for _, u := range updates {
		fmt.Printf("  %s  [%s]  %s\n",
			output.FormatHumanTimestamp(u.GetDate()),
			statusColor(statusToString(u.GetStatus())),
			u.GetMessage(),
		)
		if len(u.GetComponentImpacts()) > 0 {
			parts := make([]string, 0, len(u.GetComponentImpacts()))
			for _, ci := range u.GetComponentImpacts() {
				parts = append(parts, compLabel(ci.GetPageComponentId())+"="+impactColor(impactToString(ci.GetImpact())))
			}
			fmt.Printf("    → %s\n", strings.Join(parts, ", "))
		}
	}

	return nil
}

func printAffectedSection(report *status_reportv1.StatusReport, affected []string, current map[string]status_reportv1.PageComponentImpact, compLabel func(string) string) {
	fmt.Println(output.Bold("\nAffected:"))

	priorPerComponent := make(map[string]status_reportv1.PageComponentImpact)
	finalPerComponent := make(map[string]status_reportv1.PageComponentImpact)
	for _, u := range report.GetUpdates() {
		for _, ci := range u.GetComponentImpacts() {
			id := ci.GetPageComponentId()
			if prev, ok := finalPerComponent[id]; ok && prev != ci.GetImpact() {
				priorPerComponent[id] = prev
			}
			finalPerComponent[id] = ci.GetImpact()
		}
	}

	maxLabel := 0
	for _, id := range affected {
		if l := output.VisibleWidth(compLabel(id)); l > maxLabel {
			maxLabel = l
		}
	}

	for _, id := range affected {
		impact := current[id]
		token := impactToString(impact)
		display := "—"
		if token != "" {
			display = impactColor(token)
		}
		label := compLabel(id)
		line := fmt.Sprintf("  %-*s  %s", maxLabel, label, display)
		if prior, ok := priorPerComponent[id]; ok {
			line += "  ← was " + impactToString(prior)
		}
		fmt.Println(line)
	}
}

func GetStatusReportInfoWithHTTPClient(ctx context.Context, httpClient *http.Client, apiKey string, reportId string) error {
	client := NewStatusReportClientWithHTTPClient(httpClient, apiKey)
	return GetStatusReportInfo(ctx, client, reportId, nil)
}

func GetStatusReportInfoCmd() *cli.Command {
	return &cli.Command{
		Name:  "info",
		Usage: "Get status report details",
		UsageText: `openstatus status-report info <ReportID>
  openstatus status-report info 12345`,
		Flags: []cli.Flag{
			&cli.StringFlag{
				Name:    "access-token",
				Usage:   "OpenStatus API Access Token",
				Aliases: []string{"t"},
			},
			&cli.BoolFlag{
				Name:  "web",
				Usage: "Open the status report in the OpenStatus dashboard",
			},
		},
		Action: func(ctx context.Context, cmd *cli.Command) error {
			apiKey, authSource, err := auth.ResolveAccessTokenWithSource(ctx, cmd)
			if err != nil {
				return err
			}
			reportId := cmd.Args().Get(0)
			if reportId == "" && wizard.CanPrompt() {
				client := NewStatusReportClient(apiKey)
				rs := output.StartSpinner("Fetching status reports...")
				reports, listErr := api.ListAll(ctx, statusReportsPage(client, nil))
				output.StopSpinner(rs)
				if listErr != nil {
					return output.FormatError(listErr, "status-report", "")
				}
				if len(reports) == 0 {
					return output.NewError(output.KindNotFound, "no status reports found")
				}
				opts := make([]huh.Option[string], 0, len(reports))
				for _, r := range reports {
					opts = append(opts, huh.NewOption(fmt.Sprintf("%s (%s · %s)", r.GetTitle(), r.GetId(), statusToString(r.GetStatus())), r.GetId()))
				}
				reportId, err = wizard.PickOne("Select a status report", opts)
				if err != nil {
					return err
				}
			}
			s := output.StartSpinner("Fetching status report...")
			client := NewStatusReportClient(apiKey)
			err = getStatusReportInfo(ctx, client, apiKey, reportId, s)
			if err != nil {
				return err
			}
			if cmd.Bool("web") {
				return whoami.OpenDashboardResource(ctx, api.DefaultHTTPClient, apiKey, authSource, "status-reports", reportId)
			}
			return nil
		},
	}
}
