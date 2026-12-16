package status

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"buf.build/gen/go/openstatus/api/connectrpc/gosimple/openstatus/incident/v1/incidentv1connect"
	"buf.build/gen/go/openstatus/api/connectrpc/gosimple/openstatus/maintenance/v1/maintenancev1connect"
	"buf.build/gen/go/openstatus/api/connectrpc/gosimple/openstatus/monitor/v1/monitorv1connect"
	"buf.build/gen/go/openstatus/api/connectrpc/gosimple/openstatus/private_location/v1/private_locationv1connect"
	"buf.build/gen/go/openstatus/api/connectrpc/gosimple/openstatus/status_report/v1/status_reportv1connect"
	incidentv1 "buf.build/gen/go/openstatus/api/protocolbuffers/go/openstatus/incident/v1"
	maintenancev1 "buf.build/gen/go/openstatus/api/protocolbuffers/go/openstatus/maintenance/v1"
	monitorv1 "buf.build/gen/go/openstatus/api/protocolbuffers/go/openstatus/monitor/v1"
	private_locationv1 "buf.build/gen/go/openstatus/api/protocolbuffers/go/openstatus/private_location/v1"
	status_reportv1 "buf.build/gen/go/openstatus/api/protocolbuffers/go/openstatus/status_report/v1"
	"connectrpc.com/connect"
	"github.com/fatih/color"
	"github.com/urfave/cli/v3"

	"github.com/openstatusHQ/cli/internal/api"
	"github.com/openstatusHQ/cli/internal/auth"
	output "github.com/openstatusHQ/cli/internal/cli"
)

// MonitorSummary holds aggregate monitor counts and any degraded/error monitors.
type MonitorSummary struct {
	Total    int            `json:"total"`
	Active   int            `json:"active"`
	Degraded int            `json:"degraded"`
	Error    int            `json:"error"`
	Paused   int            `json:"paused"`
	Unknown  int            `json:"unknown,omitempty"`
	Issues   []MonitorIssue `json:"issues,omitempty"`
}

// MonitorIssue describes a single monitor that is degraded or failing.
type MonitorIssue struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Kind   string `json:"kind"`
	Status string `json:"status"`
}

// IncidentSummary holds concise info about an open incident.
type IncidentSummary struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Severity  string `json:"severity"`
	Status    string `json:"status"`
	StartedAt string `json:"started_at"`
}

// StatusReportSummary holds concise info about an active status report.
type StatusReportSummary struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Status    string `json:"status"`
	UpdatedAt string `json:"updated_at"`
}

// MaintenanceSummary holds concise info about an ongoing or scheduled maintenance.
type MaintenanceSummary struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Status string `json:"status"`
	From   string `json:"from"`
	To     string `json:"to"`
}

// PrivateLocationSummary summarizes private location agent health.
type PrivateLocationSummary struct {
	Total   int                    `json:"total"`
	Active  int                    `json:"active"`
	Offline []PrivateLocationIssue `json:"offline,omitempty"`
}

// PrivateLocationIssue describes an unhealthy private location agent.
type PrivateLocationIssue struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Status     string `json:"status"`
	LastSeenAt string `json:"last_seen_at,omitempty"`
}

// Snapshot is the aggregated workspace health state.
type Snapshot struct {
	Overall             string                 `json:"overall"`
	Monitors            MonitorSummary         `json:"monitors"`
	ActiveIncidents     []IncidentSummary      `json:"active_incidents,omitempty"`
	ActiveStatusReports []StatusReportSummary  `json:"active_status_reports,omitempty"`
	Maintenances        []MaintenanceSummary   `json:"maintenances,omitempty"`
	PrivateLocations    PrivateLocationSummary `json:"private_locations"`
	Warnings            []string               `json:"warnings,omitempty"`
	FailedSections      map[string]bool        `json:"-"`
}

type monitorRef struct {
	id   string
	name string
	kind string
}

