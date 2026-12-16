package wizard

import (
	"fmt"
	"strings"
	"time"

	output "github.com/openstatusHQ/cli/internal/cli"
)

func ValidRFC3339(fieldName string) func(string) error {
	return func(s string) error {
		if s == "" {
			return fmt.Errorf("%s cannot be empty", fieldName)
		}
		if _, err := time.Parse(time.RFC3339, s); err != nil {
			return fmt.Errorf("%s must be valid RFC 3339 format (e.g. 2006-01-02T15:04:05Z)", fieldName)
		}
		return nil
	}
}

// ValidTimeInput accepts RFC 3339 timestamps as well as "now" or relative
// durations like "+1h" or "2h".
func ValidTimeInput(fieldName string) func(string) error {
	return func(s string) error {
		if strings.TrimSpace(s) == "" {
			return fmt.Errorf("%s cannot be empty", fieldName)
		}
		if _, err := output.ParseRelativeOrRFC3339(s, time.Now().UTC(), false); err != nil {
			return fmt.Errorf("%s must be RFC 3339 (e.g. 2026-12-16T15:00:00Z) or relative (e.g. now, +1h, 2h)", fieldName)
		}
		return nil
	}
}
