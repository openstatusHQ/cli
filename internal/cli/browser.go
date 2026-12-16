package cli

import (
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"strings"
)

// DocsURL is the public OpenStatus documentation root.
const DocsURL = "https://docs.openstatus.dev"

const defaultDashboardURL = "https://www.openstatus.dev/app"

// ValidateHTTPURL ensures raw is a safe http or https URL with a non-empty host
// and no terminal/argument control characters.
func ValidateHTTPURL(raw string) error {
	if raw == "" {
		return fmt.Errorf("URL cannot be empty")
	}
	if strings.HasPrefix(raw, "-") {
		return fmt.Errorf("invalid URL %q: cannot start with '-'", raw)
	}
	for _, r := range raw {
		if r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f) {
			return fmt.Errorf("invalid URL %q: contains control characters", raw)
		}
	}
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("invalid URL %q: %w", raw, err)
	}
	if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("invalid URL %q: only http and https URLs with a host are allowed", raw)
	}
	return nil
}

// DashboardBaseURL returns the base URL of the OpenStatus web dashboard.
func DashboardBaseURL() string {
	if raw := strings.TrimSpace(os.Getenv("OPENSTATUS_DASHBOARD_URL")); raw != "" {
		trimmed := strings.TrimRight(raw, "/")
		if ValidateHTTPURL(trimmed) == nil {
			return trimmed
		}
	}
	return defaultDashboardURL
}

// DashboardResourceURL returns the dashboard URL for a workspace resource.
func DashboardResourceURL(slug, resource, id string) string {
	base := DashboardBaseURL()
	if slug == "" {
		return base
	}
	escapedSlug := url.PathEscape(slug)
	if resource == "" {
		return fmt.Sprintf("%s/%s", base, escapedSlug)
	}
	escapedResource := url.PathEscape(resource)
	if id == "" {
		return fmt.Sprintf("%s/%s/%s", base, escapedSlug, escapedResource)
	}
	return fmt.Sprintf("%s/%s/%s/%s", base, escapedSlug, escapedResource, url.PathEscape(id))
}

// OpenBrowser launches the default browser for target without blocking on the
// child process lifetime. Only validated http/https URLs are permitted.
func OpenBrowser(target string) error {
	if err := ValidateHTTPURL(target); err != nil {
		return err
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", target)
	case "windows":
		// Not `cmd /c start`, which would interpret & in URLs.
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", target)
	default:
		cmd = exec.Command("xdg-open", target)
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}
