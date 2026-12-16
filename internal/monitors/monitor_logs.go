package monitors

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"time"

	"buf.build/gen/go/openstatus/api/connectrpc/gosimple/openstatus/monitor/v1/monitorv1connect"
	monitorv1 "buf.build/gen/go/openstatus/api/protocolbuffers/go/openstatus/monitor/v1"
	"connectrpc.com/connect"
	"github.com/fatih/color"
	"github.com/urfave/cli/v3"

	"github.com/openstatusHQ/cli/internal/auth"
	output "github.com/openstatusHQ/cli/internal/cli"
	"github.com/openstatusHQ/cli/internal/wizard"
)

type responseLogEntry struct {
	ID            string `json:"id"`
	MonitorID     string `json:"monitor_id"`
	StatusCode    int32  `json:"status_code,omitempty"`
	Latency       int32  `json:"latency_ms"`
	Region        string `json:"region"`
	RequestStatus string `json:"request_status"`
	Trigger       string `json:"trigger"`
	Timestamp     string `json:"timestamp"`
}

type responseLogListOutput struct {
	Logs       []responseLogEntry `json:"logs"`
	Pagination *paginationOutput  `json:"pagination"`
}

type paginationOutput struct {
	Limit      int32 `json:"limit"`
	Offset     int32 `json:"offset"`
	HasMore    bool  `json:"has_more"`
	NextOffset int32 `json:"next_offset,omitempty"`
}

func requestStatusToString(s monitorv1.HTTPResponseLogRequestStatus) string {
	switch s {
	case monitorv1.HTTPResponseLogRequestStatus_HTTP_RESPONSE_LOG_REQUEST_STATUS_SUCCESS:
		return "success"
	case monitorv1.HTTPResponseLogRequestStatus_HTTP_RESPONSE_LOG_REQUEST_STATUS_ERROR:
		return "error"
	case monitorv1.HTTPResponseLogRequestStatus_HTTP_RESPONSE_LOG_REQUEST_STATUS_DEGRADED:
		return "degraded"
	default:
		return "unknown"
	}
}

func triggerToString(t monitorv1.HTTPResponseLogTrigger) string {
	switch t {
	case monitorv1.HTTPResponseLogTrigger_HTTP_RESPONSE_LOG_TRIGGER_CRON:
		return "cron"
	case monitorv1.HTTPResponseLogTrigger_HTTP_RESPONSE_LOG_TRIGGER_API:
		return "api"
	default:
		return "unknown"
	}
}

func colorizeRequestStatus(status string) string {
	return output.StatusBadge(status)
}

func formatUnixMillis(ms int64) string {
	return time.UnixMilli(ms).UTC().Format(time.RFC3339)
}

func parseRFC3339ToUnixMillis(s string) (int64, error) {
	t, err := output.ParseRelativeOrRFC3339(s, time.Now().UTC(), true)
	if err != nil {
		return 0, err
	}
	return t.UnixMilli(), nil
}

func ListMonitorResponseLogs(
	ctx context.Context,
	client monitorv1connect.MonitorServiceClient,
	monitorId string,
	limit int32,
	offset int32,
	from string,
	to string,
	s *output.Spinner,
) error {
	if monitorId == "" {
		output.StopSpinner(s)
		fmt.Fprintln(os.Stderr, "Usage: openstatus monitors logs <monitor-id>")
		fmt.Fprintln(os.Stderr, "")
		fmt.Fprintln(os.Stderr, "Example: openstatus monitors logs 12345")
		return output.UsageErrorf("monitor ID is required")
	}

	req := &monitorv1.ListMonitorHTTPResponseLogsRequest{
		Id: monitorId,
	}

	if limit > 0 {
		req.SetLimit(limit)
	}
	if offset > 0 {
		req.SetOffset(offset)
	}

	var fromMs, toMs int64
	if from != "" {
		var err error
		fromMs, err = parseRFC3339ToUnixMillis(from)
		if err != nil {
			output.StopSpinner(s)
			return err
		}
		req.SetFromTimestamp(fromMs)
	}
	if to != "" {
		var err error
		toMs, err = parseRFC3339ToUnixMillis(to)
		if err != nil {
			output.StopSpinner(s)
			return err
		}
		req.SetToTimestamp(toMs)
	}
	if from != "" && to != "" && fromMs >= toMs {
		output.StopSpinner(s)
		return output.UsageErrorf("--from must be before --to")
	}

	resp, err := client.ListMonitorHTTPResponseLogs(ctx, req)
	if err != nil {
		err = explainHeartbeatLogsError(ctx, client, monitorId, err)
	}
	output.StopSpinner(s)
	if err != nil {
		return output.FormatError(err, "response logs", monitorId)
	}

	logs := resp.GetLogs()
	entries := make([]responseLogEntry, 0, len(logs))
	for _, l := range logs {
		entries = append(entries, responseLogEntry{
			ID:            l.GetId(),
			MonitorID:     l.GetMonitorId(),
			StatusCode:    l.GetStatusCode(),
			Latency:       l.GetLatency(),
			Region:        regionToString(l.GetRegion()),
			RequestStatus: requestStatusToString(l.GetRequestStatus()),
			Trigger:       triggerToString(l.GetTrigger()),
			Timestamp:     formatUnixMillis(l.GetTimestamp()),
		})
	}

	var pagination *paginationOutput
	if p := resp.GetPagination(); p != nil {
		pagination = &paginationOutput{
			Limit:      p.GetLimit(),
			Offset:     p.GetOffset(),
			HasMore:    p.GetHasMore(),
			NextOffset: p.GetNextOffset(),
		}
	}

	if output.IsJSONOutput() {
		return output.PrintJSON(responseLogListOutput{
			Logs:       entries,
			Pagination: pagination,
		})
	}

	if output.IsQuiet() {
		for _, e := range entries {
			fmt.Println(e.ID)
		}
		return nil
	}

	if len(entries) == 0 {
		fmt.Println("No response logs found")
		return nil
	}

	tbl := output.NewTable("ID", "Status", "Code", "Latency (ms)", "Region", "Timestamp")

	for _, e := range entries {
		tbl.AddRow(e.ID, colorizeRequestStatus(e.RequestStatus), e.StatusCode, e.Latency, e.Region, output.FormatHumanTimestamp(e.Timestamp))
	}

	tbl.Print()

	if pagination != nil && pagination.HasMore {
		output.PaginationHint("Showing %d results. Use --offset %d to see the next page.", len(entries), pagination.NextOffset)
	}

	return nil
}

