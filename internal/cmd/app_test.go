package cmd_test

import (
	"bytes"
	"context"
	"testing"

	"github.com/urfave/cli/v3"

	"github.com/openstatusHQ/cli/internal/auth"
	"github.com/openstatusHQ/cli/internal/cmd"
	"github.com/openstatusHQ/cli/internal/version"
)

func Test_NewApp(t *testing.T) {
	t.Parallel()

	t.Run("Returns valid app command", func(t *testing.T) {
		app := cmd.NewApp()

		if app == nil {
			t.Fatal("Expected non-nil app")
		}

		if app.Name != "openstatus" {
			t.Errorf("Expected app name 'openstatus', got %s", app.Name)
		}

		if app.Version != version.Version {
			t.Errorf("Expected version %q, got %s", version.Version, app.Version)
		}

		if !app.Suggest {
			t.Error("Expected Suggest to be true")
		}
	})

	t.Run("Has expected commands", func(t *testing.T) {
		app := cmd.NewApp()

		if len(app.Commands) != 15 {
			t.Errorf("Expected 15 commands, got %d", len(app.Commands))
		}

		expectedCommands := map[string]bool{
			"check":             false,
			"monitors":          false,
			"status-report":     false,
			"incident":          false,
			"maintenance":       false,
			"status-page":       false,
			"notification":      false,
			"private-locations": false,
			"run":               false,
			"whoami":            false,
			"login":             false,
			"logout":            false,
			"terraform":         false,
			"version":           false,
			"completion":        false,
		}

		for _, subcmd := range app.Commands {
			if _, exists := expectedCommands[subcmd.Name]; exists {
				expectedCommands[subcmd.Name] = true
			}
		}

		for name, found := range expectedCommands {
			if !found {
				t.Errorf("Expected command '%s' not found", name)
			}
		}
	})

	t.Run("Has correct usage text", func(t *testing.T) {
		app := cmd.NewApp()

		expectedUsage := "Monitor your services, respond to incidents, and keep your users informed"
		if app.Usage != expectedUsage {
			t.Errorf("Expected usage '%s', got '%s'", expectedUsage, app.Usage)
		}
	})

	t.Run("Has description", func(t *testing.T) {
		app := cmd.NewApp()

		if app.Description == "" {
			t.Error("Expected non-empty description")
		}
	})
}

