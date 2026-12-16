package cli

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func Test_ParseInterval(t *testing.T) {
	t.Parallel()

	d, err := ParseInterval("", 10*time.Second)
	if err != nil || d != 10*time.Second {
		t.Fatalf("empty got (%v, %v), want (10s, nil)", d, err)
	}

	d, err = ParseInterval("5s", 10*time.Second)
	if err != nil || d != 5*time.Second {
		t.Fatalf("5s got (%v, %v), want (5s, nil)", d, err)
	}

	for _, bad := range []string{"500ms", "0s", "-2s", "abc"} {
		if _, err := ParseInterval(bad, 10*time.Second); err == nil {
			t.Errorf("ParseInterval(%q) expected error, got nil", bad)
		}
	}
}

func Test_Watch(t *testing.T) {
	t.Run("rejects JSON output", func(t *testing.T) {
		SetJSONOutput(true)
		t.Cleanup(func() { SetJSONOutput(false) })
		var out, errBuf bytes.Buffer
		err := watchTo(context.Background(), &out, &errBuf, false, time.Second, func(ctx context.Context, w io.Writer) error {
			return nil
		})
		if err == nil || !strings.Contains(err.Error(), "--json") {
			t.Fatalf("expected --json error, got %v", err)
		}
	})

	t.Run("first-tick error is returned", func(t *testing.T) {
		var out, errBuf bytes.Buffer
		err := watchTo(context.Background(), &out, &errBuf, false, time.Second, func(ctx context.Context, w io.Writer) error {
			return errors.New("boom")
		})
		if err == nil || err.Error() != "boom" {
			t.Fatalf("expected boom error, got %v", err)
		}
	})

	t.Run("renders multiple frames and stops cleanly on cancel", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		var count atomic.Int32
		var out, errBuf bytes.Buffer
		err := watchTo(ctx, &out, &errBuf, true, 15*time.Millisecond, func(ctx context.Context, w io.Writer) error {
			n := count.Add(1)
			_, _ = io.WriteString(w, "frame\n")
			if n >= 2 {
				cancel()
			}
			return nil
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if count.Load() < 2 {
			t.Errorf("expected at least 2 frames, got %d", count.Load())
		}
		if !strings.Contains(out.String(), "\x1b[H\x1b[2J") || !strings.Contains(out.String(), "Ctrl-C to stop") {
			t.Errorf("expected TTY clear and header in output, got %q", out.String())
		}
	})
}
