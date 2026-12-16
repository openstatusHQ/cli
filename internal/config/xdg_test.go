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
		if err := os.WriteFile(filepath.Join(tmp, "openstatus", "profiles", "staging", "token"), []byte("tok-stg"), 0o600); err != nil {
			t.Fatal(err)
		}
		// Invalid/credential-less dirs under profiles/ must be skipped by ListProfiles.
		if err := os.MkdirAll(filepath.Join(tmp, "openstatus", "profiles", ".hidden"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(tmp, "openstatus", "profiles", "empty"), 0o700); err != nil {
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

	t.Run("RemoveProfile respects persisted active_profile regardless of flag/env overrides", func(t *testing.T) {
		tmp := t.TempDir()
		t.Setenv("XDG_CONFIG_HOME", tmp)
		config.SetActiveProfileOverride("")
		t.Cleanup(func() { config.SetActiveProfileOverride("") })

		for _, name := range []string{"prod", "staging"} {
			dir := filepath.Join(tmp, "openstatus", "profiles", name)
			if err := os.MkdirAll(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "token"), []byte("tok-"+name), 0o600); err != nil {
				t.Fatal(err)
			}
		}

		// Case 1: Persisted active is "staging", override is "prod", remove "staging" -> clears persisted active.
		if err := config.SaveActiveProfile("staging"); err != nil {
			t.Fatal(err)
		}
		config.SetActiveProfileOverride("prod")
		if err := config.RemoveProfile("staging"); err != nil {
			t.Fatal(err)
		}
		config.SetActiveProfileOverride("")
		active, err := config.ActiveProfile()
		if err != nil || active != "" {
			t.Errorf("Case 1 active = (%q, %v), want cleared", active, err)
		}

		// Case 2: Persisted active is "prod", OPENSTATUS_PROFILE="staging", recreate & remove "staging" -> preserves "prod".
		stgDir := filepath.Join(tmp, "openstatus", "profiles", "staging")
		if err := os.MkdirAll(stgDir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(stgDir, "token"), []byte("tok-stg"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := config.SaveActiveProfile("prod"); err != nil {
			t.Fatal(err)
		}
		t.Setenv("OPENSTATUS_PROFILE", "staging")
		if err := config.RemoveProfile("staging"); err != nil {
			t.Fatal(err)
		}
		t.Setenv("OPENSTATUS_PROFILE", "")
		active, err = config.ActiveProfile()
		if err != nil || active != "prod" {
			t.Errorf("Case 2 active = (%q, %v), want prod preserved", active, err)
		}
	})
}
