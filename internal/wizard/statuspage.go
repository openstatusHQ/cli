package wizard

import (
	"context"

	"buf.build/gen/go/openstatus/api/connectrpc/gosimple/openstatus/status_page/v1/status_pagev1connect"
	status_pagev1 "buf.build/gen/go/openstatus/api/protocolbuffers/go/openstatus/status_page/v1"
	"connectrpc.com/connect"

	"github.com/openstatusHQ/cli/internal/api"
	output "github.com/openstatusHQ/cli/internal/cli"
)

func FetchStatusPages(ctx context.Context, apiKey string) ([]*status_pagev1.StatusPageSummary, error) {
	client := status_pagev1connect.NewStatusPageServiceClient(
		api.DefaultHTTPClient,
		api.ConnectBaseURL,
		connect.WithInterceptors(api.NewAuthInterceptor(apiKey)),
		connect.WithProtoJSON(),
	)
	pages, err := api.ListAllStatusPages(ctx, client)
	if err != nil {
		return nil, output.FormatError(err, "status-page", "")
	}
	return pages, nil
}

func FetchPageComponents(ctx context.Context, apiKey string, pageID string) ([]*status_pagev1.PageComponent, []*status_pagev1.PageComponentGroup, error) {
	client := status_pagev1connect.NewStatusPageServiceClient(
		api.DefaultHTTPClient,
		api.ConnectBaseURL,
		connect.WithInterceptors(api.NewAuthInterceptor(apiKey)),
		connect.WithProtoJSON(),
	)
	req := &status_pagev1.GetStatusPageContentRequest{}
	req.SetId(pageID)
	resp, err := client.GetStatusPageContent(ctx, req)
	if err != nil {
		return nil, nil, output.FormatError(err, "status-page", pageID)
	}
	return resp.GetComponents(), resp.GetGroups(), nil
}

// ResolveComponentNames maps page component IDs to human-readable names across
// the workspace's status pages. Lookups are best-effort and return partial
// results on error.
func ResolveComponentNames(ctx context.Context, apiKey string, componentIDs []string) map[string]string {
	if apiKey == "" || len(componentIDs) == 0 {
		return nil
	}
	wanted := make(map[string]bool, len(componentIDs))
	for _, id := range componentIDs {
		wanted[id] = true
	}
	pages, err := FetchStatusPages(ctx, apiKey)
	if err != nil {
		return nil
	}
	names := make(map[string]string, len(componentIDs))
	for _, p := range pages {
		comps, _, err := FetchPageComponents(ctx, apiKey, p.GetId())
		if err != nil {
			continue
		}
		for _, c := range comps {
			if wanted[c.GetId()] {
				names[c.GetId()] = c.GetName()
			}
		}
		if len(names) >= len(wanted) {
			break
		}
	}
	return names
}
