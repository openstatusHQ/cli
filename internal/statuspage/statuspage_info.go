package statuspage

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"

	"buf.build/gen/go/openstatus/api/connectrpc/gosimple/openstatus/status_page/v1/status_pagev1connect"
	status_pagev1 "buf.build/gen/go/openstatus/api/protocolbuffers/go/openstatus/status_page/v1"
	"github.com/charmbracelet/huh"
	"github.com/urfave/cli/v3"

	"github.com/openstatusHQ/cli/internal/api"
	"github.com/openstatusHQ/cli/internal/auth"
	output "github.com/openstatusHQ/cli/internal/cli"
	"github.com/openstatusHQ/cli/internal/whoami"
	"github.com/openstatusHQ/cli/internal/wizard"
)

type statusPageDetail struct {
	ID            string                `json:"id"`
	Title         string                `json:"title"`
	Description   string                `json:"description,omitempty"`
	URL           string                `json:"url"`
	Published     bool                  `json:"published"`
	AccessType    string                `json:"access_type"`
	Theme         string                `json:"theme"`
	DefaultLocale string                `json:"default_locale"`
	Locales       []string              `json:"locales,omitempty"`
	HomepageURL   string                `json:"homepage_url,omitempty"`
	ContactURL    string                `json:"contact_url,omitempty"`
	Components    []statusPageComponent `json:"components,omitempty"`
}

type statusPageComponent struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Type        string `json:"type"`
	Group       string `json:"group,omitempty"`
	Order       int32  `json:"order"`
}

func buildComponents(components []*status_pagev1.PageComponent, groups []*status_pagev1.PageComponentGroup) []statusPageComponent {
	groupMap := make(map[string]string, len(groups))
	for _, g := range groups {
		groupMap[g.GetId()] = g.GetName()
	}

	result := make([]statusPageComponent, 0, len(components))
	for _, c := range components {
		comp := statusPageComponent{
			ID:          c.GetId(),
			Name:        c.GetName(),
			Description: c.GetDescription(),
			Type:        componentTypeToString(c.GetType()),
			Order:       c.GetOrder(),
		}
		if gid := c.GetGroupId(); gid != "" {
			comp.Group = groupMap[gid]
		}
		result = append(result, comp)
	}

	sort.Slice(result, func(i, j int) bool {
		if result[i].Group != result[j].Group {
			if result[i].Group == "" {
				return false
			}
			if result[j].Group == "" {
				return true
			}
			return result[i].Group < result[j].Group
		}
		return result[i].Order < result[j].Order
	})

	return result
}

func GetStatusPageInfo(ctx context.Context, client status_pagev1connect.StatusPageServiceClient, pageId string, s *output.Spinner) error {
	return getStatusPageInfo(ctx, client, pageId, false, s)
}

