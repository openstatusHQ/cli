package cli

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/fatih/color"
)

// ParseInterval parses a duration string with a fallback default and enforces a
// minimum 1-second interval so callers cannot busy-loop the API.
func ParseInterval(raw string, def time.Duration) (time.Duration, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return def, nil
	}
	d, err := time.ParseDuration(raw)
	if err != nil {
		return 0, UsageErrorf("invalid --interval %q: expected a Go duration like 5s, 10s, or 1m", raw)
	}
	if d < time.Second {
		return 0, UsageErrorf("invalid --interval %q: must be at least 1s", raw)
	}
	return d, nil
}

// Watch repeatedly invokes render at interval until ctx is cancelled, clearing
// the terminal on each frame when stdout is a TTY.
func Watch(ctx context.Context, interval time.Duration, render func(ctx context.Context, w io.Writer) error) error {
	return watchTo(ctx, os.Stdout, os.Stderr, IsTerminal(), interval, render)
}

func watchTo(ctx context.Context, stdout, stderr io.Writer, tty bool, interval time.Duration, render func(ctx context.Context, w io.Writer) error) error {
	if IsJSONOutput() {
		return UsageErrorf("--watch cannot be used with --json")
	}

	first := true
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		var buf bytes.Buffer
		err := render(ctx, &buf)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			if first {
				return err
			}
			msg := fmt.Sprintf("Refresh failed: %v", err)
			if !color.NoColor {
				fmt.Fprintln(stderr, color.YellowString("⚠ Warning:")+" "+msg)
			} else {
				fmt.Fprintln(stderr, "Warning: "+msg)
			}
		} else {
			if tty {
				header := fmt.Sprintf("Every %s · Updated %s · Ctrl-C to stop", interval, time.Now().Format("15:04:05"))
				if !color.NoColor {
					header = color.New(color.Faint).Sprint(header)
				}
				fmt.Fprint(stdout, "\x1b[H\x1b[2J")
				fmt.Fprintf(stdout, "%s\n\n", header)
			}
			_, _ = stdout.Write(buf.Bytes())
		}
		first = false

		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}
