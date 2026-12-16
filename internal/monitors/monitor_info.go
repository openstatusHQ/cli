package monitors

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"buf.build/gen/go/openstatus/api/connectrpc/gosimple/openstatus/monitor/v1/monitorv1connect"
	monitorv1 "buf.build/gen/go/openstatus/api/protocolbuffers/go/openstatus/monitor/v1"
	"github.com/urfave/cli/v3"

	"github.com/openstatusHQ/cli/internal/api"
	"github.com/openstatusHQ/cli/internal/auth"
	output "github.com/openstatusHQ/cli/internal/cli"
	"github.com/openstatusHQ/cli/internal/privatelocation"
	"github.com/openstatusHQ/cli/internal/whoami"
	"github.com/openstatusHQ/cli/internal/wizard"
)

type MonitorInfoOutput struct {
	Monitor          Monitor               `json:"monitor"`
	Status           string                `json:"status,omitempty"`
	Regions          []RegionStatusOutput  `json:"regions,omitempty"`
	PrivateLocations []privatelocation.Ref `json:"private_locations,omitempty"`
	Summary          *SummaryOutput        `json:"summary,omitempty"`
	PingURL          string                `json:"ping_url,omitempty"`
}

type RegionStatusOutput struct {
	Region   string `json:"region"`
	Provider string `json:"provider"`
	Status   string `json:"status"`
}

type SummaryOutput struct {
	TotalSuccessful int64  `json:"total_successful"`
	TotalDegraded   int64  `json:"total_degraded"`
	TotalFailed     int64  `json:"total_failed"`
	P50             int64  `json:"p50"`
	P75             int64  `json:"p75"`
	P90             int64  `json:"p90"`
	P95             int64  `json:"p95"`
	P99             int64  `json:"p99"`
	TimeRange       string `json:"time_range"`
	LastPingAt      string `json:"last_ping_at,omitempty"`
}

func monitorStatusToString(s monitorv1.MonitorStatus) string {
	switch s {
	case monitorv1.MonitorStatus_MONITOR_STATUS_ACTIVE:
		return "active"
	case monitorv1.MonitorStatus_MONITOR_STATUS_DEGRADED:
		return "degraded"
	case monitorv1.MonitorStatus_MONITOR_STATUS_ERROR:
		return "error"
	default:
		return "unknown"
	}
}

func colorizeStatus(status string) string {
	return output.StatusBadge(status)
}

func parseTimeRange(s string) (monitorv1.TimeRange, error) {
	switch s {
	case "1d":
		return monitorv1.TimeRange_TIME_RANGE_1D, nil
	case "7d":
		return monitorv1.TimeRange_TIME_RANGE_7D, nil
	case "14d":
		return monitorv1.TimeRange_TIME_RANGE_14D, nil
	default:
		return monitorv1.TimeRange_TIME_RANGE_UNSPECIFIED, output.UsageErrorf("invalid time range %q: must be 1d, 7d, or 14d", s)
	}
}

func regionProviderLabel(r monitorv1.Region) string {
	code := regionToString(r)
	enumStr := r.String()
	switch {
	case strings.HasPrefix(enumStr, "REGION_FLY_"):
		return fmt.Sprintf("%s (Fly.io)", code)
	case strings.HasPrefix(enumStr, "REGION_KOYEB_"):
		return fmt.Sprintf("%s (Koyeb)", code)
	case strings.HasPrefix(enumStr, "REGION_RAILWAY_"):
		return fmt.Sprintf("%s (Railway)", code)
	default:
		return code
	}
}

func regionProvider(r monitorv1.Region) string {
	enumStr := r.String()
	switch {
	case strings.HasPrefix(enumStr, "REGION_FLY_"):
		return "Fly.io"
	case strings.HasPrefix(enumStr, "REGION_KOYEB_"):
		return "Koyeb"
	case strings.HasPrefix(enumStr, "REGION_RAILWAY_"):
		return "Railway"
	default:
		return "Unknown"
	}
}

