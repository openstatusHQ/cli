package auth

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	clilib "github.com/urfave/cli/v3"

	"github.com/openstatusHQ/cli/internal/api"
	output "github.com/openstatusHQ/cli/internal/cli"
	"github.com/openstatusHQ/cli/internal/config"
)

// ResolveAccessToken extracts the access token from CLI flags or falls back to saved token.
func ResolveAccessToken(ctx context.Context, cmd *clilib.Command) (string, error) {
	tok, _, err := ResolveAccessTokenWithSource(ctx, cmd)
	return tok, err
}

// ResolveAccessTokenWithSource resolves the access token and describes where
// it came from (flag, environment variable, OAuth login, or token file).
func ResolveAccessTokenWithSource(ctx context.Context, cmd *clilib.Command) (string, string, error) {
	if cmd != nil {
		if subTok := cmd.String("access-token"); subTok != "" {
			return subTok, "flag (--access-token)", nil
		}
		if cmd.Root() != nil {
			if rootTok := cmd.Root().String("access-token"); rootTok != "" {
				if env := os.Getenv("OPENSTATUS_API_TOKEN"); env != "" && rootTok == env && !hasExplicitAccessTokenFlag(os.Args[1:]) {
					return rootTok, "env (OPENSTATUS_API_TOKEN)", nil
				}
				return rootTok, "flag (--access-token)", nil
			}
		}
	}
	return resolveSavedTokenWithSource(ctx)
}

func resolveSavedTokenWithSource(ctx context.Context) (string, string, error) {
	if env := os.Getenv("OPENSTATUS_API_TOKEN"); env != "" {
		return env, "env (OPENSTATUS_API_TOKEN)", nil
	}

	creds, err := LoadOAuth()
	if err != nil {
		return "", "", err
	}
	if creds != nil {
		tok, err := resolveOAuthToken(ctx, api.DefaultHTTPClient, creds)
		if err != nil {
			return "", "", err
		}
		return tok, "oauth", nil
	}

	tokenPath, err := config.TokenPath()
	if err == nil {
		data, readErr := os.ReadFile(tokenPath)
		if readErr == nil {
			tok := strings.TrimSpace(string(data))
			if tok != "" {
				if active, actErr := config.ActiveProfile(); actErr == nil {
					if meta, metaErr := config.LoadProfileMeta(active); metaErr == nil && meta != nil && meta.APIURL != "" && meta.APIURL != api.BaseURL {
						return "", "", output.NewError(output.KindUnauthenticated,
							"you are logged in to %s, but the CLI is targeting %s. Run 'openstatus login' to log in there", meta.APIURL, api.BaseURL)
					}
				}
				return tok, "token file", nil
			}
		} else if !os.IsNotExist(readErr) {
			return "", "", fmt.Errorf("failed to read token file %s: %w", tokenPath, readErr)
		}
	}

	return "", "", output.NewError(output.KindUnauthenticated, "no API token found. Set OPENSTATUS_API_TOKEN env var, or run 'openstatus login'")
}

func hasExplicitAccessTokenFlag(args []string) bool {
	// Only inspect top-level flags or explicit flags; skip values following common value flags.
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			return false
		}
		if a == "-t" || a == "--access-token" ||
			strings.HasPrefix(a, "--access-token=") ||
			strings.HasPrefix(a, "-t=") ||
			(strings.HasPrefix(a, "-t") && len(a) > 2) {
			return true
		}
	}
	return false
}

func ResolveToken(ctx context.Context, flagValue string) (string, error) {
	if flagValue != "" {
		return flagValue, nil
	}
	tok, _, err := resolveSavedTokenWithSource(ctx)
	return tok, err
}

// SaveToken stores an API key, replacing any browser login.
func SaveToken(token string) error {
	tokenPath, err := config.TokenPath()
	if err != nil {
		return fmt.Errorf("failed to determine token path: %w", err)
	}
	if err := writeSecret(tokenPath, []byte(token)); err != nil {
		return err
	}
	oauthPath, err := config.OAuthPath()
	if err != nil {
		return fmt.Errorf("failed to determine credentials path: %w", err)
	}
	if err := os.Remove(oauthPath); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("failed to remove previous login: %w", err)
	}
	return nil
}

// writeSecret atomically writes data to path, readable only by the user.
func writeSecret(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("failed to create config directory: %w", err)
	}

	tmpFile, err := os.CreateTemp(dir, ".token-*")
	if err != nil {
		return fmt.Errorf("failed to create temp file: %w", err)
	}
	tmpPath := tmpFile.Name()

	if _, err := tmpFile.Write(data); err != nil {
		tmpFile.Close()
		os.Remove(tmpPath)
		return fmt.Errorf("failed to write token: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		os.Remove(tmpPath)
		return fmt.Errorf("failed to close temp file: %w", err)
	}
	if err := os.Chmod(tmpPath, 0o600); err != nil {
		os.Remove(tmpPath)
		return fmt.Errorf("failed to set token file permissions: %w", err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		os.Remove(tmpPath)
		return fmt.Errorf("failed to save token: %w", err)
	}
	return nil
}

// RemoveToken deletes the saved API key and browser login. It reports false if
// neither was saved.
func RemoveToken() (bool, error) {
	removed := false
	for _, pathFn := range []func() (string, error){config.TokenPath, config.OAuthPath} {
		path, err := pathFn()
		if err != nil {
			return false, fmt.Errorf("failed to determine token path: %w", err)
		}
		err = os.Remove(path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return false, fmt.Errorf("failed to remove token: %w", err)
		}
		removed = true
	}
	return removed, nil
}