// StatusCmd returns the `openstatus status` workspace health overview command.
func StatusCmd() *cli.Command {
	return &cli.Command{
		Name:      "status",
		Aliases:   []string{"st"},
		Usage:     "Show workspace health overview",
		UsageText: "openstatus status [--watch] [--interval 15s]",
		Description: `Display a live overview of your OpenStatus workspace: monitors needing
attention, active incidents, open status reports, upcoming or active
maintenances, and private location health.`,
		Flags: []cli.Flag{
			&cli.StringFlag{
				Name:    "access-token",
				Usage:   "OpenStatus API Access Token",
				Aliases: []string{"t"},
			},
			&cli.BoolFlag{
				Name:    "watch",
				Aliases: []string{"w"},
				Usage:   "Refresh workspace status continuously",
			},
			&cli.StringFlag{
				Name:  "interval",
				Usage: "Polling interval for --watch (e.g. 5s, 15s, 1m)",
				Value: "15s",
			},
		},
		Action: func(ctx context.Context, cmd *cli.Command) error {
			if cmd.Bool("watch") {
				interval, err := output.ParseInterval(cmd.String("interval"), 15*time.Second)
				if err != nil {
					return err
				}
				// Fail fast if token resolution already fails before starting watch.
				if _, err := auth.ResolveAccessToken(ctx, cmd); err != nil {
					return err
				}
				return output.Watch(ctx, interval, func(ctx context.Context, w io.Writer) error {
					apiKey, err := auth.ResolveAccessToken(ctx, cmd)
					if err != nil {
						return err
					}
					return runStatusOnce(ctx, api.DefaultHTTPClient, apiKey, w, nil)
				})
			}

			apiKey, err := auth.ResolveAccessToken(ctx, cmd)
			if err != nil {
				return err
			}
			s := output.StartSpinner("Fetching workspace status...")
			return runStatusOnce(ctx, api.DefaultHTTPClient, apiKey, os.Stdout, s)
		},
	}
}

func runStatusOnce(ctx context.Context, httpClient *http.Client, apiKey string, w io.Writer, s *output.Spinner) error {
	snap, err := FetchSnapshot(ctx, httpClient, apiKey)
	output.StopSpinner(s)
	if err != nil {
		return err
	}
	return RenderSnapshot(w, snap)
}