func deriveGlobalStatus(regions []*monitorv1.RegionStatus) string {
	if len(regions) == 0 {
		return "unknown"
	}
	hasError := false
	hasDegraded := false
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

func GetMonitorInfo(ctx context.Context, httpClient *http.Client, apiKey string, monitorId string, timeRange monitorv1.TimeRange, timeRangeStr string, showPingURL bool, s *output.Spinner) error {
	return getMonitorInfoTo(ctx, os.Stdout, httpClient, apiKey, monitorId, timeRange, timeRangeStr, showPingURL, s)
}

func getMonitorInfoTo(ctx context.Context, w io.Writer, httpClient *http.Client, apiKey string, monitorId string, timeRange monitorv1.TimeRange, timeRangeStr string, showPingURL bool, s *output.Spinner) error {
	if monitorId == "" {
		output.StopSpinner(s)
		fmt.Fprintln(os.Stderr, "Usage: openstatus monitors info <monitor-id>")
		fmt.Fprintln(os.Stderr, "")
		fmt.Fprintln(os.Stderr, "Example: openstatus monitors info 12345")
		return output.UsageErrorf("monitor ID is required")
	}

	client := NewMonitorClientWithHTTPClient(httpClient, apiKey)

	req := &monitorv1.GetMonitorRequest{
		Id: monitorId,
	}

	resp, err := client.GetMonitor(ctx, req)
	output.StopSpinner(s)
	if err != nil {
		return output.FormatError(err, "monitor", monitorId)
	}

	monitorConfig := resp.GetMonitor()
	var monitor Monitor
	var regions []monitorv1.Region
	var privateLocationIDs []string
	switch {
	case monitorConfig.HasHttp():
		monitor, err = httpMonitorToLocal(monitorConfig.GetHttp())
		if err != nil {
			return err
		}
		regions = monitorConfig.GetHttp().GetRegions()
		privateLocationIDs = monitorConfig.GetHttp().GetPrivateLocationIds()
	case monitorConfig.HasTcp():
		monitor, err = tcpMonitorToLocal(monitorConfig.GetTcp())
		if err != nil {
			return err
		}
		regions = monitorConfig.GetTcp().GetRegions()
		privateLocationIDs = monitorConfig.GetTcp().GetPrivateLocationIds()
	case monitorConfig.HasIcmp():
		monitor, err = icmpMonitorToLocal(monitorConfig.GetIcmp())
		if err != nil {
			return err
		}
		regions = monitorConfig.GetIcmp().GetRegions()
		privateLocationIDs = monitorConfig.GetIcmp().GetPrivateLocationIds()
	case monitorConfig.HasGrpc():
		monitor, err = grpcMonitorToLocal(monitorConfig.GetGrpc())
		if err != nil {
			return err
		}
		regions = monitorConfig.GetGrpc().GetRegions()
		privateLocationIDs = monitorConfig.GetGrpc().GetPrivateLocationIds()
	case monitorConfig.HasDns():
		monitor, err = dnsMonitorToLocal(monitorConfig.GetDns())
		if err != nil {
			return err
		}
		regions = monitorConfig.GetDns().GetRegions()
		privateLocationIDs = monitorConfig.GetDns().GetPrivateLocationIds()
	case monitorConfig.HasHeartbeat():
		return showHeartbeatMonitorInfoTo(ctx, w, client, monitorConfig.GetHeartbeat(), timeRange, timeRangeStr, showPingURL)
	default:
		return output.UsageErrorf("unknown monitor type for monitor ID: %s", monitorId)
	}

	var (
		statusResp   *monitorv1.GetMonitorStatusResponse
		summaryResp  *monitorv1.GetMonitorSummaryResponse
		locationRefs map[string]privatelocation.Ref
		statusErr    error
		summaryErr   error
		locationErr  error
		wg           sync.WaitGroup
	)
	wg.Add(2)
	if len(privateLocationIDs) > 0 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			locationRefs, locationErr = privatelocation.ResolveWithHTTPClient(ctx, httpClient, apiKey, privateLocationIDs)
		}()
	}
	go func() {
		defer wg.Done()
		statusResp, statusErr = client.GetMonitorStatus(ctx, &monitorv1.GetMonitorStatusRequest{Id: monitorId})
	}()
	go func() {
		defer wg.Done()
		summaryResp, summaryErr = client.GetMonitorSummary(ctx, &monitorv1.GetMonitorSummaryRequest{
			Id:        monitorId,
			TimeRange: timeRange,
		})
	}()
	wg.Wait()

	if statusErr != nil {
		fmt.Fprintln(os.Stderr, "Warning: could not fetch monitor status:", statusErr)
		statusResp = nil
	}
	if summaryErr != nil {
		fmt.Fprintln(os.Stderr, "Warning: could not fetch monitor summary:", summaryErr)
		summaryResp = nil
	}
	if locationErr != nil {
		fmt.Fprintln(os.Stderr, "Warning: could not resolve private locations:", locationErr)
	}

	var globalStatus string
	if statusResp != nil {
		globalStatus = deriveGlobalStatus(statusResp.GetRegions())
	}

	if output.IsJSONOutput() {
		infoOutput := MonitorInfoOutput{
			Monitor: monitor,
		}
		if len(privateLocationIDs) > 0 {
			infoOutput.PrivateLocations = privatelocation.Refs(privateLocationIDs, locationRefs)
		}
		if statusResp != nil {
			infoOutput.Status = globalStatus
			for _, rs := range statusResp.GetRegions() {
				infoOutput.Regions = append(infoOutput.Regions, RegionStatusOutput{
					Region:   regionToString(rs.GetRegion()),
					Provider: regionProvider(rs.GetRegion()),
					Status:   monitorStatusToString(rs.GetStatus()),
				})
			}
		}
		if summaryResp != nil {
			infoOutput.Summary = &SummaryOutput{
				TotalSuccessful: summaryResp.GetTotalSuccessful(),
				TotalDegraded:   summaryResp.GetTotalDegraded(),
				TotalFailed:     summaryResp.GetTotalFailed(),
				P50:             summaryResp.GetP50(),
				P75:             summaryResp.GetP75(),
				P90:             summaryResp.GetP90(),
				P95:             summaryResp.GetP95(),
				P99:             summaryResp.GetP99(),
				TimeRange:       timeRangeStr,
				LastPingAt:      summaryResp.GetLastPingAt(),
			}
		}
		return output.PrintJSON(infoOutput)
	}

	// Section 1: Monitor config
	data := [][]string{
		{"ID", fmt.Sprintf("%d", monitor.ID)},
	}
	if statusResp != nil {
		data = append(data, []string{"Status", colorizeStatus(globalStatus)})
	}
	data = append(data, []string{"Name", monitor.Name})
	if monitor.Description != "" {
		data = append(data, []string{"Description", monitor.Description})
	}
	data = append(data, []string{"Kind", monitor.JobType})
	data = append(data, []string{"Endpoint", monitor.URL})
	if monitor.Method != "" {
		data = append(data, []string{"Method", monitor.Method})
	}

	data = append(data, []string{"Frequency", monitor.Periodicity})

	regionGroups := groupRegionsByProvider(regions)
	providers := []string{"Fly.io", "Koyeb", "Railway"}
	for _, provider := range providers {
		codes := regionGroups[provider]
		if len(codes) > 0 {
			data = append(data, []string{fmt.Sprintf("Locations (%s)", provider), strings.Join(codes, ", ")})
		}
	}
	if len(privateLocationIDs) > 0 {
		labels := privatelocation.Labels(privateLocationIDs, locationRefs, true)
		data = append(data, []string{"Locations (Private)", strings.Join(labels, ", ")})
	}

	data = append(data, []string{"Active", fmt.Sprintf("%t", monitor.Active)})
	data = append(data, []string{"Public", fmt.Sprintf("%t", monitor.Public)})

	if monitor.Timeout > 0 {
		data = append(data, []string{"Timeout", fmt.Sprintf("%d ms", monitor.Timeout)})
	}
	if monitor.DegradedAfter > 0 {
		data = append(data, []string{"Degraded After", fmt.Sprintf("%d ms", monitor.DegradedAfter)})
	}

	if monitor.Body != "" {
		data = append(data, []string{"Body", output.Truncate(monitor.Body, 40)})
	}
	output.RenderKeyValueTo(w, "Monitor:", data)

	// Section 2: Assertions
	if len(monitor.Assertions) > 0 {
		fmt.Fprintln(w)
		var assertionData [][]string
		for _, a := range monitor.Assertions {
			val := fmt.Sprintf("%s %v", a.Compare, a.Target)
			if a.Key != "" {
				val = fmt.Sprintf("%s %s %v", a.Key, a.Compare, a.Target)
			}
			assertionData = append(assertionData, []string{a.Type, val})
		}
		output.RenderKeyValueTo(w, "Assertions:", assertionData)
	}

	// Section 3: Region status
	if statusResp != nil && len(statusResp.GetRegions()) > 0 {
		fmt.Fprintln(w)
		var regionData [][]string
		for _, rs := range statusResp.GetRegions() {
			regionData = append(regionData, []string{
				regionProviderLabel(rs.GetRegion()),
				colorizeStatus(monitorStatusToString(rs.GetStatus())),
			})
		}
		output.RenderKeyValueTo(w, "Region Status:", regionData)
	}

	// Section 4: Summary
	if summaryResp != nil {
		fmt.Fprintln(w)
		summaryData := [][]string{
			{"Total Successful", fmt.Sprintf("%d", summaryResp.GetTotalSuccessful())},
			{"Total Degraded", fmt.Sprintf("%d", summaryResp.GetTotalDegraded())},
			{"Total Failed", fmt.Sprintf("%d", summaryResp.GetTotalFailed())},
			{"P50 Latency", fmt.Sprintf("%d ms", summaryResp.GetP50())},
			{"P75 Latency", fmt.Sprintf("%d ms", summaryResp.GetP75())},
			{"P90 Latency", fmt.Sprintf("%d ms", summaryResp.GetP90())},
			{"P95 Latency", fmt.Sprintf("%d ms", summaryResp.GetP95())},
			{"P99 Latency", fmt.Sprintf("%d ms", summaryResp.GetP99())},
		}
		if summaryResp.GetLastPingAt() != "" {
			summaryData = append(summaryData, []string{"Last Ping", output.FormatHumanTimestamp(summaryResp.GetLastPingAt())})
		}
		output.RenderKeyValueTo(w, fmt.Sprintf("Summary (%s):", timeRangeStr), summaryData)
	}

	return nil
}

