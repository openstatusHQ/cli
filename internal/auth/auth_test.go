package auth_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/openstatusHQ/cli/internal/api"
	"github.com/openstatusHQ/cli/internal/auth"
	"github.com/openstatusHQ/cli/internal/config"
)

func Test_ResolveTokenWithSource(t *testing.T) {
	t.Run("resolves saved token file with source", func(t *testing.T) {
		tmp := t.TempDir()
		t.Setenv("XDG_CONFIG_HOME", tmp)
		t.Setenv("OPENSTATUS_API_TOKEN", "")
		t.Setenv("OPENSTATUS_PROFILE", "")
		config.SetActiveProfileOverride("")
		t.Cleanup(func() { config.SetActiveProfileOverride("") })

		dir := filepath.Join(tmp, "openstatus")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "token"), []byte("saved-tok"), 0o600); err != nil {
			t.Fatal(err)
		}

		tok, src, err := auth.ResolveAccessTokenWithSource(context.Background(), nil)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if tok != "saved-tok" || src != "token file" {
			t.Errorf("got (%q, %q), want (saved-tok, token file)", tok, src)
		}
	})

	t.Run("rejects token file when saved API URL mismatches active BaseURL", func(t *testing.T) {
		tmp := t.TempDir()
		t.Setenv("XDG_CONFIG_HOME", tmp)
		t.Setenv("OPENSTATUS_API_TOKEN", "")
		config.SetActiveProfileOverride("")

		if err := auth.SaveToken("selfhosted-tok"); err != nil {
			t.Fatal(err)
		}
		if err := config.SaveProfileMeta("", config.ProfileMeta{APIURL: "https://selfhosted.example.com"}); err != nil {
			t.Fatal(err)
		}
		prev := api.BaseURL
		api.BaseURL = api.DefaultBaseURL
		t.Cleanup(func() { api.BaseURL = prev })

		if _, _, err := auth.ResolveAccessTokenWithSource(context.Background(), nil); err == nil {
			t.Fatal("expected mismatch error, got nil")
		}
	})
}
