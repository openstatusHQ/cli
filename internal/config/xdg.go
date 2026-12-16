package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
)

const DefaultProfileName = "default"

var profileNamePattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,63}$`)

var (
	profileMu             sync.RWMutex
	activeProfileOverride string
)

// ProfileMeta stores display metadata for a saved profile so listing profiles
// or resolving dashboard URLs does not always require an extra API call.
type ProfileMeta struct {
	WorkspaceName string `json:"workspace_name,omitempty"`
	WorkspaceSlug string `json:"workspace_slug,omitempty"`
	APIURL        string `json:"api_url,omitempty"`
	UpdatedAt     string `json:"updated_at,omitempty"`
}

func ConfigDir() (string, error) {
	if xdg := os.Getenv("XDG_CONFIG_HOME"); xdg != "" {
		return filepath.Join(xdg, "openstatus"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("cannot determine home directory: %w", err)
	}
	return filepath.Join(home, ".config", "openstatus"), nil
}

// SetActiveProfileOverride sets the per-invocation --profile override.
func SetActiveProfileOverride(name string) {
	profileMu.Lock()
	activeProfileOverride = strings.TrimSpace(name)
	profileMu.Unlock()
}

// GetActiveProfileOverride returns the per-invocation --profile override.
func GetActiveProfileOverride() string {
	profileMu.RLock()
	v := activeProfileOverride
	profileMu.RUnlock()
	return v
}

// ValidateProfileName verifies name is empty, "default", or a safe filename-friendly identifier.
func ValidateProfileName(name string) error {
	name = strings.TrimSpace(name)
	if name == "" || name == DefaultProfileName {
		return nil
	}
	if !profileNamePattern.MatchString(name) {
		return fmt.Errorf("invalid profile name %q: must start with alphanumeric and contain only letters, numbers, '.', '_', or '-' (max 64 chars)", name)
	}
	return nil
}

// ActiveProfile returns the active named profile, or "" when using the default
// root config location. Precedence: --profile flag > OPENSTATUS_PROFILE > saved active_profile.
func ActiveProfile() (string, error) {
	if override := GetActiveProfileOverride(); override != "" {
		if err := ValidateProfileName(override); err != nil {
			return "", err
		}
		if override == DefaultProfileName {
			return "", nil
		}
		return override, nil
	}

	if env := strings.TrimSpace(os.Getenv("OPENSTATUS_PROFILE")); env != "" {
		if err := ValidateProfileName(env); err != nil {
			return "", err
		}
		if env == DefaultProfileName {
			return "", nil
		}
		return env, nil
	}

	path, err := ActiveProfileFilePath()
	if err != nil {
		return "", err
	}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("failed to read active profile: %w", err)
	}
	name := strings.TrimSpace(string(data))
	if name == "" || name == DefaultProfileName {
		return "", nil
	}
	if err := ValidateProfileName(name); err != nil {
		return "", err
	}
	return name, nil
}

// readPersistedActiveProfile reads only the active_profile file on disk,
// ignoring --profile flags and OPENSTATUS_PROFILE env overrides.
func readPersistedActiveProfile() (string, error) {
	path, err := ActiveProfileFilePath()
	if err != nil {
		return "", err
	}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("failed to read active profile: %w", err)
	}
	name := strings.TrimSpace(string(data))
	if name == "" || name == DefaultProfileName {
		return "", nil
	}
	return name, nil
}

// ActiveProfileFilePath returns the path storing the currently selected named profile.
func ActiveProfileFilePath() (string, error) {
	dir, err := ConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "active_profile"), nil
}

// SaveActiveProfile persists the active profile selection (clearing it for default).
func SaveActiveProfile(profile string) error {
	profile = strings.TrimSpace(profile)
	if err := ValidateProfileName(profile); err != nil {
		return err
	}
	path, err := ActiveProfileFilePath()
	if err != nil {
		return err
	}
	if profile == "" || profile == DefaultProfileName {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("failed to reset active profile: %w", err)
		}
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("failed to create config directory: %w", err)
	}
	return os.WriteFile(path, []byte(profile+"\n"), 0o600)
}

// ProfileDir returns the directory for the named profile, or ConfigDir() for
// the default profile (empty string or "default").
func ProfileDir(profile string) (string, error) {
	dir, err := ConfigDir()
	if err != nil {
		return "", err
	}
	profile = strings.TrimSpace(profile)
	if profile == "" || profile == DefaultProfileName {
		return dir, nil
	}
	if err := ValidateProfileName(profile); err != nil {
		return "", err
	}
	return filepath.Join(dir, "profiles", profile), nil
}

// ProfileTokenPath returns the token file path for a specific profile.
func ProfileTokenPath(profile string) (string, error) {
	dir, err := ProfileDir(profile)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "token"), nil
}

// ProfileOAuthPath returns the OAuth credentials path for a specific profile.
func ProfileOAuthPath(profile string) (string, error) {
	dir, err := ProfileDir(profile)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "oauth.json"), nil
}

// ProfileMetaPath returns the metadata file path for a specific profile.
func ProfileMetaPath(profile string) (string, error) {
	dir, err := ProfileDir(profile)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "meta.json"), nil
}

// SaveProfileMeta writes workspace metadata for the given profile ("" for default).
func SaveProfileMeta(profile string, meta ProfileMeta) error {
	path, err := ProfileMetaPath(profile)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("failed to create profile directory: %w", err)
	}
	data, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal profile metadata: %w", err)
	}
	return os.WriteFile(path, data, 0o600)
}

// LoadProfileMeta reads metadata for the given profile, or returns nil if absent.
func LoadProfileMeta(profile string) (*ProfileMeta, error) {
	path, err := ProfileMetaPath(profile)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to read profile metadata: %w", err)
	}
	var meta ProfileMeta
	if err := json.Unmarshal(data, &meta); err != nil {
		return nil, fmt.Errorf("failed to parse profile metadata: %w", err)
	}
	return &meta, nil
}

// ListProfiles returns configured profile names (including "default" if any
// default credentials exist).
func ListProfiles() ([]string, error) {
	dir, err := ConfigDir()
	if err != nil {
		return nil, err
	}

	var profiles []string
	for _, f := range []string{"token", "oauth.json"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err == nil {
			profiles = append(profiles, DefaultProfileName)
			break
		}
	}

	entries, err := os.ReadDir(filepath.Join(dir, "profiles"))
	if err != nil && !os.IsNotExist(err) {
		return nil, fmt.Errorf("failed to read profiles directory: %w", err)
	}
	var named []string
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		name := e.Name()
		if name == DefaultProfileName || ValidateProfileName(name) != nil {
			continue
		}
		subDir := filepath.Join(dir, "profiles", name)
		hasCreds := false
		for _, f := range []string{"token", "oauth.json"} {
			if _, err := os.Stat(filepath.Join(subDir, f)); err == nil {
				hasCreds = true
				break
			}
		}
		if hasCreds {
			named = append(named, name)
		}
	}
	sort.Strings(named)
	profiles = append(profiles, named...)
	return profiles, nil
}

// RemoveProfileMeta removes saved workspace metadata for profile and deletes
// an empty named profile directory left behind after logout.
func RemoveProfileMeta(profile string) error {
	profile = strings.TrimSpace(profile)
	if err := ValidateProfileName(profile); err != nil {
		return err
	}
	metaPath, err := ProfileMetaPath(profile)
	if err != nil {
		return err
	}
	if err := os.Remove(metaPath); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("failed to remove profile metadata: %w", err)
	}
	if profile != "" && profile != DefaultProfileName {
		dir, err := ProfileDir(profile)
		if err == nil {
			entries, readErr := os.ReadDir(dir)
			if readErr == nil && len(entries) == 0 {
				_ = os.Remove(dir)
			}
		}
	}
	return nil
}

// RemoveProfile deletes stored credentials and metadata for profile, and clears
// persisted active_profile if it pointed to that profile.
func RemoveProfile(profile string) error {
	profile = strings.TrimSpace(profile)
	if err := ValidateProfileName(profile); err != nil {
		return err
	}
	dir, err := ProfileDir(profile)
	if err != nil {
		return err
	}
	if profile == "" || profile == DefaultProfileName {
		for _, f := range []string{"token", "oauth.json", "meta.json"} {
			if err := os.Remove(filepath.Join(dir, f)); err != nil && !os.IsNotExist(err) {
				return fmt.Errorf("failed to remove %s: %w", f, err)
			}
		}
	} else {
		if err := os.RemoveAll(dir); err != nil {
			return fmt.Errorf("failed to remove profile %q: %w", profile, err)
		}
	}

	persisted, err := readPersistedActiveProfile()
	if err != nil {
		return err
	}
	if persisted == profile || ((profile == "" || profile == DefaultProfileName) && persisted == "") {
		return SaveActiveProfile("")
	}
	return nil
}

func TokenPath() (string, error) {
	profile, err := ActiveProfile()
	if err != nil {
		return "", err
	}
	return ProfileTokenPath(profile)
}

// OAuthPath is where a browser login stores its tokens. It is separate from
// TokenPath because that file holds a bare API key, which older CLI versions
// read verbatim.
func OAuthPath() (string, error) {
	profile, err := ActiveProfile()
	if err != nil {
		return "", err
	}
	return ProfileOAuthPath(profile)
}

func UserConfigPath() (string, error) {
	dir, err := ConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "config.yaml"), nil
}
