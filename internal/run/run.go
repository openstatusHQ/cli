package run

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/fatih/color"
	"github.com/urfave/cli/v3"

	"github.com/openstatusHQ/cli/internal/api"
	"github.com/openstatusHQ/cli/internal/auth"
	output "github.com/openstatusHQ/cli/internal/cli"
	"github.com/openstatusHQ/cli/internal/config"
	"github.com/openstatusHQ/cli/internal/monitors"
)

type runRegionResult struct {
	Region  string `json:"region"`
	Latency int64  `json:"latency"`
	Status  string `json:"status"`
	Error   string `json:"error,omitempty"`
}

type runMonitorResult struct {
	MonitorID string            `json:"monitor_id"`
	Results   []runRegionResult `json:"results"`
	Error     string            `json:"error,omitempty"`
}

// failed reports whether a region did not pass. "unknown" counts as a failure:
// an unverified check must not let the run succeed.
func (r runRegionResult) failed() bool {
	return r.Status != "pass"
}

// failed reports whether the monitor could not be triggered or any region did
// not pass.
func (r runMonitorResult) failed() bool {
	return r.Error != "" || slices.ContainsFunc(r.Results, runRegionResult.failed)
}

// MonitorTrigger triggers a monitor run and returns the results without printing.
func MonitorTrigger(ctx context.Context, httpClient *http.Client, apiKey string, monitorId string) (runMonitorResult, error) {
	if monitorId == "" {
		return runMonitorResult{}, output.UsageErrorf("monitor ID is required")
	}

	url := fmt.Sprintf("%s/monitor/%s/run", api.APIBaseURL, monitorId)

	client := &http.Client{
		Timeout:   2 * time.Minute,
		Transport: httpClient.Transport,
	}

	payload := strings.NewReader("{}")

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, payload)
	if err != nil {
		return runMonitorResult{}, err
	}
	req.Header.Add("x-openstatus-key", apiKey)
	res, err := client.Do(req)
	if err != nil {
		return runMonitorResult{}, err
	}
	defer res.Body.Close()

	switch {
	case res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden:
		return runMonitorResult{}, output.NewError(output.KindUnauthenticated, "authentication failed (HTTP %d). Check your API token", res.StatusCode)
	case res.StatusCode == http.StatusNotFound:
		return runMonitorResult{}, output.NewError(output.KindNotFound, "monitor %s not found", monitorId)
	case res.StatusCode != http.StatusOK:
		return runMonitorResult{}, fmt.Errorf("failed to trigger monitor test (HTTP %d)", res.StatusCode)
	}
	body, err := io.ReadAll(res.Body)
	if err != nil {
		return runMonitorResult{}, fmt.Errorf("failed to read response body: %w", err)
	}

	var result []json.RawMessage
	err = json.Unmarshal(body, &result)
	if err != nil {
		return runMonitorResult{}, err
	}

	regionResults := []runRegionResult{}
	for _, r := range result {
		rr := monitors.RunResult{}

		if err := json.Unmarshal(r, &rr); err != nil {
			return runMonitorResult{}, fmt.Errorf("unable to unmarshal: %w", err)
		}

		entry := runRegionResult{
			Region:  rr.Region,
			Latency: rr.Latency,
			Status:  "pass",
		}

		switch rr.JobType {
		case "tcp":
			var tcp monitors.TCPRunResult
			if err := json.Unmarshal(r, &tcp); err != nil {
				return runMonitorResult{}, fmt.Errorf("unable to unmarshal: %w", err)
			}
			if tcp.ErrorMessage != "" {
				entry.Status = "fail"
				entry.Error = tcp.ErrorMessage
			}
		case "icmp":
			var icmpResult monitors.ICMPRunResult
			if err := json.Unmarshal(r, &icmpResult); err != nil {
				return runMonitorResult{}, fmt.Errorf("unable to unmarshal: %w", err)
			}
			if icmpResult.ErrorMessage != "" {
				entry.Status = "fail"
				entry.Error = icmpResult.ErrorMessage
			}
		case "http":
			var httpResult monitors.HTTPRunResult
			if err := json.Unmarshal(r, &httpResult); err != nil {
				return runMonitorResult{}, fmt.Errorf("unable to unmarshal: %w", err)
			}
			if httpResult.Error != "" {
				entry.Status = "fail"
				entry.Error = httpResult.Error
			}
		default:
			entry.Status = "unknown"
			entry.Error = fmt.Sprintf("unknown job type: %s", rr.JobType)
		}

		regionResults = append(regionResults, entry)
	}

	return runMonitorResult{
		MonitorID: monitorId,
		Results:   regionResults,
	}, nil
}