func Test_AccessTokenFlagPositions(t *testing.T) {
	t.Run("root flag before subcommand resolves token", func(t *testing.T) {
		app := cmd.NewApp()
		app.Writer = &bytes.Buffer{}
		app.ErrWriter = &bytes.Buffer{}
		var resolved string
		for _, c := range app.Commands {
			if c.Name == "whoami" {
				c.Action = func(ctx context.Context, sub *cli.Command) error {
					var err error
					resolved, err = auth.ResolveAccessToken(ctx, sub)
					return err
				}
			}
		}
		if err := app.Run(context.Background(), []string{"openstatus", "-t", "root-tok", "whoami"}); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if resolved != "root-tok" {
			t.Errorf("resolved = %q, want %q", resolved, "root-tok")
		}
	})

	t.Run("subcommand flag after subcommand resolves token", func(t *testing.T) {
		app := cmd.NewApp()
		app.Writer = &bytes.Buffer{}
		app.ErrWriter = &bytes.Buffer{}
		var resolved string
		for _, c := range app.Commands {
			if c.Name == "whoami" {
				c.Action = func(ctx context.Context, sub *cli.Command) error {
					var err error
					resolved, err = auth.ResolveAccessToken(ctx, sub)
					return err
				}
			}
		}
		if err := app.Run(context.Background(), []string{"openstatus", "whoami", "-t", "sub-tok"}); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if resolved != "sub-tok" {
			t.Errorf("resolved = %q, want %q", resolved, "sub-tok")
		}
	})

	t.Run("root flag overrides OPENSTATUS_API_TOKEN env var", func(t *testing.T) {
		t.Setenv("OPENSTATUS_API_TOKEN", "env-tok")
		app := cmd.NewApp()
		app.Writer = &bytes.Buffer{}
		app.ErrWriter = &bytes.Buffer{}
		var resolved string
		for _, c := range app.Commands {
			if c.Name == "whoami" {
				c.Action = func(ctx context.Context, sub *cli.Command) error {
					var err error
					resolved, err = auth.ResolveAccessToken(ctx, sub)
					return err
				}
			}
		}
		if err := app.Run(context.Background(), []string{"openstatus", "-t", "root-tok", "whoami"}); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if resolved != "root-tok" {
			t.Errorf("resolved = %q, want %q", resolved, "root-tok")
		}
	})

	t.Run("subcommand flag overrides OPENSTATUS_API_TOKEN env var", func(t *testing.T) {
		t.Setenv("OPENSTATUS_API_TOKEN", "env-tok")
		app := cmd.NewApp()
		app.Writer = &bytes.Buffer{}
		app.ErrWriter = &bytes.Buffer{}
		var resolved string
		for _, c := range app.Commands {
			if c.Name == "whoami" {
				c.Action = func(ctx context.Context, sub *cli.Command) error {
					var err error
					resolved, err = auth.ResolveAccessToken(ctx, sub)
					return err
				}
			}
		}
		if err := app.Run(context.Background(), []string{"openstatus", "whoami", "-t", "sub-tok"}); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if resolved != "sub-tok" {
			t.Errorf("resolved = %q, want %q", resolved, "sub-tok")
		}
	})

	t.Run("falls back to OPENSTATUS_API_TOKEN when neither flag is passed", func(t *testing.T) {
		t.Setenv("OPENSTATUS_API_TOKEN", "env-tok")
		app := cmd.NewApp()
		app.Writer = &bytes.Buffer{}
		app.ErrWriter = &bytes.Buffer{}
		var resolved string
		for _, c := range app.Commands {
			if c.Name == "whoami" {
				c.Action = func(ctx context.Context, sub *cli.Command) error {
					var err error
					resolved, err = auth.ResolveAccessToken(ctx, sub)
					return err
				}
			}
		}
		if err := app.Run(context.Background(), []string{"openstatus", "whoami"}); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if resolved != "env-tok" {
			t.Errorf("resolved = %q, want %q", resolved, "env-tok")
		}
	})
}

func Test_CompletionCommand(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		shell string
		want  string
	}{
		{"zsh", "#compdef openstatus"},
		{"bash", "complete"},
		{"fish", "complete"},
		{"powershell", "Register-ArgumentCompleter"},
	} {
		t.Run(tc.shell, func(t *testing.T) {
			app := cmd.NewApp()
			var out bytes.Buffer
			app.Writer = &out
			app.ErrWriter = &bytes.Buffer{}
			if err := app.Run(context.Background(), []string{"openstatus", "completion", tc.shell}); err != nil {
				t.Fatalf("completion %s failed: %v", tc.shell, err)
			}
			if !bytes.Contains(out.Bytes(), []byte(tc.want)) {
				t.Errorf("completion %s output missing %q:\n%s", tc.shell, tc.want, out.String())
			}
		})
	}
}

func Test_CompletionCommand(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		shell string
		want  string
	}{
		{"zsh", "#compdef openstatus"},
		{"bash", "complete"},
		{"fish", "complete"},
		{"powershell", "Register-ArgumentCompleter"},
	} {
		t.Run(tc.shell, func(t *testing.T) {
			app := cmd.NewApp()
			var out bytes.Buffer
			app.Writer = &out
			app.ErrWriter = &bytes.Buffer{}
			if err := app.Run(context.Background(), []string{"openstatus", "completion", tc.shell}); err != nil {
				t.Fatalf("completion %s failed: %v", tc.shell, err)
			}
			if !bytes.Contains(out.Bytes(), []byte(tc.want)) {
				t.Errorf("completion %s output missing %q:\n%s", tc.shell, tc.want, out.String())
			}
		})
	}
}
