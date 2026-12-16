package status_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	output "github.com/openstatusHQ/cli/internal/cli"
	"github.com/openstatusHQ/cli/internal/status"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func okJSON(body string) *http.Response {
	return &http.Response{
		StatusCode: http.StatusOK,
		Body:       io.NopCloser(strings.NewReader(body)),
		Header:     http.Header{"Content-Type": []string{"application/json"}},
	}
}

func errJSON(code int, body string) *http.Response {
	return &http.Response{
		StatusCode: code,
		Body:       io.NopCloser(strings.NewReader(body)),
		Header:     http.Header{"Content-Type": []string{"application/json"}},
	}
}

func Test_FetchAndRenderSnapshot(t *testing.T) {
	t.Run("healthy workspace reports operational", func(t *testing.T) {
		hc := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			switch {
			case strings.HasSuffix(r.URL.Path, "/ListMonitors"):
				return okJSON(`{"httpMonitors":[{"id":"101","name":"API","active":true}],"totalSize":1}`), nil
			case strings.HasSuffix(r.URL.Path, "/GetMonitorStatus"):
				return okJSON(`{"id":"101","regions":[{"region":"REGION_FLY_FRA","status":"MONITOR_STATUS_ACTIVE"}]}`), nil
			case strings.HasSuffix(r.URL.Path, "/ListIncidents"):
				return okJSON(`{"incidents":[],"totalSize":0}`), nil
			case strings.HasSuffix(r.URL.Path, "/ListStatusReports"):
				return okJSON(`{"statusReports":[],"totalSize":0}`), nil
			case strings.HasSuffix(r.URL.Path, "/ListMaintenances"):
				return okJSON(`{"maintenances":[],"totalSize":0}`), nil
			case strings.HasSuffix(r.URL.Path, "/ListPrivateLocations"):
				return okJSON(`{"privateLocations":[{"id":"pl_1","name":"eu-k8s","status":"PRIVATE_LOCATION_STATUS_ACTIVE"}],"totalSize":1}`), nil
			default:
				return errJSON(http.StatusNotFound, `{}`), nil
			}
		})}

		snap, err := status.FetchSnapshot(context.Background(), hc, "tok")
		if err != nil {
			t.Fatalf("FetchSnapshot error: %v", err)
		}
		if snap.Overall != "operational" {
			t.Errorf("Overall = %q, want operational", snap.Overall)
		}
		var buf bytes.Buffer
		if err := status.RenderSnapshot(&buf, snap); err != nil {
			t.Fatal(err)
		}
		out := buf.String()
		if !strings.Contains(out, "All systems operational") || !strings.Contains(out, "1 active, 0 degraded, 0 error, 0 paused") {
			t.Errorf("unexpected healthy output:\n%s", out)
		}
	})

	t.Run("issues workspace lists monitors, incidents, reports, maintenances, and offline locations", func(t *testing.T) {
		futureFrom := time.Now().UTC().Add(time.Hour).Format(time.RFC3339)
		futureTo := time.Now().UTC().Add(2 * time.Hour).Format(time.RFC3339)
		pastCreated := time.Now().UTC().Add(-10 * time.Minute).Format(time.RFC3339)

		hc := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			switch {
			case strings.HasSuffix(r.URL.Path, "/ListMonitors"):
				return okJSON(`{"httpMonitors":[{"id":"101","name":"API","active":true},{"id":"102","name":"Web","active":true}],"totalSize":2}`), nil
			case strings.HasSuffix(r.URL.Path, "/GetMonitorStatus"):
				bodyBytes, _ := io.ReadAll(r.Body)
				if strings.Contains(string(bodyBytes), `"102"`) {
					return okJSON(`{"id":"102","regions":[{"region":"REGION_FLY_IAD","status":"MONITOR_STATUS_DEGRADED"}]}`), nil
				}
				return okJSON(`{"id":"101","regions":[{"region":"REGION_FLY_FRA","status":"MONITOR_STATUS_ACTIVE"}]}`), nil
			case strings.HasSuffix(r.URL.Path, "/ListIncidents"):
				return okJSON(`{"incidents":[{"id":"42","title":"US-East Latency","severity":"INCIDENT_SEVERITY_MAJOR","status":"INCIDENT_STATUS_OPEN","startedAt":"` + pastCreated + `"}],"totalSize":1}`), nil
			case strings.HasSuffix(r.URL.Path, "/ListStatusReports"):
				return okJSON(`{"statusReports":[{"id":"sr_1","title":"API Degradation","status":"STATUS_REPORT_STATUS_INVESTIGATING","updatedAt":"` + pastCreated + `"}],"totalSize":1}`), nil
			case strings.HasSuffix(r.URL.Path, "/ListMaintenances"):
				return okJSON(`{"maintenances":[{"id":"mt_1","title":"DB Upgrade","from":"` + futureFrom + `","to":"` + futureTo + `"}],"totalSize":1}`), nil
			case strings.HasSuffix(r.URL.Path, "/ListPrivateLocations"):
				return okJSON(`{"privateLocations":[{"id":"pl_1","name":"us-k8s","status":"PRIVATE_LOCATION_STATUS_ERROR","lastSeenAt":"` + pastCreated + `"}],"totalSize":1}`), nil
			default:
				return errJSON(http.StatusNotFound, `{}`), nil
			}
		})}

		snap, err := status.FetchSnapshot(context.Background(), hc, "tok")
		if err != nil {
			t.Fatalf("FetchSnapshot error: %v", err)
		}
		if snap.Overall != "issues" {
			t.Errorf("Overall = %q, want issues", snap.Overall)
		}
		var buf bytes.Buffer
		if err := status.RenderSnapshot(&buf, snap); err != nil {
			t.Fatal(err)
		}
		out := buf.String()
		for _, want := range []string{
			"Issues detected",
			"Monitors Needing Attention:", "Web", "degraded",
			"Active Incidents:", "US-East Latency",
			"Active Status Reports:", "API Degradation",
			"Maintenances:", "DB Upgrade",
			"Offline Private Locations:", "us-k8s",
		} {
			if !strings.Contains(out, want) {
				t.Errorf("expected %q in output:\n%s", want, out)
			}
		}
	})

	t.Run("partial API failure degrades gracefully with warnings", func(t *testing.T) {
		hc := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			if strings.HasSuffix(r.URL.Path, "/ListIncidents") {
				return errJSON(http.StatusInternalServerError, `{"code":"internal","message":"db timeout"}`), nil
			}
			switch {
			case strings.HasSuffix(r.URL.Path, "/ListMonitors"):
				return okJSON(`{"httpMonitors":[],"totalSize":0}`), nil
			case strings.HasSuffix(r.URL.Path, "/ListStatusReports"):
				return okJSON(`{"statusReports":[],"totalSize":0}`), nil
			case strings.HasSuffix(r.URL.Path, "/ListMaintenances"):
				return okJSON(`{"maintenances":[],"totalSize":0}`), nil
			case strings.HasSuffix(r.URL.Path, "/ListPrivateLocations"):
				return okJSON(`{"privateLocations":[],"totalSize":0}`), nil
			default:
				return errJSON(http.StatusNotFound, `{}`), nil
			}
		})}

		snap, err := status.FetchSnapshot(context.Background(), hc, "tok")
		if err != nil {
			t.Fatalf("expected graceful degradation, got error: %v", err)
		}
		if len(snap.Warnings) != 1 || !strings.Contains(snap.Warnings[0], "incidents") {
			t.Errorf("expected 1 warning about incidents, got %v", snap.Warnings)
		}
	})

	t.Run("JSON encoding preserves structure", func(t *testing.T) {
		output.SetJSONOutput(true)
		t.Cleanup(func() { output.SetJSONOutput(false) })

		b, err := json.Marshal(status.Snapshot{Overall: "operational"})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(b), `"overall":"operational"`) {
			t.Errorf("unexpected JSON: %s", b)
		}
	})
}