// explainHeartbeatLogsError replaces the API's rejection with an actionable message
// when the monitor is a heartbeat, whose pings have their own command. Permission
// denied is included because the server checks the plan before the monitor type, so
// without this a workspace lacking response logs would be told its token is wrong.
func explainHeartbeatLogsError(ctx context.Context, client monitorv1connect.MonitorServiceClient, monitorId string, err error) error {
	switch connect.CodeOf(err) {
	case connect.CodeInvalidArgument, connect.CodePermissionDenied:
	default:
		return err
	}
	resp, getErr := client.GetMonitor(ctx, &monitorv1.GetMonitorRequest{Id: monitorId})
	if getErr != nil || !resp.GetMonitor().HasHeartbeat() {
		return err
	}
	return output.NewError(output.KindInvalidArgument,
		"monitor %s is a heartbeat monitor and has no response logs. Run 'openstatus monitors pings %s' to list its pings, or 'openstatus monitors info %s' for its last ping and totals",
		monitorId, monitorId, monitorId)
}

func ListMonitorResponseLogsWithHTTPClient(ctx context.Context, httpClient *http.Client, apiKey string, monitorId string, limit int32, offset int32, from string, to string) error {
	client := NewMonitorClientWithHTTPClient(httpClient, apiKey)
	return ListMonitorResponseLogs(ctx, client, monitorId, limit, offset, from, to, nil)
}

// FollowMonitorResponseLogs polls for monitor HTTP response logs until ctx is
// cancelled, printing unseen rows oldest-first without duplicating earlier rows.
func FollowMonitorResponseLogs(
	ctx context.Context,
	client monitorv1connect.MonitorServiceClient,
	monitorId string,
	limit int32,
	from string,
	interval time.Duration,
	w io.Writer,
) error {
	if monitorId == "" {
		return output.UsageErrorf("monitor ID is required")
	}
	if output.IsJSONOutput() {
		return output.UsageErrorf("--follow cannot be used with --json")
	}
	if limit <= 0 {
		limit = 25
	}

	var fromMs int64
	if from != "" {
		var err error
		fromMs, err = parseRFC3339ToUnixMillis(from)
		if err != nil {
			return err
		}
	}

	seen := make(map[string]struct{})
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	first := true
	for {
		req := &monitorv1.ListMonitorHTTPResponseLogsRequest{
			Id: monitorId,
		}
		req.SetLimit(limit)
		if fromMs > 0 {
			req.SetFromTimestamp(fromMs)
		}

		resp, err := client.ListMonitorHTTPResponseLogs(ctx, req)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			err = explainHeartbeatLogsError(ctx, client, monitorId, err)
			formatted := output.FormatError(err, "response logs", monitorId)
			if first {
				return formatted
			}
			output.PrintWarning("Could not refresh response logs: %v", formatted)
		} else {
			logs := resp.GetLogs()
			var fresh []responseLogEntry
			for _, l := range logs {
				if _, ok := seen[l.GetId()]; ok {
					continue
				}
				seen[l.GetId()] = struct{}{}
				fresh = append(fresh, responseLogEntry{
					ID:            l.GetId(),
					MonitorID:     l.GetMonitorId(),
					StatusCode:    l.GetStatusCode(),
					Latency:       l.GetLatency(),
					Region:        regionToString(l.GetRegion()),
					RequestStatus: requestStatusToString(l.GetRequestStatus()),
					Trigger:       triggerToString(l.GetTrigger()),
					Timestamp:     formatUnixMillis(l.GetTimestamp()),
				})
			}

			// API returns newest-first; reverse unseen items so streaming reads naturally top-to-bottom.
			slices.Reverse(fresh)

			if first {
				if output.IsQuiet() {
					for _, e := range fresh {
						fmt.Fprintln(w, e.ID)
					}
				} else if len(fresh) > 0 {
					tbl := output.NewTableTo(w, "ID", "Status", "Code", "Latency (ms)", "Region", "Timestamp")
					for _, e := range fresh {
						tbl.AddRow(e.ID, colorizeRequestStatus(e.RequestStatus), e.StatusCode, e.Latency, e.Region, output.FormatHumanTimestamp(e.Timestamp))
					}
					tbl.Print()
				} else {
					fmt.Fprintln(w, "Waiting for response logs...")
				}
				if w == os.Stdout && !output.IsQuiet() {
					msg := fmt.Sprintf("Following response logs (every %s) · Ctrl-C to stop", interval)
					if !color.NoColor {
						fmt.Fprintln(os.Stderr, color.New(color.Faint).Sprint(msg))
					} else {
						fmt.Fprintln(os.Stderr, msg)
					}
				}
			} else if len(fresh) > 0 {
				for _, e := range fresh {
					if output.IsQuiet() {
						fmt.Fprintln(w, e.ID)
						continue
					}
					id := e.ID
					if !color.NoColor {
						id = color.YellowString(id)
					}
					fmt.Fprintf(w, "%-10s  %-10s  %-4d  %-12d  %-6s  %s\n",
						id,
						colorizeRequestStatus(e.RequestStatus),
						e.StatusCode,
						e.Latency,
						e.Region,
						output.FormatHumanTimestamp(e.Timestamp),
					)
				}
			}
		}

		first = false
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}