// FetchSnapshot concurrently fetches workspace health data across all services.
func FetchSnapshot(ctx context.Context, httpClient *http.Client, apiKey string) (Snapshot, error) {
	if httpClient == nil {
		httpClient = api.DefaultHTTPClient
	}
	opts := []connect.ClientOption{
		connect.WithInterceptors(api.NewAuthInterceptor(apiKey)),
		connect.WithProtoJSON(),
	}

	monClient := monitorv1connect.NewMonitorServiceClient(httpClient, api.ConnectBaseURL, opts...)
	incClient := incidentv1connect.NewIncidentServiceClient(httpClient, api.ConnectBaseURL, opts...)
	srClient := status_reportv1connect.NewStatusReportServiceClient(httpClient, api.ConnectBaseURL, opts...)
	mtClient := maintenancev1connect.NewMaintenanceServiceClient(httpClient, api.ConnectBaseURL, opts...)
	plClient := private_locationv1connect.NewPrivateLocationServiceClient(httpClient, api.ConnectBaseURL, opts...)

	snap := Snapshot{
		FailedSections: make(map[string]bool),
	}
	var (
		mu       sync.Mutex
		wg       sync.WaitGroup
		errCount int
		firstErr error
	)

	recordWarning := func(section string, err error) {
		mu.Lock()
		defer mu.Unlock()
		errCount++
		if firstErr == nil {
			firstErr = err
		}
		snap.FailedSections[section] = true
		snap.Warnings = append(snap.Warnings, fmt.Sprintf("could not fetch %s: %v", section, output.FormatError(err, section, "")))
	}

	wg.Add(5)

	go func() {
		defer wg.Done()
		ms, statusWarnings, err := fetchMonitorSummary(ctx, monClient)
		if err != nil {
			recordWarning("monitors", err)
			return
		}
		mu.Lock()
		snap.Monitors = ms
		snap.Warnings = append(snap.Warnings, statusWarnings...)
		mu.Unlock()
	}()

	go func() {
		defer wg.Done()
		incidents, err := api.ListAll(ctx, func(ctx context.Context, limit, offset int32) ([]*incidentv1.IncidentSummary, int32, error) {
			req := &incidentv1.ListIncidentsRequest{}
			req.SetClosed(false)
			req.SetStatuses([]incidentv1.IncidentStatus{
				incidentv1.IncidentStatus_INCIDENT_STATUS_OPEN,
				incidentv1.IncidentStatus_INCIDENT_STATUS_MITIGATED,
			})
			req.SetLimit(limit)
			req.SetOffset(offset)
			resp, err := incClient.ListIncidents(ctx, req)
			if err != nil {
				return nil, 0, err
			}
			return resp.GetIncidents(), resp.GetTotalSize(), nil
		})
		if err != nil {
			recordWarning("incidents", err)
			return
		}
		var out []IncidentSummary
		for _, inc := range incidents {
			out = append(out, IncidentSummary{
				ID:        inc.GetId(),
				Title:     inc.GetTitle(),
				Severity:  incidentSeverityString(inc.GetSeverity()),
				Status:    incidentStatusString(inc.GetStatus()),
				StartedAt: inc.GetStartedAt(),
			})
		}
		mu.Lock()
		snap.ActiveIncidents = out
		mu.Unlock()
	}()

	go func() {
		defer wg.Done()
		reports, err := api.ListAll(ctx, func(ctx context.Context, limit, offset int32) ([]*status_reportv1.StatusReportSummary, int32, error) {
			req := &status_reportv1.ListStatusReportsRequest{}
			req.SetLimit(limit)
			req.SetOffset(offset)
			req.SetStatuses([]status_reportv1.StatusReportStatus{
				status_reportv1.StatusReportStatus_STATUS_REPORT_STATUS_INVESTIGATING,
				status_reportv1.StatusReportStatus_STATUS_REPORT_STATUS_IDENTIFIED,
				status_reportv1.StatusReportStatus_STATUS_REPORT_STATUS_MONITORING,
			})
			resp, err := srClient.ListStatusReports(ctx, req)
			if err != nil {
				return nil, 0, err
			}
			return resp.GetStatusReports(), resp.GetTotalSize(), nil
		})
		if err != nil {
			recordWarning("status reports", err)
			return
		}
		var out []StatusReportSummary
		for _, r := range reports {
			out = append(out, StatusReportSummary{
				ID:        r.GetId(),
				Title:     r.GetTitle(),
				Status:    statusReportStatusString(r.GetStatus()),
				UpdatedAt: r.GetUpdatedAt(),
			})
		}
		mu.Lock()
		snap.ActiveStatusReports = out
		mu.Unlock()
	}()

	go func() {
		defer wg.Done()
		maintenances, err := api.ListAll(ctx, func(ctx context.Context, limit, offset int32) ([]*maintenancev1.MaintenanceSummary, int32, error) {
			req := &maintenancev1.ListMaintenancesRequest{}
			req.SetLimit(limit)
			req.SetOffset(offset)
			resp, err := mtClient.ListMaintenances(ctx, req)
			if err != nil {
				return nil, 0, err
			}
			return resp.GetMaintenances(), resp.GetTotalSize(), nil
		})
		if err != nil {
			recordWarning("maintenances", err)
			return
		}
		now := time.Now().UTC()
		var out []MaintenanceSummary
		for _, m := range maintenances {
			st := maintenanceWindowStatus(m.GetFrom(), m.GetTo(), now)
			if st == "in_progress" || st == "scheduled" {
				out = append(out, MaintenanceSummary{
					ID:     m.GetId(),
					Title:  m.GetTitle(),
					Status: st,
					From:   m.GetFrom(),
					To:     m.GetTo(),
				})
			}
		}
		mu.Lock()
		snap.Maintenances = out
		mu.Unlock()
	}()

	go func() {
		defer wg.Done()
		locs, err := api.ListAllPrivateLocations(ctx, plClient)
		if err != nil {
			recordWarning("private locations", err)
			return
		}
		summary := PrivateLocationSummary{Total: len(locs)}
		for _, l := range locs {
			st := privateLocationStatusString(l.GetStatus())
			if st == "active" {
				summary.Active++
				continue
			}
			summary.Offline = append(summary.Offline, PrivateLocationIssue{
				ID:         l.GetId(),
				Name:       l.GetName(),
				Status:     st,
				LastSeenAt: l.GetLastSeenAt(),
			})
		}
		mu.Lock()
		snap.PrivateLocations = summary
		mu.Unlock()
	}()

	wg.Wait()

	if ctx.Err() != nil {
		return Snapshot{}, output.FormatError(ctx.Err(), "status", "")
	}
	if errCount == 5 && firstErr != nil {
		return Snapshot{}, output.FormatError(firstErr, "status", "")
	}

	sort.Strings(snap.Warnings)

	switch {
	case snap.Monitors.Error > 0 || len(snap.ActiveIncidents) > 0:
		snap.Overall = "issues"
	case snap.Monitors.Degraded > 0 || len(snap.ActiveStatusReports) > 0 || len(snap.PrivateLocations.Offline) > 0:
		snap.Overall = "degraded"
	case len(snap.Warnings) > 0:
		snap.Overall = "partial"
	default:
		snap.Overall = "operational"
	}

	return snap, nil
}

