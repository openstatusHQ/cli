package check

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"

	"github.com/urfave/cli/v3"

	output "github.com/openstatusHQ/cli/internal/cli"
)

func CheckCmd() *cli.Command {
	return &cli.Command{
		Name:    "check",
		Aliases: []string{"c"},
		Usage:   "Run an HTTP check against a URL from 28 global regions",
		UsageText: `openstatus check <URL>
  openstatus check https://openstat.us
  openstatus check openstat.us --sort latency
  openstatus check https://openstat.us --region fra,iad --timing
  openstatus check https://openstat.us -X POST -H 'Authorization: Bearer …' -d '{"ping":true}'
  openstatus check https://openstat.us -d @payload.json
  openstatus check https://openstat.us --json | jq '.summary'`,
		Description: `Run a one-shot HTTP check against a URL from 28 global regions.

The check is executed by the public OpenStatus speed checker. No API token is
required. Bare hostnames default to https://.

By default, results stream to the terminal as regions report back (--sort arrival).
Pass --sort latency|region|status to sort results, --region to filter regions,
--timing to see DNS/Connection/TLS/TTFB/Transfer breakdowns, or --json for
machine-readable output.

Rate limit: 3 requests per 60 seconds.`,
		Flags: []cli.Flag{
			&cli.StringFlag{
				Name:    "method",
				Aliases: []string{"X"},
				Usage:   "HTTP method",
				Value:   http.MethodGet,
			},
			&cli.StringSliceFlag{
				Name:    "header",
				Aliases: []string{"H"},
				Usage:   "Header in \"Key: Value\" form (repeatable)",
			},
			&cli.StringFlag{
				Name:    "body",
				Aliases: []string{"d"},
				Usage:   "Request body. Use @filename to read a file, @- for stdin.",
			},
			&cli.BoolFlag{
				Name:  "timing",
				Usage: "Show DNS/Connection/TLS/TTFB/Transfer phases",
			},
			&cli.StringFlag{
				Name:  "sort",
				Usage: "Sort results by: arrival, latency, region, or status",
				Value: "arrival",
			},
			&cli.StringSliceFlag{
				Name:  "region",
				Usage: "Filter output to specific region codes, e.g. fra,iad (repeatable or comma-separated)",
			},
			&cli.BoolFlag{
				Name:  "open",
				Usage: "Open the shareable check report in your browser",
			},
		},
		Action: runCheck,
	}
}

func runCheck(ctx context.Context, cmd *cli.Command) error {
	rawURL := cmd.Args().Get(0)
	if rawURL == "" {
		return output.UsageErrorf("URL is required.\n\nUsage: openstatus check <URL>\nExample: openstatus check https://openstat.us")
	}
	normalizedURL, err := normalizeURL(rawURL)
	if err != nil {
		return err
	}

	sortMode, err := parseSortMode(cmd.String("sort"))
	if err != nil {
		return err
	}
	regionFilter := parseRegionFilter(cmd.StringSlice("region"))

	headers, err := parseHeaders(cmd.StringSlice("header"))
	if err != nil {
		return err
	}

	body, err := resolveBody(cmd.String("body"))
	if err != nil {
		return err
	}

	payload := Payload{
		URL:     normalizedURL,
		Method:  strings.ToUpper(cmd.String("method")),
		Headers: headers,
		Body:    body,
	}

	timing := cmd.Bool("timing")

	spinner := output.StartSpinner(fmt.Sprintf("Checking %s…", normalizedURL))
	var renderer *Renderer
	if !output.IsJSONOutput() && !output.IsQuiet() {
		renderer = NewRenderer(os.Stdout, timing)
	}

	seen := 0
	onRow := func(r RegionResult) {
		seen++
		if sortMode != "arrival" {
			output.UpdateSpinner(spinner, fmt.Sprintf("Checking %s (%d regions)…", normalizedURL, seen))
			return
		}
		if len(regionFilter) > 0 && !regionFilter[strings.ToLower(r.Region)] {
			return
		}
		if renderer == nil {
			return
		}
		output.StopSpinner(spinner)
		spinner = nil
		renderer.Row(r)
	}

	results, checkID, runErr := Run(ctx, nil, payload, onRow)
	output.StopSpinner(spinner)

	if runErr != nil {
		return formatRunError(runErr)
	}

	results = filterResults(results, regionFilter)
	if sortMode != "arrival" {
		sortResults(results, sortMode)
		if renderer != nil {
			for _, r := range results {
				renderer.Row(r)
			}
		}
	}

	if output.IsJSONOutput() {
		if err := output.PrintJSON(buildJSONOutput(payload.URL, checkID, results)); err != nil {
			return err
		}
		if cmd.Bool("open") {
			if target := shareURL(checkID); target != "" {
				if err := output.OpenBrowser(target); err != nil {
					output.PrintWarning("could not open browser (%v). Visit: %s", err, target)
				}
			}
		}
		return nil
	}

	if renderer != nil {
		if len(regionFilter) > 0 && len(results) == 0 {
			output.PrintWarning("No regions matched --region filter.")
			return nil
		}
		renderer.Footer(payload.URL, results, checkID)
	}
	if cmd.Bool("open") {
		if target := shareURL(checkID); target != "" {
			if err := output.OpenBrowser(target); err != nil {
				output.PrintWarning("could not open browser (%v). Visit: %s", err, target)
			}
		}
	}
	return nil
}

