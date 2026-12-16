package check

import (
	"fmt"
	"io"
	"math"
	"slices"
	"strings"

	"github.com/fatih/color"

	output "github.com/openstatusHQ/cli/internal/cli"
)

const (
	colRegion     = 28
	colLatency    = 10
	colStatus     = 7
	colState      = 20
	colTimingNum  = 8
	maxBarWidth   = 16
	maxBarLatency = 500
)

type Renderer struct {
	Out         io.Writer
	Timing      bool
	headerShown bool
}

func NewRenderer(out io.Writer, timing bool) *Renderer {
	return &Renderer{Out: out, Timing: timing}
}

func (r *Renderer) Row(row RegionResult) {
	if !r.headerShown {
		r.printHeader()
		r.headerShown = true
	}
	r.printRow(row)
}

func (r *Renderer) printHeader() {
	hdr := color.New(color.FgCyan, color.Bold, color.Underline).SprintfFunc()
	if r.Timing {
		fmt.Fprintln(r.Out, hdr(
			"%-*s  %*s  %*s  %-*s  %*s  %*s  %*s  %*s  %*s",
			colRegion, "Region",
			colLatency, "Latency",
			colStatus, "Status",
			colState, "State",
			colTimingNum, "DNS",
			colTimingNum, "Conn",
			colTimingNum, "TLS",
			colTimingNum, "TTFB",
			colTimingNum, "Transfer",
		))
		return
	}
	fmt.Fprintln(r.Out, hdr(
		"%-*s  %*s  %*s  %-*s",
		colRegion, "Region",
		colLatency, "Latency",
		colStatus, "Status",
		colState, "State",
	))
}

func colorizeLatencyCell(row RegionResult) string {
	raw := formatLatency(row.Latency)
	if !row.Succeeded() {
		padded := fmt.Sprintf("%*s", colLatency, dashIfZero(row.Latency, raw))
		return color.RedString("%s", padded)
	}
	padded := fmt.Sprintf("%*s", colLatency, raw)
	switch {
	case row.Latency < 100:
		return color.GreenString("%s", padded)
	case row.Latency < 300:
		return color.YellowString("%s", padded)
	default:
		return color.RedString("%s", padded)
	}
}

func colorizeStatusCell(status int) string {
	raw := dashOrInt(status)
	padded := fmt.Sprintf("%*s", colStatus, raw)
	switch {
	case status >= 200 && status < 300:
		return color.GreenString("%s", padded)
	case status >= 300 && status < 400:
		return color.CyanString("%s", padded)
	case status >= 400 && status < 500:
		return color.YellowString("%s", padded)
	case status >= 500:
		return color.RedString("%s", padded)
	default:
		return padded
	}
}

func latencyBar(row RegionResult) string {
	if !row.Succeeded() || row.Latency <= 0 {
		return ""
	}
	width := int(float64(row.Latency) / maxBarLatency * maxBarWidth)
	if width < 1 {
		width = 1
	}
	if width > maxBarWidth {
		width = maxBarWidth
	}
	bar := strings.Repeat("█", width)
	switch {
	case row.Latency < 100:
		return color.GreenString("%s", bar)
	case row.Latency < 300:
		return color.YellowString("%s", bar)
	default:
		return color.RedString("%s", bar)
	}
}

func (r *Renderer) printRow(row RegionResult) {
	region := truncate(DisplayName(row.Region), colRegion)
	latency := colorizeLatencyCell(row)
	status := colorizeStatusCell(row.Status)
	state := truncate(stateLabel(row), colState)
	if !row.Succeeded() {
		state = color.RedString("%-*s", colState, state)
	} else {
		state = fmt.Sprintf("%-*s", colState, state)
	}

	if r.Timing {
		t := row.Timing
		dns := timingCell(t, func(tt *Timing) int64 { return tt.DNS })
		conn := timingCell(t, func(tt *Timing) int64 { return tt.Connection })
		tls := timingCell(t, func(tt *Timing) int64 { return tt.TLS })
		ttfb := timingCell(t, func(tt *Timing) int64 { return tt.TTFB })
		xfer := timingCell(t, func(tt *Timing) int64 { return tt.Transfer })
		fmt.Fprintf(r.Out, "%-*s  %s  %s  %s  %*s  %*s  %*s  %*s  %*s\n",
			colRegion, region,
			latency,
			status,
			state,
			colTimingNum, dns,
			colTimingNum, conn,
			colTimingNum, tls,
			colTimingNum, ttfb,
			colTimingNum, xfer,
		)
		return
	}

	bar := latencyBar(row)
	if bar != "" {
		fmt.Fprintf(r.Out, "%-*s  %s  %s  %s  %s\n",
			colRegion, region,
			latency,
			status,
			state,
			bar,
		)
		return
	}
	fmt.Fprintf(r.Out, "%-*s  %s  %s  %s\n",
		colRegion, region,
		latency,
		status,
		state,
	)
}

