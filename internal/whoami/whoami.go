package whoami

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/urfave/cli/v3"

	"github.com/openstatusHQ/cli/internal/api"
	"github.com/openstatusHQ/cli/internal/auth"
	output "github.com/openstatusHQ/cli/internal/cli"
	"github.com/openstatusHQ/cli/internal/config"
)

type Whoami struct {
	Name string `json:"name"`
	Slug string `json:"slug"`
	Plan string `json:"plan"`
}

// WhoamiOutput extends Whoami with local CLI session context (profile, auth source, API URL).
type WhoamiOutput struct {
	Whoami
	Profile    string `json:"profile,omitempty"`
	AuthSource string `json:"auth_source,omitempty"`
	APIURL     string `json:"api_url,omitempty"`
}

// ErrUnauthorized is returned by Fetch when the API rejects the token.
var ErrUnauthorized = errors.New("API token was rejected")

// Fetch returns the workspace the API token belongs to.
func Fetch(ctx context.Context, httpClient *http.Client, apiKey string) (Whoami, error) {
	url := fmt.Sprintf("%s/whoami", api.APIBaseURL)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, http.NoBody)
	if err != nil {
		return Whoami{}, fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Add("x-openstatus-key", apiKey)
	res, err := httpClient.Do(req)
	if err != nil {
		return Whoami{}, err
	}
	defer res.Body.Close()

	switch {
	case res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden:
		return Whoami{}, ErrUnauthorized
	case res.StatusCode != http.StatusOK:
		return Whoami{}, fmt.Errorf("failed to get workspace information (HTTP %d)", res.StatusCode)
	}
	body, err := io.ReadAll(res.Body)
	if err != nil {
		return Whoami{}, fmt.Errorf("failed to read response body: %w", err)
	}
	var whoami Whoami
	if err := json.Unmarshal(body, &whoami); err != nil {
		return Whoami{}, fmt.Errorf("failed to decode workspace information: %w", err)
	}
	return whoami, nil
}

func GetWhoamiCmd(ctx context.Context, httpClient *http.Client, apiKey string, s *output.Spinner) error {
	return GetWhoamiWithInfo(ctx, httpClient, apiKey, "", "", s)
}

func GetWhoamiWithInfo(ctx context.Context, httpClient *http.Client, apiKey string, profile string, authSource string, s *output.Spinner) error {
	whoami, err := Fetch(ctx, httpClient, apiKey)
	output.StopSpinner(s)
	if errors.Is(err, ErrUnauthorized) {
		return output.NewError(output.KindUnauthenticated, "authentication failed. Run 'openstatus login', or check your API token via OPENSTATUS_API_TOKEN env var or --access-token flag")
	}
	if err != nil {
		return err
	}

	if output.IsJSONOutput() {
		return output.PrintJSON(WhoamiOutput{
			Whoami:     whoami,
			Profile:    profile,
			AuthSource: authSource,
			APIURL:     api.BaseURL,
		})
	}

	rows := [][]string{
		{"Name", whoami.Name},
		{"Slug", whoami.Slug},
		{"Plan", whoami.Plan},
	}
	if profile != "" {
		rows = append(rows, []string{"Profile", profile})
	}
	if authSource != "" {
		rows = append(rows, []string{"Auth", authSource})
	}
	rows = append(rows, []string{"API URL", api.BaseURL})
	output.RenderKeyValue("Workspace:", rows)

	return nil
}

// ResolveWorkspaceSlug looks up the workspace slug from saved profile metadata
// when credentials came from the profile and match api.BaseURL, falling back to
// GET /v1/whoami when needed.
func ResolveWorkspaceSlug(ctx context.Context, httpClient *http.Client, apiKey, authSource string) string {
	if authSource == "oauth" || authSource == "token file" {
		if profile, err := config.ActiveProfile(); err == nil {
			if meta, err := config.LoadProfileMeta(profile); err == nil && meta != nil && meta.WorkspaceSlug != "" {
				if meta.APIURL == "" || meta.APIURL == api.BaseURL {
					return meta.WorkspaceSlug
				}
			}
		}
	}
	if apiKey == "" {
		return ""
	}
	if httpClient == nil {
		httpClient = api.DefaultHTTPClient
	}
	w, err := Fetch(ctx, httpClient, apiKey)
	if err != nil {
		return ""
	}
	return w.Slug
}

// OpenDashboardResource opens the workspace dashboard page for a resource in the user's browser.
func OpenDashboardResource(ctx context.Context, httpClient *http.Client, apiKey, authSource, resource, id string) error {
	slug := ResolveWorkspaceSlug(ctx, httpClient, apiKey, authSource)
	target := output.DashboardResourceURL(slug, resource, id)
	return OpenURL(target)
}

// OpenURL opens target in the default browser and emits any status message to stderr.
func OpenURL(target string) error {
	if err := output.OpenBrowser(target); err != nil {
		output.PrintWarning("could not open browser (%v). Visit: %s", err, target)
		return nil
	}
	if !output.IsQuiet() && !output.IsJSONOutput() {
		output.PrintStderrHint("Opened %s", target)
	}
	return nil
}

func WhoamiCmd() *cli.Command {
	whoamiCmd := cli.Command{
		Name:      "whoami",
		Usage:     "Get your workspace information",
		Aliases:   []string{"w"},
		UsageText: "openstatus whoami",
		Description: `Get your current workspace information.
Displays the workspace name, slug, plan, profile, auth source, and API URL.`,
		Action: func(ctx context.Context, cmd *cli.Command) error {
			apiKey, authSource, err := auth.ResolveAccessTokenWithSource(ctx, cmd)
			if err != nil {
				return err
			}
			var profileName string
			if authSource == "oauth" || authSource == "token file" {
				activeProfile, err := config.ActiveProfile()
				if err != nil {
					return err
				}
				profileName = activeProfile
				if profileName == "" {
					profileName = config.DefaultProfileName
				}
			}
			s := output.StartSpinner("Fetching workspace info...")
			err = GetWhoamiWithInfo(ctx, api.DefaultHTTPClient, apiKey, profileName, authSource, s)
			if err != nil {
				return err
			}
			return nil
		},
		Flags: []cli.Flag{
			&cli.StringFlag{
				Name:    "access-token",
				Usage:   "OpenStatus API Access Token",
				Aliases: []string{"t"},
			},
		},
	}
	return &whoamiCmd
}