// printMonitorResult prints a single monitor's results to stdout.
func printMonitorResult(res runMonitorResult) {
	fmt.Println(output.Bold(fmt.Sprintf("Monitor: %s", res.MonitorID)))
	tbl := output.NewTable("Region", "Latency (ms)", "Status")

	for _, entry := range res.Results {
		tbl.AddRow(entry.Region, entry.Latency, output.StatusBadge(entry.Status))
	}
	tbl.Print()

	if res.failed() {
		fmt.Println(color.RedString("Some regions failed or could not be verified"))
	} else {
		output.PrintSuccess("All regions passed")
	}
	fmt.Println()
}

func RunCmd() *cli.Command {
	runCmd := cli.Command{
		Name:    "run",
		Aliases: []string{"r"},
		Usage:   "Run your uptime tests",
		UsageText: `openstatus run
  openstatus run --config custom-config.yaml`,
		Description: `Run the uptime tests defined in the config.openstatus.yaml.
The config file should be in the following format:

tests:
  ids:
     - monitor-id-1
     - monitor-id-2

     `,
		Action: func(ctx context.Context, cmd *cli.Command) error {
			apiKey, err := auth.ResolveAccessToken(ctx, cmd)
			if err != nil {
				return err
			}

			path := cmd.String("config")
			if path != "" {
				if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
					return output.UsageErrorf("Config does not exist")
				}
			}

			conf, err := config.ReadConfig(path)
			if err != nil {
				return output.UsageErrorf("%w", err)
			}
			size := len(conf.Tests.Ids)

			s := output.StartSpinner(fmt.Sprintf("Running %d monitor tests...", size))

			// Each goroutine writes only its own index, so no locking is needed.
			results := make([]runMonitorResult, size)
			errs := make([]error, size)
			var completed atomic.Int32
			var wg sync.WaitGroup
			for i, id := range conf.Tests.Ids {
				wg.Go(func() {
					monitorID := strconv.Itoa(id)
					res, err := MonitorTrigger(ctx, api.DefaultHTTPClient, apiKey, monitorID)
					if err != nil {
						errs[i] = err
						res = runMonitorResult{MonitorID: monitorID, Results: []runRegionResult{}, Error: err.Error()}
					}
					results[i] = res
					done := completed.Add(1)
					output.UpdateSpinner(s, fmt.Sprintf("Running monitor tests (%d/%d complete)...", done, size))
				})
			}
			wg.Wait()
			output.StopSpinner(s)

			var hasErrors bool
			for _, r := range results {
				if r.failed() {
					hasErrors = true
				}
			}

			// Print results sequentially to avoid interleaved output
			if output.IsJSONOutput() {
				if err := output.PrintJSON(results); err != nil {
					return err
				}
			} else if !output.IsQuiet() {
				for _, r := range results {
					if r.Error != "" {
						fmt.Printf("Monitor %s: %s\n\n", r.MonitorID, r.Error)
						continue
					}
					printMonitorResult(r)
				}
			}

			// When no monitor could be triggered at all (bad token, API down),
			// the run itself failed: report why so CI can tell it from failed checks.
			if size > 0 && !slices.Contains(errs, nil) {
				return errs[0]
			}
			if hasErrors {
				return output.NewError(output.KindChecksFailed, "Some tests failed")
			}
			return nil
		},
		Flags: []cli.Flag{
			&cli.StringFlag{
				Name:        "config",
				Usage:       "The configuration file",
				DefaultText: "config.openstatus.yaml",
				Value:       "config.openstatus.yaml",
			},
			&cli.StringFlag{
				Name:    "access-token",
				Usage:   "OpenStatus API Access Token",
				Aliases: []string{"t"},
				Sources: cli.EnvVars("OPENSTATUS_API_TOKEN"),
			},
		},
	}
	return &runCmd
}
