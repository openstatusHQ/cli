package config_test

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/openstatusHQ/cli/internal/config"
)

func Test_Profiles(t *testing.T) {
	t.Run("default paths stay backward compatible", func(t *testing.T) {
		tmp := t.TempDir()
		t.Setenv("XDG_CONFIG_HOME", tmp)
		t.Setenv("OPENSTATUS_PROFILE", "")
		config.SetActiveProfileOverride("")
		t.Cleanup(func() { config.SetActiveProfileOverride("") })

		tp, err := config.TokenPath()
		if err != nil {
			t.Fatal(err)
		}
		want := filepath.Join(tmp, "openstatus", "token")
		if tp != want {
			t.Errorf("TokenPath() = %q, want %q", tp, want)
		}

		op, err := config.OAuthPath()
		if err != nil {
			t.Fatal(err)
		}
		wantOAuth := filepath.Join(tmp, "openstatus", "oauth.json")
		if op != wantOAuth {
			t.Errorf("OAuthPath() = %q, want %q", op, wantOAuth)
		}
	})

	t.Run("precedence: flag override > env > active_profile", func(t *testing.T) {
		tmp := t.TempDir()
		t.Setenv("XDG_CONFIG_HOME", tmp)
		t.Cleanup(func() { config.SetActiveProfileOverride("") })

		if err := config.SaveActiveProfile("prod"); err != nil {
			t.Fatal(err)
		}
		got, err := config.ActiveProfile()
		if err != nil || got != "prod" {
			t.Fatalf("from file: got (%q, %v), want (prod, nil)", got, err)
		}

		t.Setenv("OPENSTATUS_PROFILE", "staging")
		got, err = config.ActiveProfile()
		if err != nil || got != "staging" {
			t.Fatalf("from env: got (%q, %v), want (staging, nil)", got, err)
		}

		config.SetActiveProfileOverride("dev")
		got, err = config.ActiveProfile()
		if err != nil || got != "dev" {
			t.Fatalf("from override: got (%q, %v), want (dev, nil)", got, err)
		}

		tp, err := config.TokenPath()
		if err != nil {
			t.Fatal(err)
		}
		want := filepath.Join(tmp, "openstatus", "profiles", "dev", "token")
		if tp != want {
			t.Errorf("TokenPath() = %q, want %q", tp, want)
		}
	})

	t.Run("validates profile names", func(t *testing.T) {
		for _, valid := range []string{"", "default", "prod", "us-east.1", "staging_2"} {
			if err := config.ValidateProfileName(valid); err != nil {
				t.Errorf("ValidateProfileName(%q) unexpected error: %v", valid, err)
			}
		}
		for _, bad := range []string{"../evil", "a/b", "-starts-dash", "has spaces"} {
			if err := config.ValidateProfileName(bad); err == nil {
				t.Errorf("ValidateProfileName(%q) expected error, got nil", bad)
			}
		}
	})

	t.Run("save metadata, list, and remove profile", func(t *testing.T) {
		tmp := t.TempDir()
		t.Setenv("XDG_CONFIG_HOME", tmp)
		t.Setenv("OPENSTATUS_PROFILE", "")
		config.SetActiveProfileOverride("")
		t.Cleanup(func() { config.SetActiveProfileOverride("") })

		if err := os.MkdirAll(filepath.Join(tmp, "openstatus"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(tmp, "openstatus", "token"), []byte("tok-def"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := config.SaveProfileMeta("staging", config.ProfileMeta{
			WorkspaceName: "Acme Staging",
			WorkspaceSlug: "acme-staging",
			APIURL:        "https://api.openstatus.dev",
		}); err != nil {
			t.Fatal(err)
		}
		if err := config.SaveActiveProfile("staging"); err != nil {
			t.Fatal(err)
		}

		profiles, err := config.ListProfiles()
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(profiles, []string{"default", "staging"}) {
			t.Fatalf("ListProfiles() = %v, want [default staging]", profiles)
		}

		meta, err := config.LoadProfileMeta("staging")
		if err != nil || meta == nil || meta.WorkspaceSlug != "acme-staging" {
			t.Fatalf("LoadProfileMeta() = (%+v, %v)", meta, err)
		}

		if err := config.RemoveProfile("staging"); err != nil {
			t.Fatal(err)
		}
		active, err := config.ActiveProfile()
		if err != nil || active != "" {
			t.Errorf("expected active profile cleared after removal, got (%q, %v)", active, err)
		}
		profiles, err = config.ListProfiles()
		if err != nil || !slices.Equal(profiles, []string{"default"}) {
			t.Errorf("ListProfiles() after remove = %v, err=%v", profiles, err)
		}
	})
}
