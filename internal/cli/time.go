package cli

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/fatih/color"
)

const humanRelativeWindow = 30 * 24 * time.Hour

// FormatRelative formats t relative to now in compact human units.
func FormatRelative(t, now time.Time) string {
	if !t.After(now) {
		diff := now.Sub(t)
		switch {
		case diff < time.Minute:
			return "just now"
		case diff < time.Hour:
			return fmt.Sprintf("%dm ago", int(diff.Minutes()))
		case diff < 24*time.Hour:
			return fmt.Sprintf("%dh ago", int(diff.Hours()))
		default:
			return fmt.Sprintf("%dd ago", int(diff.Hours()/24))
		}
	}

	ahead := t.Sub(now)
	switch {
	case ahead < time.Minute:
		return "in <1m"
	case ahead < time.Hour:
		return fmt.Sprintf("in %dm", int(ahead.Minutes()))
	case ahead < 24*time.Hour:
		return fmt.Sprintf("in %dh", int(ahead.Hours()))
	default:
		return fmt.Sprintf("in %dd", int(ahead.Hours()/24))
	}
}

// FormatHumanTimestamp formats an RFC 3339 timestamp for terminal display,
// appending a dimmed relative offset when within 30 days of now.
func FormatHumanTimestamp(rfc3339 string) string {
	return FormatHumanTimestampAt(rfc3339, time.Now().UTC())
}

// FormatHumanTimestampAt formats an RFC 3339 timestamp relative to now.
func FormatHumanTimestampAt(rfc3339 string, now time.Time) string {
	if rfc3339 == "" {
		return ""
	}
	t, err := time.Parse(time.RFC3339, rfc3339)
	if err != nil {
		return rfc3339
	}
	base := t.UTC().Format("2006-01-02 15:04 UTC")
	diff := now.Sub(t)
	if diff < 0 {
		diff = -diff
	}
	if diff > humanRelativeWindow {
		return base
	}
	rel := "(" + FormatRelative(t, now) + ")"
	if !color.NoColor {
		rel = color.New(color.Faint).Sprint(rel)
	}
	return base + " " + rel
}

// ParseDuration parses a positive duration string supporting Go units (s, m, h)
// as well as d (24h) and w (7*24h).
func ParseDuration(raw string) (time.Duration, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, UsageErrorf("duration cannot be empty")
	}
	if d, err := time.ParseDuration(s); err == nil {
		if d <= 0 {
			return 0, UsageErrorf("duration %q must be positive", raw)
		}
		return d, nil
	}

	unit := s[len(s)-1]
	numStr := s[:len(s)-1]
	var mult time.Duration
	switch unit {
	case 'd':
		mult = 24 * time.Hour
	case 'w':
		mult = 7 * 24 * time.Hour
	default:
		return 0, UsageErrorf("invalid duration %q: expected e.g. 30m, 1h, 2d, 1w", raw)
	}
	val, err := strconv.ParseFloat(numStr, 64)
	if err != nil || math.IsNaN(val) || math.IsInf(val, 0) || val <= 0 || val > float64(math.MaxInt64)/float64(mult) {
		return 0, UsageErrorf("invalid duration %q: expected e.g. 30m, 1h, 2d, 1w", raw)
	}
	return time.Duration(val * float64(mult)), nil
}

// ParseRelativeOrRFC3339 parses either an RFC 3339 timestamp, "now", or a
// relative duration such as "-30m", "+2h", "1h", "7d". When no sign is given,
// defaultPast subtracts the duration from now when true and adds it when false.
func ParseRelativeOrRFC3339(raw string, now time.Time, defaultPast bool) (time.Time, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return time.Time{}, UsageErrorf("timestamp cannot be empty")
	}
	if strings.EqualFold(s, "now") {
		return now.UTC(), nil
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.UTC(), nil
	}

	sign := 1
	if defaultPast {
		sign = -1
	}
	durStr := s
	switch {
	case strings.HasPrefix(s, "+"):
		sign = 1
		durStr = strings.TrimPrefix(s, "+")
	case strings.HasPrefix(s, "-"):
		sign = -1
		durStr = strings.TrimPrefix(s, "-")
	}
	if durStr == "" || durStr[0] == '+' || durStr[0] == '-' || unicode.IsSpace(rune(durStr[0])) {
		return time.Time{}, UsageErrorf("invalid RFC 3339 timestamp or relative duration %q (e.g. 2026-10-16T10:30:00Z, 1h, 7d, now)", raw)
	}

	d, err := ParseDuration(durStr)
	if err != nil {
		return time.Time{}, UsageErrorf("invalid RFC 3339 timestamp or relative duration %q (e.g. 2026-10-16T10:30:00Z, 1h, 7d, now)", raw)
	}
	return now.UTC().Add(time.Duration(sign) * d), nil
}