func (r *Renderer) Footer(checkedURL string, results []RegionResult, checkID string) {
	if len(results) == 0 {
		return
	}
	summary := computeSummary(results)
	fmt.Fprintln(r.Out)
	bold := color.New(color.Bold).SprintfFunc()
	if summary.Fastest != nil {
		fmt.Fprintf(r.Out, "%s %s %dms\n", bold("Fastest:"), DisplayName(summary.Fastest.Region), summary.Fastest.Latency)
	}
	if summary.Slowest != nil {
		fmt.Fprintf(r.Out, "%s %s %dms\n", bold("Slowest:"), DisplayName(summary.Slowest.Region), summary.Slowest.Latency)
	}
	fmt.Fprintf(r.Out, "%s    %dms (p50 %dms, p95 %dms)\n", bold("Mean:"), summary.MeanLatency, summary.P50Latency, summary.P95Latency)
	fmt.Fprintf(r.Out, "%s %d/%d (%.0f%%)\n", bold("Success:"), summary.Successes, summary.TotalRegions, summary.SuccessRate*100)
	if checkID != "" {
		link := shareURL(checkID)
		fmt.Fprintf(r.Out, "%s    %s\n", bold("View:"), output.Hyperlink(link, link))
	}
	_ = checkedURL
}

func stateLabel(row RegionResult) string {
	if row.Succeeded() {
		return "success"
	}
	if row.Message != "" {
		return row.Message
	}
	if row.State != "" {
		return row.State
	}
	return "error"
}

func formatLatency(ms int64) string {
	if ms <= 0 {
		return "—"
	}
	return fmt.Sprintf("%dms", ms)
}

func timingCell(t *Timing, get func(*Timing) int64) string {
	if t == nil {
		return "—"
	}
	v := get(t)
	if v <= 0 {
		return "0"
	}
	return fmt.Sprintf("%d", v)
}

func dashIfZero(v int64, fallback string) string {
	if v <= 0 {
		return "—"
	}
	return fallback
}

func dashOrInt(v int) string {
	if v == 0 {
		return "—"
	}
	return fmt.Sprintf("%d", v)
}

func truncate(s string, n int) string {
	return output.Truncate(s, n)
}

type JSONOutput struct {
	URL      string         `json:"url"`
	CheckID  string         `json:"check_id"`
	ShareURL string         `json:"share_url"`
	Results  []RegionResult `json:"results"`
	Summary  Summary        `json:"summary"`
}

type Summary struct {
	Fastest      *Endpoint `json:"fastest,omitempty"`
	Slowest      *Endpoint `json:"slowest,omitempty"`
	MeanLatency  int64     `json:"mean_latency"`
	P50Latency   int64     `json:"p50_latency"`
	P95Latency   int64     `json:"p95_latency"`
	SuccessRate  float64   `json:"success_rate"`
	TotalRegions int       `json:"total_regions"`
	Successes    int       `json:"successes"`
}

type Endpoint struct {
	Region  string `json:"region"`
	Latency int64  `json:"latency"`
}

func buildJSONOutput(checkedURL, checkID string, results []RegionResult) JSONOutput {
	return JSONOutput{
		URL:      checkedURL,
		CheckID:  checkID,
		ShareURL: shareURL(checkID),
		Results:  results,
		Summary:  computeSummary(results),
	}
}

func percentile(sorted []int64, p float64) int64 {
	if len(sorted) == 0 {
		return 0
	}
	idx := int(math.Ceil(p*float64(len(sorted)))) - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= len(sorted) {
		idx = len(sorted) - 1
	}
	return sorted[idx]
}

func computeSummary(results []RegionResult) Summary {
	s := Summary{TotalRegions: len(results)}
	if len(results) == 0 {
		return s
	}
	var sumLat int64
	var latencies []int64
	var fastestLat, slowestLat int64 = -1, -1
	var fastestRegion, slowestRegion string

	for _, r := range results {
		if r.Succeeded() {
			s.Successes++
		}
		if r.Latency > 0 {
			sumLat += r.Latency
			latencies = append(latencies, r.Latency)
			if fastestLat < 0 || r.Latency < fastestLat {
				fastestLat = r.Latency
				fastestRegion = r.Region
			}
			if slowestLat < 0 || r.Latency > slowestLat {
				slowestLat = r.Latency
				slowestRegion = r.Region
			}
		}
	}

	if len(latencies) > 0 {
		slices.Sort(latencies)
		s.MeanLatency = sumLat / int64(len(latencies))
		s.P50Latency = percentile(latencies, 0.50)
		s.P95Latency = percentile(latencies, 0.95)
		s.Fastest = &Endpoint{Region: fastestRegion, Latency: fastestLat}
		s.Slowest = &Endpoint{Region: slowestRegion, Latency: slowestLat}
	}
	s.SuccessRate = float64(s.Successes) / float64(len(results))
	return s
}
