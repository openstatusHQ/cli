package cli_test

import (
	"testing"
	"time"

	"github.com/fatih/color"

	"github.com/openstatusHQ/cli/internal/cli"
)

func Test_FormatRelative(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)

	cases := []struct {
		t    time.Time
		want string
	}{
		{now.Add(-20 * time.Second), "just now"},
		{now.Add(-5 * time.Minute), "5m ago"},
		{now.Add(-3 * time.Hour), "3h ago"},
		{now.Add(-4 * 24 * time.Hour), "4d ago"},
		{now.Add(20 * time.Second), "in <1m"},
		{now.Add(15 * time.Minute), "in 15m"},
		{now.Add(2 * time.Hour), "in 2h"},
		{now.Add(48 * time.Hour), "in 2d"},
	}
	for _, tc := range cases {
		if got := cli.FormatRelative(tc.t, now); got != tc.want {
			t.Errorf("FormatRelative(%s) = %q, want %q", tc.t, got, tc.want)
		}
	}
}

func Test_FormatHumanTimestampAt(t *testing.T) {
	prev := color.NoColor
	color.NoColor = true
	t.Cleanup(func() { color.NoColor = prev })

	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	if got := cli.FormatHumanTimestampAt("2026-12-16T11:55:00Z", now); got != "2026-12-16 11:55 UTC (5m ago)" {
		t.Errorf("recent = %q", got)
	}
	if got := cli.FormatHumanTimestampAt("2026-01-01T10:00:00Z", now); got != "2026-01-01 10:00 UTC" {
		t.Errorf("old = %q", got)
	}
}

func Test_ParseRelativeOrRFC3339(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)

	cases := []struct {
		raw         string
		defaultPast bool
		want        time.Time
		wantErr     bool
	}{
		{"now", true, now, false},
		{"2026-12-16T10:00:00Z", true, time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC), false},
		{"1h", true, now.Add(-time.Hour), false},
		{"1h", false, now.Add(time.Hour), false},
		{"+2h", true, now.Add(2 * time.Hour), false},
		{"-30m", false, now.Add(-30 * time.Minute), false},
		{"7d", true, now.Add(-7 * 24 * time.Hour), false},
		{"1w", false, now.Add(7 * 24 * time.Hour), false},
		{"yesterday", true, time.Time{}, true},
		{"", true, time.Time{}, true},
		{"++1h", true, time.Time{}, true},
		{"-+1h", true, time.Time{}, true},
		{"+ 1h", true, time.Time{}, true},
		{"NaNd", true, time.Time{}, true},
		{"Infd", true, time.Time{}, true},
		{"1e30d", true, time.Time{}, true},
		{"0s", true, time.Time{}, true},
	}

	for _, tc := range cases {
		got, err := cli.ParseRelativeOrRFC3339(tc.raw, now, tc.defaultPast)
		if (err != nil) != tc.wantErr {
			t.Errorf("ParseRelativeOrRFC3339(%q) err=%v, wantErr=%v", tc.raw, err, tc.wantErr)
			continue
		}
		if !tc.wantErr && !got.Equal(tc.want) {
			t.Errorf("ParseRelativeOrRFC3339(%q) = %s, want %s", tc.raw, got, tc.want)
		}
	}
}

func Test_ParseDuration(t *testing.T) {
	t.Parallel()

	for _, ok := range []struct {
		raw  string
		want time.Duration
	}{
		{"30m", 30 * time.Minute},
		{"2h", 2 * time.Hour},
		{"1.5d", 36 * time.Hour},
		{"1w", 7 * 24 * time.Hour},
	} {
		got, err := cli.ParseDuration(ok.raw)
		if err != nil || got != ok.want {
			t.Errorf("ParseDuration(%q) = (%v, %v), want (%v, nil)", ok.raw, got, err, ok.want)
		}
	}

	for _, bad := range []string{"", "0s", "-5m", "-2d", "NaNd", "Infd", "+Infd", "1e30d", "110000d", "abc"} {
		if _, err := cli.ParseDuration(bad); err == nil {
			t.Errorf("ParseDuration(%q) = nil error, want error", bad)
		}
	}
}