func getStatusPageInfo(ctx context.Context, client status_pagev1connect.StatusPageServiceClient, pageId string, openWeb bool, s *output.Spinner) error {
	if pageId == "" {
		output.StopSpinner(s)
		fmt.Fprintln(os.Stderr, "Usage: openstatus status-page info <page-id>")
		fmt.Fprintln(os.Stderr, "")
		fmt.Fprintln(os.Stderr, "Example: openstatus status-page info 12345")
		return output.UsageErrorf("page ID is required")
	}

	req := &status_pagev1.GetStatusPageContentRequest{}
	req.SetId(pageId)
	resp, err := client.GetStatusPageContent(ctx, req)
	output.StopSpinner(s)
	if err != nil {
		return output.FormatError(err, "status-page", pageId)
	}

	page := resp.GetStatusPage()
	comps := buildComponents(resp.GetComponents(), resp.GetGroups())

	pageURL := "https://" + page.GetSlug() + ".openstatus.dev"
	if cd := page.GetCustomDomain(); cd != "" {
		lower := strings.ToLower(cd)
		switch {
		case strings.HasPrefix(lower, "https://"):
			cd = cd[len("https://"):]
		case strings.HasPrefix(lower, "http://"):
			cd = cd[len("http://"):]
		}
		pageURL = "https://" + cd
	}

	if output.IsJSONOutput() {
		detail := statusPageDetail{
			ID:            page.GetId(),
			Title:         page.GetTitle(),
			Description:   page.GetDescription(),
			URL:           pageURL,
			Published:     page.GetPublished(),
			AccessType:    accessTypeToString(page.GetAccessType()),
			Theme:         themeToString(page.GetTheme()),
			DefaultLocale: localeToString(page.GetDefaultLocale()),
			Locales:       localesToStrings(page.GetLocales()),
			HomepageURL:   page.GetHomepageUrl(),
			ContactURL:    page.GetContactUrl(),
			Components:    comps,
		}
		if err := output.PrintJSON(detail); err != nil {
			return err
		}
		if openWeb {
			return whoami.OpenURL(pageURL)
		}
		return nil
	}

	data := [][]string{
		{"ID", page.GetId()},
		{"Title", page.GetTitle()},
		{"URL", pageURL},
		{"Published", strconv.FormatBool(page.GetPublished())},
	}

	if page.GetDescription() != "" {
		data = append(data, []string{"Description", page.GetDescription()})
	}

	data = append(data, []string{"Access Type", accessTypeToString(page.GetAccessType())})
	data = append(data, []string{"Theme", themeToString(page.GetTheme())})
	data = append(data, []string{"Default Locale", localeToString(page.GetDefaultLocale())})
	if locales := page.GetLocales(); len(locales) > 0 {
		data = append(data, []string{"Locales", strings.Join(localesToStrings(locales), ", ")})
	}

	if page.GetHomepageUrl() != "" {
		data = append(data, []string{"Homepage URL", page.GetHomepageUrl()})
	}
	if page.GetContactUrl() != "" {
		data = append(data, []string{"Contact URL", page.GetContactUrl()})
	}

	output.RenderKeyValue("Status Page:", data)

	if len(comps) > 0 {
		fmt.Println(output.Bold("\nComponents:"))

		compTbl := output.NewTable("ID", "Name", "Type", "Group")

		for _, c := range comps {
			group := c.Group
			if group == "" {
				group = "—"
			}
			compTbl.AddRow(c.ID, c.Name, c.Type, group)
		}

		compTbl.Print()
	}

	if openWeb {
		return whoami.OpenURL(pageURL)
	}

	return nil
}

func GetStatusPageInfoWithHTTPClient(ctx context.Context, httpClient *http.Client, apiKey string, pageId string) error {
	client := NewStatusPageClientWithHTTPClient(httpClient, apiKey)
	return GetStatusPageInfo(ctx, client, pageId, nil)
}

func GetStatusPageInfoCmd() *cli.Command {
	return &cli.Command{
		Name:  "info",
		Usage: "Get status page details",
		UsageText: `openstatus status-page info <PageID>
  openstatus status-page info 12345`,
		Flags: []cli.Flag{
			&cli.StringFlag{
				Name:    "access-token",
				Usage:   "OpenStatus API Access Token",
				Aliases: []string{"t"},
			},
			&cli.BoolFlag{
				Name:  "web",
				Usage: "Open the status page in your browser",
			},
		},
		Action: func(ctx context.Context, cmd *cli.Command) error {
			apiKey, err := auth.ResolveAccessToken(ctx, cmd)
			if err != nil {
				return err
			}
			pageId := cmd.Args().Get(0)
			client := NewStatusPageClient(apiKey)
			if pageId == "" && wizard.CanPrompt() {
				ps := output.StartSpinner("Fetching status pages...")
				pages, listErr := api.ListAllStatusPages(ctx, client)
				output.StopSpinner(ps)
				if listErr != nil {
					return output.FormatError(listErr, "status-page", "")
				}
				if len(pages) == 0 {
					return output.NewError(output.KindNotFound, "no status pages found")
				}
				if len(pages) == 1 {
					pageId = pages[0].GetId()
					output.PrintStderrHint("Using status page: %s", pages[0].GetTitle())
				} else {
					opts := make([]huh.Option[string], 0, len(pages))
					for _, p := range pages {
						opts = append(opts, huh.NewOption(fmt.Sprintf("%s (%s)", p.GetTitle(), p.GetId()), p.GetId()))
					}
					pageId, err = wizard.PickOne("Select a status page", opts)
					if err != nil {
						return err
					}
				}
			}
			s := output.StartSpinner("Fetching status page...")
			err = getStatusPageInfo(ctx, client, pageId, cmd.Bool("web"), s)
			if err != nil {
				return err
			}
			return nil
		},
	}
}
