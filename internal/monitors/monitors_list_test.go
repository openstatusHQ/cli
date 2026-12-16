package monitors_test

import (
	"bytes"
	"context"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"testing"

	"buf.build/gen/go/openstatus/api/connectrpc/gosimple/openstatus/monitor/v1/monitorv1connect"

	output "github.com/openstatusHQ/cli/internal/cli"
	"github.com/openstatusHQ/cli/internal/monitors"
	"github.com/openstatusHQ/cli/internal/privatelocation"
)

// Not parallel: subtests redirect the process-wide os.Stdout.
func Test_listMonitors(t *testing.T) {
	t.Run("Successfully return", func(t *testing.T) {
		// Connect RPC response format with protobuf content
		// The response is a ListMonitorsResponse in JSON format with Connect headers
		body := `{"httpMonitors":[{"id":"1","name":"OpenStatus","url":"https://www.openstatus.dev","periodicity":"PERIODICITY_10M","active":true,"public":true}]}`
		r := io.NopCloser(bytes.NewReader([]byte(body)))

		interceptor := &interceptorHTTPClient{
			f: func(req *http.Request) (*http.Response, error) {
				return &http.Response{
					StatusCode: http.StatusOK,
					Body:       r,
					Header: http.Header{
						"Content-Type": []string{"application/json"},
					},
				}, nil
			},
		}

		var bf bytes.Buffer
		log.SetOutput(&bf)
		t.Cleanup(func() {
			log.SetOutput(os.Stdout)
		})
		err := monitors.ListMonitorsWithHTTPClient(context.Background(), interceptor.GetHTTPClient(), "test-token")
		if err != nil {
			t.Error(err)
			t.Errorf("Expected log output, got nothing")
		}
	})
	t.Run("No 200 throw error", func(t *testing.T) {
		body := `{"code":"internal","message":"internal error"}`
		r := io.NopCloser(bytes.NewReader([]byte(body)))

		interceptor := &interceptorHTTPClient{
			f: func(req *http.Request) (*http.Response, error) {
				return &http.Response{
					StatusCode: http.StatusInternalServerError,
					Body:       r,
					Header: http.Header{
						"Content-Type": []string{"application/json"},
					},
				}, nil
			},
		}

		var bf bytes.Buffer
		log.SetOutput(&bf)
		t.Cleanup(func() {
			log.SetOutput(os.Stdout)
		})
		err := monitors.ListMonitorsWithHTTPClient(context.Background(), interceptor.GetHTTPClient(), "1")
		if err == nil {
			t.Errorf("Expected error, got nothing")
		}
	})
	t.Run("Includes ICMP monitors", func(t *testing.T) {
		body := `{"icmpMonitors":[{"id":"9","name":"Gateway Ping","uri":"8.8.8.8","periodicity":"PERIODICITY_5M","active":true}]}`
		r := io.NopCloser(bytes.NewReader([]byte(body)))

		interceptor := &interceptorHTTPClient{
			f: func(req *http.Request) (*http.Response, error) {
				return &http.Response{
					StatusCode: http.StatusOK,
					Body:       r,
					Header: http.Header{
						"Content-Type": []string{"application/json"},
					},
				}, nil
			},
		}

		output.SetJSONOutput(true)
		t.Cleanup(func() { output.SetJSONOutput(false) })

		out := captureStdout(t, func() {
			if err := monitors.ListMonitorsWithHTTPClient(context.Background(), interceptor.GetHTTPClient(), "test-token"); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})

		if !strings.Contains(out, `"kind": "icmp"`) {
			t.Errorf("expected an icmp entry in JSON output, got:\n%s", out)
		}
		if !strings.Contains(out, `"url": "8.8.8.8"`) {
			t.Errorf("expected ICMP uri as url in JSON output, got:\n%s", out)
		}
	})
	t.Run("Includes heartbeat monitors without their ping URL", func(t *testing.T) {
		const secret = "secret-ping-token"
		body := `{"heartbeatMonitors":[
			{"id":"7","name":"Nightly backup","period":"86400","grace":"1800","active":true,"pingUrl":"https://ping.example.com/` + secret + `"},
			{"id":"8","name":"Paused job","period":"3600","grace":"60","active":false,"pingUrl":"https://ping.example.com/` + secret + `"}
		]}`
		newClient := func() *interceptorHTTPClient {
			return &interceptorHTTPClient{
				f: func(req *http.Request) (*http.Response, error) {
					return &http.Response{
						StatusCode: http.StatusOK,
						Body:       io.NopCloser(strings.NewReader(body)),
						Header:     http.Header{"Content-Type": []string{"application/json"}},
					}, nil
				},
			}
		}

		table := captureTable(t, func() {
			if err := monitors.ListMonitorsWithHTTPClient(context.Background(), newClient().GetHTTPClient(), "test-token"); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
		for _, want := range []string{"Nightly backup", "heartbeat", "—"} {
			if !strings.Contains(table, want) {
				t.Errorf("expected %q in table output, got:\n%s", want, table)
			}
		}
		if strings.Contains(table, "Paused job") {
			t.Errorf("inactive heartbeat monitor should be hidden by default, got:\n%s", table)
		}
		if strings.Contains(table, secret) {
			t.Errorf("ping URL leaked into table output:\n%s", table)
		}

		output.SetJSONOutput(true)
		t.Cleanup(func() { output.SetJSONOutput(false) })
		jsonOut := captureStdout(t, func() {
			if err := monitors.ListMonitorsWithHTTPClient(context.Background(), newClient().GetHTTPClient(), "test-token"); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
		if !strings.Contains(jsonOut, `"kind": "heartbeat"`) {
			t.Errorf("expected a heartbeat entry in JSON output, got:\n%s", jsonOut)
		}
		if strings.Contains(jsonOut, secret) {
			t.Errorf("ping URL leaked into JSON output:\n%s", jsonOut)
		}
	})

	t.Run("Filters by kind and search, and quiet prints IDs", func(t *testing.T) {
		body := `{
			"httpMonitors":[{"id":"1","name":"Checkout API","url":"https://api.example.com","active":true}],
			"tcpMonitors":[{"id":"2","name":"Primary DB","url":"db.example.com:5432","uri":"db.example.com:5432","active":true}],
			"dnsMonitors":[{"id":"3","name":"Apex DNS","uri":"example.com","active":true}]
		}`
		newClient := func() monitorv1connect.MonitorServiceClient {
			c := &interceptorHTTPClient{
				f: func(req *http.Request) (*http.Response, error) {
					return &http.Response{
						StatusCode: http.StatusOK,
						Body:       io.NopCloser(strings.NewReader(body)),
						Header:     http.Header{"Content-Type": []string{"application/json"}},
					}, nil
				},
			}
			return monitors.NewMonitorClientWithHTTPClient(c.GetHTTPClient(), "test-token")
		}

		tableOut := captureTable(t, func() {
			err := monitors.ListMonitorsWithOptions(context.Background(), newClient(), nil, monitors.ListOptions{
				Kinds:  []string{"http,tcp"},
				Search: "checkout",
			}, nil)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
		if !strings.Contains(tableOut, "Checkout API") || strings.Contains(tableOut, "Primary DB") || strings.Contains(tableOut, "Apex DNS") {
			t.Errorf("unexpected filtered output:\n%s", tableOut)
		}

		output.SetQuietMode(true)
		t.Cleanup(func() { output.SetQuietMode(false) })
		quietOut := captureStdout(t, func() {
			err := monitors.ListMonitorsWithOptions(context.Background(), newClient(), nil, monitors.ListOptions{}, nil)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
		if strings.TrimSpace(quietOut) != "1\n2\n3" {
			t.Errorf("quiet output = %q, want %q", quietOut, "1\n2\n3")
		}
	})

	t.Run("Empty JSON emits [] and empty kind flags error and quiet skips resolver", func(t *testing.T) {
		body := `{"httpMonitors":[{"id":"1","name":"API","url":"https://api.example.com","active":true,"privateLocationIds":["pl_1"]}]}`
		newClient := func(respBody string) monitorv1connect.MonitorServiceClient {
			c := &interceptorHTTPClient{
				f: func(req *http.Request) (*http.Response, error) {
					return &http.Response{
						StatusCode: http.StatusOK,
						Body:       io.NopCloser(strings.NewReader(respBody)),
						Header:     http.Header{"Content-Type": []string{"application/json"}},
					}, nil
				},
			}
			return monitors.NewMonitorClientWithHTTPClient(c.GetHTTPClient(), "test-token")
		}

		// Empty workspace in JSON mode should print "[]" rather than "null".
		output.SetJSONOutput(true)
		t.Cleanup(func() { output.SetJSONOutput(false) })
		emptyJSON := captureStdout(t, func() {
			if err := monitors.ListMonitorsWithOptions(context.Background(), newClient(`{}`), nil, monitors.ListOptions{}, nil); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
		output.SetJSONOutput(false)
		if strings.TrimSpace(emptyJSON) != "[]" {
			t.Errorf("empty JSON = %q, want []", emptyJSON)
		}

		// Empty/comma-only --kind should return a usage error.
		for _, kind := range []string{"", ","} {
			if err := monitors.ListMonitorsWithOptions(context.Background(), newClient(body), nil, monitors.ListOptions{Kinds: []string{kind}}, nil); err == nil {
				t.Errorf("expected usage error for --kind %q, got nil", kind)
			}
		}

		// Quiet mode should not invoke private location resolver.
		resolverCalled := false
		output.SetQuietMode(true)
		t.Cleanup(func() { output.SetQuietMode(false) })
		_ = captureStdout(t, func() {
			err := monitors.ListMonitorsWithOptions(context.Background(), newClient(body), func(ctx context.Context, ids []string) (map[string]privatelocation.Ref, error) {
				resolverCalled = true
				return nil, nil
			}, monitors.ListOptions{}, nil)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
		if resolverCalled {
			t.Errorf("expected private location resolver not to be called in quiet mode")
		}
	})
}

func captureStdout(t *testing.T, f func()) string {
	t.Helper()
	return captureFile(t, &os.Stdout, f)
}

func captureStderr(t *testing.T, f func()) string {
	t.Helper()
	return captureFile(t, &os.Stderr, f)
}

func captureFile(t *testing.T, target **os.File, f func()) string {
	t.Helper()

	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("failed to create pipe: %v", err)
	}
	original := *target
	*target = w
	t.Cleanup(func() { *target = original })

	f()

	if err := w.Close(); err != nil {
		t.Fatalf("failed to close pipe: %v", err)
	}
	*target = original

	var buf bytes.Buffer
	if _, err := io.Copy(&buf, r); err != nil {
		t.Fatalf("failed to read pipe: %v", err)
	}
	return buf.String()
}
