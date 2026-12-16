package cli_test

import (
	"testing"

	"github.com/openstatusHQ/cli/internal/cli"
)

func Test_ValidateHTTPURL_And_OpenBrowser(t *testing.T) {
	t.Parallel()

	for _, good := range []string{
		"https://www.openstatus.dev/app",
		"http://127.0.0.1:3000/test?a=1",
	} {
		if err := cli.ValidateHTTPURL(good); err != nil {
			t.Errorf("ValidateHTTPURL(%q) unexpected error: %v", good, err)
		}
	}

	for _, bad := range []string{
		"",
		"file:///etc/passwd",
		"javascript:alert(1)",
		"smb://host/share",
		"-background",
		"https://openstatus.dev/\x1b]0;bad",
		"not a url",
	} {
		if err := cli.ValidateHTTPURL(bad); err == nil {
			t.Errorf("ValidateHTTPURL(%q) expected error, got nil", bad)
		}
		if err := cli.OpenBrowser(bad); err == nil {
			t.Errorf("OpenBrowser(%q) expected validation error, got nil", bad)
		}
	}
}

func Test_DashboardURLs(t *testing.T) {
	t.Run("escapes path segments", func(t *testing.T) {
		t.Setenv("OPENSTATUS_DASHBOARD_URL", "")
		got := cli.DashboardResourceURL("acme org", "monitors", "101/../../bad")
		want := "https://www.openstatus.dev/app/acme%20org/monitors/101%2F..%2F..%2Fbad"
		if got != want {
			t.Errorf("DashboardResourceURL = %q, want %q", got, want)
		}
	})

	t.Run("rejects unsafe OPENSTATUS_DASHBOARD_URL override", func(t *testing.T) {
		t.Setenv("OPENSTATUS_DASHBOARD_URL", "file:///etc/passwd")
		if got := cli.DashboardBaseURL(); got != "https://www.openstatus.dev/app" {
			t.Errorf("DashboardBaseURL = %q, want default", got)
		}

		t.Setenv("OPENSTATUS_DASHBOARD_URL", "https://dash.internal.example/app/")
		if got := cli.DashboardBaseURL(); got != "https://dash.internal.example/app" {
			t.Errorf("DashboardBaseURL = %q", got)
		}
	})
}
