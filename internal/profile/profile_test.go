package profile_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/openstatusHQ/cli/internal/config"
	"github.com/openstatusHQ/cli/internal/profile"
)

func Test_ProfileLifecycle(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", tmp)
	t.Setenv("OPENSTATUS_PROFILE", "")
	config.SetActiveProfileOverride("")
	t.Cleanup(func() { config.SetActiveProfileOverride("") })

	// Seed default + staging profiles
	defDir := filepath.Join(tmp, "openstatus")
	stgDir := filepath.Join(defDir, "profiles", "staging")
	if err := os.MkdirAll(stgDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(defDir, "token"), []byte("tok-prod"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stgDir, "oauth.json"), []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := config.SaveProfileMeta("staging", config.ProfileMeta{
		WorkspaceName: "Acme Staging",
		WorkspaceSlug: "acme-staging",
		APIURL:        "https://api.openstatus.dev",
	}); err != nil {
		t.Fatal(err)
	}

	entries, err := profile.LoadEntries()
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Fatalf("len(entries) = %d, want 2", len(entries))
	}
	if entries[0].Name != "default" || !entries[0].Active || entries[0].Auth != "token" {
		t.Errorf("unexpected default entry: %+v", entries[0])
	}
	if entries[1].Name != "staging" || entries[1].Active || entries[1].Auth != "oauth" || entries[1].WorkspaceSlug != "acme-staging" {
		t.Errorf("unexpected staging entry: %+v", entries[1])
	}

	cmd := profile.ProfileCmd()
	if err := cmd.Run(context.Background(), []string{"profile", "use", "staging"}); err != nil {
		t.Fatalf("profile use staging error: %v", err)
	}

	active, err := config.ActiveProfile()
	if err != nil || active != "staging" {
		t.Fatalf("active profile = (%q, %v), want staging", active, err)
	}

	if err := cmd.Run(context.Background(), []string{"profile", "remove", "staging", "-y"}); err != nil {
		t.Fatalf("profile remove staging error: %v", err)
	}
	entries, err = profile.LoadEntries()
	if err != nil || len(entries) != 1 || entries[0].Name != "default" {
		t.Errorf("entries after remove = %+v, err=%v", entries, err)
	}
}
