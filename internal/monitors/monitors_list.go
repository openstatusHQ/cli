package monitors

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"buf.build/gen/go/openstatus/api/connectrpc/gosimple/openstatus/monitor/v1/monitorv1connect"
	"github.com/urfave/cli/v3"

	"github.com/openstatusHQ/cli/internal/api"
	"github.com/openstatusHQ/cli/internal/auth"
	output "github.com/openstatusHQ/cli/internal/cli"
	"github.com/openstatusHQ/cli/internal/privatelocation"
)

type monitorListEntry struct {
	ID               string                `json:"id"`
	Name             string                `json:"name"`
	URL              string                `json:"url"`
	Kind             string                `json:"kind"`
	PrivateLocations []privatelocation.Ref `json:"private_locations,omitempty"`

	privateLocationIDs []string
}

// ListOptions filters monitors returned by ListMonitorsWithOptions.
type ListOptions struct {
	ShowAll bool
	Kinds   []string
	Search  string
}

var validMonitorKinds = map[string]bool{
	"http":      true,
	"tcp":       true,
	"dns":       true,
	"icmp":      true,
	"grpc":      true,
	"heartbeat": true,
}

func parseKindFilter(raw []string) (map[string]bool, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	allowed := make(map[string]bool)
	for _, item := range raw {
		for _, k := range output.SplitList(item) {
			k = strings.ToLower(k)
			if !validMonitorKinds[k] {
				return nil, output.UsageErrorf("invalid --kind %q: must be one of http, tcp, dns, icmp, grpc, heartbeat", k)
			}
			allowed[k] = true
		}
	}
	if len(allowed) == 0 {
		return nil, output.UsageErrorf("invalid --kind: must be one of http, tcp, dns, icmp, grpc, heartbeat")
	}
	return allowed, nil
}

func ListMonitors(ctx context.Context, client monitorv1connect.MonitorServiceClient, resolver PrivateLocationResolver, showAll bool, s *output.Spinner) error {
	return ListMonitorsWithOptions(ctx, client, resolver, ListOptions{ShowAll: showAll}, s)
}

func ListMonitorsWithOptions(ctx context.Context, client monitorv1connect.MonitorServiceClient, resolver PrivateLocationResolver, opts ListOptions, s *output.Spinner) error {
	kindFilter, err := parseKindFilter(opts.Kinds)
	if err != nil {
		output.StopSpinner(s)
		return err
	}

	resp, err := api.ListAllMonitors(ctx, client)
	output.StopSpinner(s)
	if err != nil {
		return output.FormatError(err, "monitors", "")
	}

	entries := make([]monitorListEntry, 0)

	for _, monitor := range resp.GetHttpMonitors() {
		if monitor.GetActive() || opts.ShowAll {
			entries = append(entries, monitorListEntry{
				ID:                 monitor.GetId(),
				Name:               monitor.GetName(),
				URL:                monitor.GetUrl(),
				Kind:               "http",
				privateLocationIDs: monitor.GetPrivateLocationIds(),
			})
		}
	}

	for _, monitor := range resp.GetTcpMonitors() {
		if monitor.GetActive() || opts.ShowAll {
			entries = append(entries, monitorListEntry{
				ID:                 monitor.GetId(),
				Name:               monitor.GetName(),
				URL:                monitor.GetUri(),
				Kind:               "tcp",
				privateLocationIDs: monitor.GetPrivateLocationIds(),
			})
		}
	}

	for _, monitor := range resp.GetDnsMonitors() {
		if monitor.GetActive() || opts.ShowAll {
			entries = append(entries, monitorListEntry{
				ID:                 monitor.GetId(),
				Name:               monitor.GetName(),
				URL:                monitor.GetUri(),
				Kind:               "dns",
				privateLocationIDs: monitor.GetPrivateLocationIds(),
			})
		}
	}

	for _, monitor := range resp.GetIcmpMonitors() {
		if monitor.GetActive() || opts.ShowAll {
			entries = append(entries, monitorListEntry{
				ID:                 monitor.GetId(),
				Name:               monitor.GetName(),
				URL:                monitor.GetUri(),
				Kind:               "icmp",
				privateLocationIDs: monitor.GetPrivateLocationIds(),
			})
		}
	}

	for _, monitor := range resp.GetGrpcMonitors() {
		if monitor.GetActive() || opts.ShowAll {
			entries = append(entries, monitorListEntry{
				ID:                 monitor.GetId(),
				Name:               monitor.GetName(),
				URL:                monitor.GetUri(),
				Kind:               "grpc",
				privateLocationIDs: monitor.GetPrivateLocationIds(),
			})
		}
	}

	// URL stays empty for heartbeat monitors: OpenStatus never calls the job, and the
	// ping URL works without authentication, so it must not end up in terminal output.
	for _, monitor := range resp.GetHeartbeatMonitors() {
		if monitor.GetActive() || opts.ShowAll {
			entries = append(entries, monitorListEntry{
				ID:   monitor.GetId(),
				Name: monitor.GetName(),
				Kind: "heartbeat",
			})
		}
	}

	if len(kindFilter) > 0 || opts.Search != "" {
		needle := strings.ToLower(strings.TrimSpace(opts.Search))
		entries = slices.DeleteFunc(entries, func(e monitorListEntry) bool {
			if len(kindFilter) > 0 && !kindFilter[e.Kind] {
				return true
			}
			if needle != "" {
				return !strings.Contains(strings.ToLower(e.Name), needle) &&
					!strings.Contains(strings.ToLower(e.URL), needle) &&
					!strings.Contains(strings.ToLower(e.ID), needle)
			}
			return false
		})
	}

	if output.IsQuiet() && !output.IsJSONOutput() {
		for _, e := range entries {
			fmt.Println(e.ID)
		}
		return nil
	}

	// The private-location column is only rendered when something is attached, so workspaces
	// without the feature keep the original four-column output and pay for no extra request.
	var allIDs []string
	for _, e := range entries {
		allIDs = append(allIDs, e.privateLocationIDs...)
	}

	hasPrivateLocations := len(allIDs) > 0
	var refs map[string]privatelocation.Ref
	if hasPrivateLocations && resolver != nil {
		resolved, err := resolver(ctx, allIDs)
		if err != nil {
			output.PrintWarning("could not resolve private locations: %v", err)
		}
		refs = resolved
	}

	if hasPrivateLocations {
		for i := range entries {
			if len(entries[i].privateLocationIDs) > 0 {
				entries[i].PrivateLocations = privatelocation.Refs(entries[i].privateLocationIDs, refs)
			}
		}
	}

	if output.IsJSONOutput() {
		return output.PrintJSON(entries)
	}

	if len(entries) == 0 {
		fmt.Println("No monitors found")
		return nil
	}

	columns := []any{"ID", "Name", "Url", "Kind"}
	if hasPrivateLocations {
		columns = append(columns, "Private Locations")
	}

	tbl := output.NewTable(columns...)

	for _, e := range entries {
		url := e.URL
		if url == "" {
			url = "—"
		}
		if !hasPrivateLocations {
			tbl.AddRow(e.ID, e.Name, url, e.Kind)
			continue
		}
		locations := "—"
		if len(e.privateLocationIDs) > 0 {
			locations = strings.Join(privatelocation.Labels(e.privateLocationIDs, refs, false), ", ")
		}
		tbl.AddRow(e.ID, e.Name, url, e.Kind, locations)
	}

	tbl.Print()

	return nil
}

