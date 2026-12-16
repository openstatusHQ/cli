package wizard

import (
	"context"
	"sync"
	"time"

	"buf.build/gen/go/openstatus/api/connectrpc/gosimple/openstatus/status_page/v1/status_pagev1connect"
	status_pagev1 "buf.build/gen/go/openstatus/api/protocolbuffers/go/openstatus/status_page/v1"
	"connectrpc.com/connect"

	"github.com/openstatusHQ/cli/internal/api"
	output "github.com/openstatusHQ/cli/internal/cli"
)

func newStatusPageClient(apiKey string) status_pagev1connect.StatusPageServiceClient {
	return status_pagev1connect.NewStatusPageServiceClient(
		api.DefaultHTTPClient,
		api.ConnectBaseURL,
		connect.WithInterceptors(api.NewAuthInterceptor(apiKey)),
		connect.WithProtoJSON(),
	)
}

func FetchStatusPages(ctx context.Context, apiKey string) ([]*status_pagev1.StatusPageSummary, error) {
	pages, err := api.ListAllStatusPages(ctx, newStatusPageClient(apiKey))
	if err != nil {
		return nil, output.FormatError(err, "status-page", "")
	}
	return pages, nil
}

func FetchPageComponents(ctx context.Context, apiKey string, pageID string) ([]*status_pagev1.PageComponent, []*status_pagev1.PageComponentGroup, error) {
	req := &status_pagev1.GetStatusPageContentRequest{}
	req.SetId(pageID)
	resp, err := newStatusPageClient(apiKey).GetStatusPageContent(ctx, req)
	if err != nil {
		return nil, nil, output.FormatError(err, "status-page", pageID)
	}
	return resp.GetComponents(), resp.GetGroups(), nil
}

// ResolveComponentNames maps page component IDs to human-readable names across
// the workspace's status pages. Lookups are best-effort with a short timeout
// and bounded concurrency.
func ResolveComponentNames(ctx context.Context, apiKey string, componentIDs []string) map[string]string {
	if apiKey == "" || len(componentIDs) == 0 {
		return nil
	}
	wanted := make(map[string]bool, len(componentIDs))
	for _, id := range componentIDs {
		wanted[id] = true
	}

	lookupCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	client := newStatusPageClient(apiKey)
	pages, err := api.ListAllStatusPages(lookupCtx, client)
	if err != nil || len(pages) == 0 {
		return nil
	}

	const maxWorkers = 4
	workers := min(maxWorkers, len(pages))
	jobs := make(chan string, len(pages))
	for _, p := range pages {
		jobs <- p.GetId()
	}
	close(jobs)

	var (
		mu    sync.Mutex
		wg    sync.WaitGroup
		names = make(map[string]string, len(componentIDs))
	)
	wg.Add(workers)
	for range workers {
		go func() {
			defer wg.Done()
			for pageID := range jobs {
				if lookupCtx.Err() != nil {
					return
				}
				req := &status_pagev1.GetStatusPageContentRequest{}
				req.SetId(pageID)
				resp, err := client.GetStatusPageContent(lookupCtx, req)
				if err != nil {
					continue
				}
				mu.Lock()
				for _, c := range resp.GetComponents() {
					if wanted[c.GetId()] {
						names[c.GetId()] = c.GetName()
					}
				}
				done := len(names) >= len(wanted)
				mu.Unlock()
				if done {
					cancel()
					return
				}
			}
		}()
	}
	wg.Wait()
	return names
}