func normalizeURL(raw string) (string, error) {
	if raw == "" {
		return "", output.UsageErrorf("invalid URL %q: missing scheme or host", raw)
	}
	candidate := raw
	if !strings.Contains(candidate, "://") {
		candidate = "https://" + candidate
	}
	u, err := url.Parse(candidate)
	if err != nil {
		return "", output.UsageErrorf("invalid URL %q: %w", raw, err)
	}
	if u.Scheme == "" || u.Host == "" {
		return "", output.UsageErrorf("invalid URL %q: missing scheme or host", raw)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", output.UsageErrorf("invalid URL %q: only http and https schemes are supported", raw)
	}
	return candidate, nil
}

func parseSortMode(raw string) (string, error) {
	mode := strings.ToLower(strings.TrimSpace(raw))
	switch mode {
	case "", "arrival":
		return "arrival", nil
	case "latency", "region", "status":
		return mode, nil
	default:
		return "", output.UsageErrorf("invalid --sort %q: must be arrival, latency, region, or status", raw)
	}
}

func parseRegionFilter(raw []string) map[string]bool {
	if len(raw) == 0 {
		return nil
	}
	filter := make(map[string]bool)
	for _, item := range raw {
		for _, part := range output.SplitList(item) {
			filter[strings.ToLower(part)] = true
		}
	}
	if len(filter) == 0 {
		return nil
	}
	return filter
}

func filterResults(results []RegionResult, filter map[string]bool) []RegionResult {
	if len(filter) == 0 {
		return results
	}
	out := make([]RegionResult, 0, len(results))
	for _, r := range results {
		if filter[strings.ToLower(r.Region)] {
			out = append(out, r)
		}
	}
	return out
}

func sortResults(results []RegionResult, mode string) {
	slices.SortStableFunc(results, func(a, b RegionResult) int {
		switch mode {
		case "latency":
			if a.Succeeded() != b.Succeeded() {
				if a.Succeeded() {
					return -1
				}
				return 1
			}
			if a.Latency != b.Latency {
				if a.Latency <= 0 {
					return 1
				}
				if b.Latency <= 0 {
					return -1
				}
				if a.Latency < b.Latency {
					return -1
				}
				return 1
			}
		case "status":
			aValid, bValid := a.Status > 0, b.Status > 0
			if aValid != bValid {
				if aValid {
					return -1
				}
				return 1
			}
			if a.Status != b.Status {
				if a.Status < b.Status {
					return -1
				}
				return 1
			}
		case "region":
			da, db := DisplayName(a.Region), DisplayName(b.Region)
			if da < db {
				return -1
			}
			if da > db {
				return 1
			}
		}
		return strings.Compare(DisplayName(a.Region), DisplayName(b.Region))
	})
}

func parseHeaders(raw []string) (map[string]string, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	out := make(map[string]string, len(raw))
	for _, h := range raw {
		key, value, ok := strings.Cut(h, ":")
		if !ok {
			return nil, output.UsageErrorf("invalid header %q: expected \"Key: Value\"", h)
		}
		key = strings.TrimSpace(key)
		value = strings.TrimSpace(value)
		if key == "" {
			return nil, output.UsageErrorf("invalid header %q: key is empty", h)
		}
		out[key] = value
	}
	return out, nil
}

func resolveBody(raw string) (string, error) {
	if raw == "" {
		return "", nil
	}
	if raw == "@-" {
		if output.IsStdinTerminal() {
			return "", errors.New("body \"@-\" requires piped stdin (e.g. echo … | openstatus check …)")
		}
		data, err := io.ReadAll(os.Stdin)
		if err != nil {
			return "", fmt.Errorf("read stdin: %w", err)
		}
		return string(data), nil
	}
	if strings.HasPrefix(raw, "@") {
		path := raw[1:]
		data, err := os.ReadFile(path)
		if err != nil {
			return "", fmt.Errorf("read body file %q: %w", path, err)
		}
		return string(data), nil
	}
	return raw, nil
}

func shareURL(checkID string) string {
	if checkID == "" {
		return ""
	}
	return "https://www.openstatus.dev/play/checker/" + url.PathEscape(checkID)
}

func formatRunError(err error) error {
	var rl *RateLimitError
	if errors.As(err, &rl) {
		if rl.RetryAfter > 0 {
			return output.NewError(output.KindRateLimited, "Rate limited. Retry after %s. (3 requests per 60s allowed.)", rl.RetryAfter)
		}
		return output.NewError(output.KindRateLimited, "Rate limited. Try again in a moment. (3 requests per 60s allowed.)")
	}
	var br *BadRequestError
	if errors.As(err, &br) {
		msg := br.Message
		if msg == "" {
			msg = fmt.Sprintf("HTTP %d", br.Status)
		}
		if strings.Contains(strings.ToLower(msg), "client ip") || strings.Contains(strings.ToLower(br.Body), "client ip") {
			return output.NewError(output.KindInvalidArgument, "%s\n(This often happens behind a VPN or corporate proxy.)", msg)
		}
		return output.NewError(output.KindInvalidArgument, "%s", msg)
	}
	var se *ServerError
	if errors.As(err, &se) {
		return output.NewError(output.KindUnavailable, "OpenStatus checker temporarily unavailable (HTTP %d). Try again in a moment.", se.Status)
	}
	if errors.Is(err, ErrStreamTruncated) {
		fmt.Fprintln(os.Stderr, "Warning: stream ended before completion; results may be incomplete.")
		return output.NewError(output.KindUnavailable, "Stream ended before all regions reported.")
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return output.NewError(output.KindCancelled, "Check cancelled.")
	}
	return output.NewError(output.KindUnavailable, "Could not reach OpenStatus: %w", err)
}