// PrivateLocationResolver turns private location IDs into display references. It is injected so
// the monitors package stays independent of how the lookup is performed.
type PrivateLocationResolver func(ctx context.Context, ids []string) (map[string]privatelocation.Ref, error)

func newPrivateLocationResolver(httpClient *http.Client, apiKey string) PrivateLocationResolver {
	return func(ctx context.Context, ids []string) (map[string]privatelocation.Ref, error) {
		return privatelocation.ResolveWithHTTPClient(ctx, httpClient, apiKey, ids)
	}
}

func ListMonitorsWithHTTPClient(ctx context.Context, httpClient *http.Client, apiKey string) error {
	client := NewMonitorClientWithHTTPClient(httpClient, apiKey)
	return ListMonitors(ctx, client, newPrivateLocationResolver(httpClient, apiKey), false, nil)
}

func GetMonitorsListCmd() *cli.Command {
	monitorsListCmd := cli.Command{
		Name:  "list",
		Usage: "List all monitors",
		Description: `List all monitors. The list shows all your monitors attached to your workspace.
It displays the ID, name, URL, and kind of each monitor.`,
		UsageText: `openstatus monitors list
  openstatus monitors list --all
  openstatus monitors list --kind http,tcp --search api`,
		Flags: []cli.Flag{
			&cli.BoolFlag{
				Name:  "all",
				Usage: "List all monitors including inactive ones",
			},
			&cli.StringSliceFlag{
				Name:  "kind",
				Usage: "Filter by monitor kind: http, tcp, dns, icmp, grpc, heartbeat (repeatable or comma-separated)",
			},
			&cli.StringFlag{
				Name:    "search",
				Aliases: []string{"s"},
				Usage:   "Filter monitors by name, URL, or ID",
			},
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
			opts := ListOptions{
				ShowAll: cmd.Bool("all"),
				Kinds:   cmd.StringSlice("kind"),
				Search:  cmd.String("search"),
			}
			s := output.StartSpinner("Fetching monitors...")
			client := NewMonitorClient(apiKey)
			return ListMonitorsWithOptions(ctx, client, newPrivateLocationResolver(api.DefaultHTTPClient, apiKey), opts, s)
		},
	}
	return &monitorsListCmd
}