func fetchMonitorSummary(ctx context.Context, client monitorv1connect.MonitorServiceClient) (MonitorSummary, []string, error) {
	resp, err := api.ListAllMonitors(ctx, client)
	if err != nil {
		return MonitorSummary{}, nil, err
	}

	var (
		summary    MonitorSummary
		activeRefs []monitorRef
	)

	collect := func(id, name, kind string, active bool) {
		summary.Total++
		if !active {
			summary.Paused++
			return
		}
		activeRefs = append(activeRefs, monitorRef{id: id, name: name, kind: kind})
	}

	for _, m := range resp.GetHttpMonitors() {
		collect(m.GetId(), m.GetName(), "http", m.GetActive())
	}
	for _, m := range resp.GetTcpMonitors() {
		collect(m.GetId(), m.GetName(), "tcp", m.GetActive())
	}
	for _, m := range resp.GetDnsMonitors() {
		collect(m.GetId(), m.GetName(), "dns", m.GetActive())
	}
	for _, m := range resp.GetIcmpMonitors() {
		collect(m.GetId(), m.GetName(), "icmp", m.GetActive())
	}
	for _, m := range resp.GetGrpcMonitors() {
		collect(m.GetId(), m.GetName(), "grpc", m.GetActive())
	}
	for _, m := range resp.GetHeartbeatMonitors() {
		summary.Total++
		if !m.GetActive() {
			summary.Paused++
			continue
		}
		switch m.GetStatus() {
		case monitorv1.MonitorStatus_MONITOR_STATUS_ERROR:
			summary.Error++
			summary.Issues = append(summary.Issues, MonitorIssue{ID: m.GetId(), Name: m.GetName(), Kind: "heartbeat", Status: "error"})
		case monitorv1.MonitorStatus_MONITOR_STATUS_DEGRADED:
			summary.Degraded++
			summary.Issues = append(summary.Issues, MonitorIssue{ID: m.GetId(), Name: m.GetName(), Kind: "heartbeat", Status: "degraded"})
		default:
			summary.Active++
		}
	}

	if len(activeRefs) == 0 {
		return summary, nil, nil
	}

	const maxWorkers = 8
	workers := min(maxWorkers, len(activeRefs))
	jobs := make(chan monitorRef, len(activeRefs))
	for _, r := range activeRefs {
		jobs <- r
	}
	close(jobs)

	var (
		mu             sync.Mutex
		wg             sync.WaitGroup
		statusFailures int
		firstStatusErr error
	)
	wg.Add(workers)
	for range workers {
		go func() {
			defer wg.Done()
			for ref := range jobs {
				if ctx.Err() != nil {
					return
				}
				stResp, err := client.GetMonitorStatus(ctx, &monitorv1.GetMonitorStatusRequest{Id: ref.id})
				if err != nil {
					mu.Lock()
					statusFailures++
					if firstStatusErr == nil {
						firstStatusErr = err
					}
					summary.Unknown++
					mu.Unlock()
					continue
				}

				st := "unknown"
				if len(stResp.GetRegions()) > 0 {
					st = deriveGlobalMonitorStatus(stResp.GetRegions())
				}
				mu.Lock()
				switch st {
				case "error":
					summary.Error++
					summary.Issues = append(summary.Issues, MonitorIssue{ID: ref.id, Name: ref.name, Kind: ref.kind, Status: st})
				case "degraded":
					summary.Degraded++
					summary.Issues = append(summary.Issues, MonitorIssue{ID: ref.id, Name: ref.name, Kind: ref.kind, Status: st})
				case "active":
					summary.Active++
				default:
					summary.Unknown++
				}
				mu.Unlock()
			}
		}()
	}
	wg.Wait()

	sort.Slice(summary.Issues, func(i, j int) bool {
		return summary.Issues[i].ID < summary.Issues[j].ID
	})

	var warnings []string
	if statusFailures > 0 {
		warnings = append(warnings, fmt.Sprintf("could not fetch live status for %d monitor(s): %v", statusFailures, output.FormatError(firstStatusErr, "monitor status", "")))
	}
	return summary, warnings, nil
}

