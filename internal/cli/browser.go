package cli

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
)

// DocsURL is the public OpenStatus documentation root.
const DocsURL = "https://docs.openstatus.dev"

// DashboardBaseURL returns the base URL of the OpenStatus web dashboard.
func DashboardBaseURL() string {
	if raw := strings.TrimSpace(os.Getenv("OPENSTATUS_DASHBOARD_URL")); raw != "" {
		return strings.TrimRight(raw, "/")
	}
	return "https://www.openstatus.dev/app"
}

// DashboardResourceURL returns the dashboard URL for a workspace resource.
func DashboardResourceURL(slug, resource, id string) string {
	base := DashboardBaseURL()
	if slug == "" {
		return base
	}
	if resource == "" {
		return fmt.Sprintf("%s/%s", base, slug)
	}
	if id == "" {
		return fmt.Sprintf("%s/%s/%s", base, slug, resource)
	}
	return fmt.Sprintf("%s/%s/%s/%s", base, slug, resource, id)
}

// OpenBrowser launches the default browser for target without blocking on the
// child process lifetime.
func OpenBrowser(target string) error {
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