func heartbeatPingKindToString(k monitorv1.HeartbeatPingKind) string {
	switch k {
	case monitorv1.HeartbeatPingKind_HEARTBEAT_PING_KIND_SUCCESS:
		return "success"
	case monitorv1.HeartbeatPingKind_HEARTBEAT_PING_KIND_FAIL:
		return "fail"
	default:
		return ""
	}
}

// formatSeconds renders a duration in its largest whole unit, so 86400 reads as
// "1d" and 5400 as "90m".
func formatSeconds(seconds int64) string {
	for _, u := range []struct {
		size int64
		name string
	}{{86400, "d"}, {3600, "h"}, {60, "m"}} {
		if seconds >= u.size && seconds%u.size == 0 {
			return fmt.Sprintf("%d%s", seconds/u.size, u.name)
		}
	}
	return fmt.Sprintf("%ds", seconds)
}

// showHeartbeatMonitorInfo has its own view because the job pings OpenStatus: there
// are no regions, and no latency to report (the API returns the percentiles as 0).
// Status comes from the monitor itself, so GetMonitorStatus is not called.
func showHeartbeatMonitorInfoTo(ctx context.Context, w io.Writer, client monitorv1connect.MonitorServiceClient, m *monitorv1.HeartbeatMonitor, timeRange monitorv1.TimeRange, timeRangeStr string, showPingURL bool) error {
	monitor, err := heartbeatMonitorToLocal(m)
	if err != nil {
		return err
	}
	status := monitorStatusToString(m.GetStatus())

	summaryResp, err := client.GetMonitorSummary(ctx, &monitorv1.GetMonitorSummaryRequest{
		Id:        m.GetId(),
		TimeRange: timeRange,
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "Warning: could not fetch monitor summary:", err)
		summaryResp = nil
	}

	if output.IsJSONOutput() {
		infoOutput := MonitorInfoOutput{Monitor: monitor, Status: status}
		if showPingURL {
			infoOutput.PingURL = m.GetPingUrl()
		}
		if summaryResp != nil {
			infoOutput.Summary = &SummaryOutput{
				TotalSuccessful: summaryResp.GetTotalSuccessful(),
				TotalDegraded:   summaryResp.GetTotalDegraded(),
				TotalFailed:     summaryResp.GetTotalFailed(),
				TimeRange:       timeRangeStr,
				LastPingAt:      summaryResp.GetLastPingAt(),
			}
		}
		return output.PrintJSON(infoOutput)
	}

	lastPing := "never"
	if monitor.LastPingAt != "" {
		lastPing = output.FormatHumanTimestamp(monitor.LastPingAt)
		if monitor.LastPingKind != "" {
			lastPing = fmt.Sprintf("%s (%s)", lastPing, monitor.LastPingKind)
		}
	}

	data := [][]string{
		{"ID", fmt.Sprintf("%d", monitor.ID)},
		{"Status", colorizeStatus(status)},
		{"Name", monitor.Name},
	}
	if monitor.Description != "" {
		data = append(data, []string{"Description", monitor.Description})
	}
	data = append(data,
		[]string{"Kind", monitor.JobType},
		[]string{"Period", formatSeconds(monitor.Period)},
		[]string{"Grace", formatSeconds(monitor.Grace)},
		[]string{"Last Ping", lastPing},
		[]string{"Next Due", nextDueLabel(monitor)},
	)
	if showPingURL {
		data = append(data, []string{"Ping URL", m.GetPingUrl()})
	}
	data = append(data,
		[]string{"Active", fmt.Sprintf("%t", monitor.Active)},
		[]string{"Public", fmt.Sprintf("%t", monitor.Public)},
	)

	output.RenderKeyValueTo(w, "Monitor:", data)

	if summaryResp != nil {
		fmt.Fprintln(w)
		output.RenderKeyValueTo(w, fmt.Sprintf("Summary (%s):", timeRangeStr), [][]string{
			{"Successful Pings", fmt.Sprintf("%d", summaryResp.GetTotalSuccessful())},
			{"Failed Pings", fmt.Sprintf("%d", summaryResp.GetTotalFailed())},
		})
	}

	if !showPingURL && !output.IsQuiet() {
		fmt.Fprintln(w)
		if w == os.Stdout {
			output.PrintHint("Run with --show-ping-url to reveal the ping URL.")
		} else {
			fmt.Fprintln(w, "Run with --show-ping-url to reveal the ping URL.")
		}
	}

	return nil
}