// RenderSnapshot prints the workspace health overview in JSON, quiet, or human format.
func RenderSnapshot(w io.Writer, snap Snapshot) error {
	if output.IsJSONOutput() {
		if w == os.Stdout {
			return output.PrintJSON(snap)
		}
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(snap)
	}

	if output.IsQuiet() {
		fmt.Fprintln(w, snap.Overall)
		return nil
	}

	var headline string
	switch snap.Overall {
	case "issues":
		if !color.NoColor {
			headline = color.New(color.FgRed, color.Bold).Sprint("● Issues detected")
		} else {
			headline = "● Issues detected"
		}
	case "degraded":
		if !color.NoColor {
			headline = color.New(color.FgYellow, color.Bold).Sprint("● Degraded")
		} else {
			headline = "● Degraded"
		}
	case "partial":
		if !color.NoColor {
			headline = color.New(color.FgYellow, color.Bold).Sprint("● Partial status (some checks failed)")
		} else {
			headline = "● Partial status (some checks failed)"
		}
	default:
		if !color.NoColor {
			headline = color.New(color.FgGreen, color.Bold).Sprint("● All systems operational")
		} else {
			headline = "● All systems operational"
		}
	}
	fmt.Fprintln(w, headline)
	fmt.Fprintln(w)

	inProgress, scheduled := 0, 0
	for _, m := range snap.Maintenances {
		if m.Status == "in_progress" {
			inProgress++
		} else if m.Status == "scheduled" {
			scheduled++
		}
	}

	monSummary := fmt.Sprintf("%d active, %d degraded, %d error, %d paused", snap.Monitors.Active, snap.Monitors.Degraded, snap.Monitors.Error, snap.Monitors.Paused)
	if snap.Monitors.Unknown > 0 {
		monSummary += fmt.Sprintf(", %d unknown", snap.Monitors.Unknown)
	}
	if snap.FailedSections["monitors"] {
		monSummary = "unavailable"
	}

	incSummary := fmt.Sprintf("%d", len(snap.ActiveIncidents))
	if snap.FailedSections["incidents"] {
		incSummary = "unavailable"
	}

	srSummary := fmt.Sprintf("%d", len(snap.ActiveStatusReports))
	if snap.FailedSections["status reports"] {
		srSummary = "unavailable"
	}

	mtSummary := fmt.Sprintf("%d in progress, %d scheduled", inProgress, scheduled)
	if snap.FailedSections["maintenances"] {
		mtSummary = "unavailable"
	}

	plSummary := fmt.Sprintf("%d active / %d total", snap.PrivateLocations.Active, snap.PrivateLocations.Total)
	if snap.FailedSections["private locations"] {
		plSummary = "unavailable"
	}

	overview := [][]string{
		{"Monitors", monSummary},
		{"Active Incidents", incSummary},
		{"Active Status Reports", srSummary},
		{"Maintenances", mtSummary},
		{"Private Locations", plSummary},
	}
	output.RenderKeyValueTo(w, "Overview:", overview)

	if len(snap.Monitors.Issues) > 0 {
		fmt.Fprintln(w)
		fmt.Fprintln(w, output.Bold("Monitors Needing Attention:"))
		tbl := output.NewTableTo(w, "ID", "Name", "Kind", "Status")
		for _, m := range snap.Monitors.Issues {
			tbl.AddRow(m.ID, m.Name, m.Kind, output.StatusBadge(m.Status))
		}
		tbl.Print()
	}

	if len(snap.ActiveIncidents) > 0 {
		fmt.Fprintln(w)
		fmt.Fprintln(w, output.Bold("Active Incidents:"))
		tbl := output.NewTableTo(w, "ID", "Title", "Severity", "Status", "Started")
		for _, inc := range snap.ActiveIncidents {
			tbl.AddRow(inc.ID, inc.Title, output.StatusBadge(inc.Severity), output.StatusBadge(inc.Status), output.FormatHumanTimestamp(inc.StartedAt))
		}
		tbl.Print()
	}

	if len(snap.ActiveStatusReports) > 0 {
		fmt.Fprintln(w)
		fmt.Fprintln(w, output.Bold("Active Status Reports:"))
		tbl := output.NewTableTo(w, "ID", "Title", "Status", "Updated")
		for _, sr := range snap.ActiveStatusReports {
			tbl.AddRow(sr.ID, sr.Title, output.StatusBadge(sr.Status), output.FormatHumanTimestamp(sr.UpdatedAt))
		}
		tbl.Print()
	}

	if len(snap.Maintenances) > 0 {
		fmt.Fprintln(w)
		fmt.Fprintln(w, output.Bold("Maintenances:"))
		tbl := output.NewTableTo(w, "ID", "Title", "Status", "From", "To")
		for _, mt := range snap.Maintenances {
			tbl.AddRow(mt.ID, mt.Title, output.StatusBadge(mt.Status), output.FormatHumanTimestamp(mt.From), output.FormatHumanTimestamp(mt.To))
		}
		tbl.Print()
	}

	if len(snap.PrivateLocations.Offline) > 0 {
		fmt.Fprintln(w)
		fmt.Fprintln(w, output.Bold("Offline Private Locations:"))
		tbl := output.NewTableTo(w, "ID", "Name", "Status", "Last Seen")
		for _, pl := range snap.PrivateLocations.Offline {
			lastSeen := "never"
			if pl.LastSeenAt != "" {
				lastSeen = output.FormatHumanTimestamp(pl.LastSeenAt)
			}
			tbl.AddRow(pl.ID, pl.Name, output.StatusBadge(pl.Status), lastSeen)
		}
		tbl.Print()
	}

	if len(snap.Warnings) > 0 {
		fmt.Fprintln(w)
		for _, warn := range snap.Warnings {
			if !color.NoColor {
				fmt.Fprintln(w, color.YellowString("⚠ Warning:")+" "+warn)
			} else {
				fmt.Fprintln(w, "Warning: "+warn)
			}
		}
	}

	return nil
}