func GetMonitorLogsCmd() *cli.Command {
	return &cli.Command{
		Name:  "logs",
		Usage: "List HTTP response logs for a monitor",
		UsageText: `openstatus monitors logs <MonitorID>
  openstatus monitors logs 12345
  openstatus monitors logs 12345 --limit 10
  openstatus monitors logs 12345 --limit 5 --offset 5
  openstatus monitors logs 12345 --from 2026-05-06T00:00:00Z --to 2026-05-07T00:00:00Z`,
		Description: "List HTTP response logs for a monitor from the 14-day retention window. Supports pagination and time filtering.",
		Flags: []cli.Flag{
			&cli.StringFlag{
				Name:    "access-token",
				Usage:   "OpenStatus API Access Token",
				Aliases: []string{"t"},
			},
			&cli.IntFlag{
				Name:  "limit",
				Usage: "Maximum number of logs to return (1-100)",
			},
			&cli.IntFlag{
				Name:  "offset",
				Usage: "Number of logs to skip for pagination",
			},
			&cli.StringFlag{
				Name:  "from",
				Usage: "Start of time window (RFC 3339 or relative, e.g. 1h, 7d)",
			},
			&cli.StringFlag{
				Name:  "to",
				Usage: "End of time window (RFC 3339 or relative, e.g. now, 10m)",
			},
			&cli.BoolFlag{
				Name:    "follow",
				Aliases: []string{"f"},
				Usage:   "Stream new response logs continuously",
			},
			&cli.StringFlag{
				Name:  "interval",
				Usage: "Polling interval for --follow (e.g. 5s, 10s)",
				Value: "5s",
			},
		},
		Action: func(ctx context.Context, cmd *cli.Command) error {
			apiKey, err := auth.ResolveAccessToken(ctx, cmd)
			if err != nil {
				return err
			}
			monitorId := cmd.Args().Get(0)
			client := NewMonitorClient(apiKey)
			if monitorId == "" && wizard.CanPrompt() {
				monitorId, err = pickMonitorID(ctx, client, false)
				if err != nil {
					return err
				}
			}
			if cmd.Bool("follow") {
				if cmd.Int("offset") > 0 {
					return output.UsageErrorf("--follow cannot be used with --offset")
				}
				if cmd.String("to") != "" {
					return output.UsageErrorf("--follow cannot be used with --to")
				}
				interval, err := output.ParseInterval(cmd.String("interval"), 5*time.Second)
				if err != nil {
					return err
				}
				return FollowMonitorResponseLogs(
					ctx,
					client,
					monitorId,
					int32(cmd.Int("limit")),
					cmd.String("from"),
					interval,
					os.Stdout,
				)
			}
			s := output.StartSpinner("Fetching response logs...")
			err = ListMonitorResponseLogs(
				ctx,
				client,
				monitorId,
				int32(cmd.Int("limit")),
				int32(cmd.Int("offset")),
				cmd.String("from"),
				cmd.String("to"),
				s,
			)
			if err != nil {
				return err
			}
			return nil
		},
	}
}