// nextDueLabel explains an empty next_due_at: the API leaves it unset while the
// monitor is paused and until the first ping arrives.
func nextDueLabel(m Monitor) string {
	switch {
	case m.NextDueAt != "":
		return output.FormatHumanTimestamp(m.NextDueAt)
	case !m.Active:
		return "paused"
	default:
		return "after first ping"
	}
}

func GetMonitorInfoCmd() *cli.Command {
	monitorInfoCmd := cli.Command{
		Name:  "info",
		Usage: "Get monitor details, live status, and metrics",
		UsageText: `openstatus monitors info <MonitorID>
  openstatus monitors info 12345
  openstatus monitors info 12345 --time-range 7d
  openstatus monitors info 12345 --show-ping-url`,
		Description: "Fetch the monitor information including configuration, live status per region, and summary metrics. The ping URL of a heartbeat monitor is hidden unless --show-ping-url is passed.",
		Action: func(ctx context.Context, cmd *cli.Command) error {
			if cmd.Bool("watch") && cmd.Bool("web") {
				return output.UsageErrorf("--watch and --web cannot be used together")
			}
			var watchInterval time.Duration
			if cmd.Bool("watch") {
				if output.IsJSONOutput() {
					return output.UsageErrorf("--watch cannot be used with --json")
				}
				var err error
				watchInterval, err = output.ParseInterval(cmd.String("interval"), 10*time.Second)
				if err != nil {
					return err
				}
			}

			apiKey, authSource, err := auth.ResolveAccessTokenWithSource(ctx, cmd)
			if err != nil {
				return err
			}
			monitorId := cmd.Args().Get(0)
			if monitorId == "" && wizard.CanPrompt() {
				monitorId, err = pickMonitorID(ctx, NewMonitorClient(apiKey), false)
				if err != nil {
					return err
				}
			}
			timeRangeStr := cmd.String("time-range")
			timeRange, err := parseTimeRange(timeRangeStr)
			if err != nil {
				return err
			}
			if cmd.Bool("watch") {
				return output.Watch(ctx, watchInterval, func(ctx context.Context, w io.Writer) error {
					freshKey, err := auth.ResolveAccessToken(ctx, cmd)
					if err != nil {
						return err
					}
					return getMonitorInfoTo(ctx, w, api.DefaultHTTPClient, freshKey, monitorId, timeRange, timeRangeStr, cmd.Bool("show-ping-url"), nil)
				})
			}
			s := output.StartSpinner("Fetching monitor details...")
			err = GetMonitorInfo(ctx, api.DefaultHTTPClient, apiKey, monitorId, timeRange, timeRangeStr, cmd.Bool("show-ping-url"), s)
			if err != nil {
				return err
			}
			if cmd.Bool("web") {
				return whoami.OpenDashboardResource(ctx, api.DefaultHTTPClient, apiKey, authSource, "monitors", monitorId)
			}
			return nil
		},
		Flags: []cli.Flag{
			&cli.StringFlag{
				Name:    "access-token",
				Usage:   "OpenStatus API Access Token",
				Aliases: []string{"t"},
			},
			&cli.StringFlag{
				Name:  "time-range",
				Usage: "Time range for summary metrics (1d, 7d, 14d)",
				Value: "1d",
			},
			&cli.BoolFlag{
				Name:  "show-ping-url",
				Usage: "Reveal the ping URL of a heartbeat monitor",
			},
			&cli.BoolFlag{
				Name:  "web",
				Usage: "Open the monitor in the OpenStatus dashboard",
			},
			&cli.BoolFlag{
				Name:    "watch",
				Aliases: []string{"w"},
				Usage:   "Refresh monitor status continuously",
			},
			&cli.StringFlag{
				Name:  "interval",
				Usage: "Polling interval for --watch (e.g. 5s, 10s, 1m)",
				Value: "10s",
			},
		},
	}
	return &monitorInfoCmd
}