func deriveGlobalMonitorStatus(regions []*monitorv1.RegionStatus) string {
	hasError, hasDegraded := false, false
	for _, r := range regions {
		switch r.GetStatus() {
		case monitorv1.MonitorStatus_MONITOR_STATUS_ERROR:
			hasError = true
		case monitorv1.MonitorStatus_MONITOR_STATUS_DEGRADED:
			hasDegraded = true
		}
	}
	if hasError {
		return "error"
	}
	if hasDegraded {
		return "degraded"
	}
	return "active"
}

func incidentSeverityString(s incidentv1.IncidentSeverity) string {
	switch s {
	case incidentv1.IncidentSeverity_INCIDENT_SEVERITY_CRITICAL:
		return "critical"
	case incidentv1.IncidentSeverity_INCIDENT_SEVERITY_MAJOR:
		return "major"
	case incidentv1.IncidentSeverity_INCIDENT_SEVERITY_MINOR:
		return "minor"
	default:
		return "unknown"
	}
}

func incidentStatusString(s incidentv1.IncidentStatus) string {
	switch s {
	case incidentv1.IncidentStatus_INCIDENT_STATUS_OPEN:
		return "open"
	case incidentv1.IncidentStatus_INCIDENT_STATUS_MITIGATED:
		return "mitigated"
	case incidentv1.IncidentStatus_INCIDENT_STATUS_RESOLVED:
		return "resolved"
	case incidentv1.IncidentStatus_INCIDENT_STATUS_CANCELED:
		return "canceled"
	default:
		return "unknown"
	}
}

func statusReportStatusString(s status_reportv1.StatusReportStatus) string {
	switch s {
	case status_reportv1.StatusReportStatus_STATUS_REPORT_STATUS_INVESTIGATING:
		return "investigating"
	case status_reportv1.StatusReportStatus_STATUS_REPORT_STATUS_IDENTIFIED:
		return "identified"
	case status_reportv1.StatusReportStatus_STATUS_REPORT_STATUS_MONITORING:
		return "monitoring"
	case status_reportv1.StatusReportStatus_STATUS_REPORT_STATUS_RESOLVED:
		return "resolved"
	default:
		return "unknown"
	}
}

func maintenanceWindowStatus(from, to string, now time.Time) string {
	fromTime, err := time.Parse(time.RFC3339, from)
	if err != nil {
		return "unknown"
	}
	toTime, err := time.Parse(time.RFC3339, to)
	if err != nil {
		return "unknown"
	}
	switch {
	case now.Before(fromTime):
		return "scheduled"
	case now.After(toTime):
		return "completed"
	default:
		return "in_progress"
	}
}

func privateLocationStatusString(s private_locationv1.PrivateLocationStatus) string {
	switch s {
	case private_locationv1.PrivateLocationStatus_PRIVATE_LOCATION_STATUS_ACTIVE:
		return "active"
	case private_locationv1.PrivateLocationStatus_PRIVATE_LOCATION_STATUS_ERROR:
		return "error"
	default:
		return "unknown"
	}
}

// Keep unused imports guard satisfied.
var _ = strings.TrimSpace
