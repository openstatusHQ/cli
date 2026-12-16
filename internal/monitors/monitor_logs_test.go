package monitors_test

import (
	"bytes"
	"context"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/openstatusHQ/cli/internal/monitors"
)

func Test_listMonitorResponseLogs_Heartbeat(t *testing.T) {
	t.Parallel()

	const heartbeat = `{"monitor":{"heartbeat":{"id":"7","name":"Nightly backup","period":"86400","grace":"1800"}}}`
	const httpMonitor = `{"monitor":{"http":{"id":"7","name":"API","url":"https://example.com"}}}`

	respond := func(status int, body string) *http.Response {
		return &http.Response{
			StatusCode: status,
			Body:       io.NopCloser(strings.NewReader(body)),
			Header:     http.Header{"Content-Type": []string{"application/json"}},
		}
	}

	for _, tc := range []struct {
		name          string
		logsStatus    int
		logsBody      string
		getStatus     int
		getBody       string
		wantHeartbeat bool
		wantInError   string
	}{
		{
			name:          "type mismatch on a heartbeat is explained",
			logsStatus:    http.StatusBadRequest,
			logsBody:      `{"code":"invalid_argument","message":"Monitor type mismatch: expected http, got heartbeat"}`,
			getStatus:     http.StatusOK,
			getBody:       heartbeat,
			wantHeartbeat: true,
		},
		{
			name:          "plan rejection on a heartbeat is explained",
			logsStatus:    http.StatusForbidden,
			logsBody:      `{"code":"permission_denied","message":"Upgrade for response logs"}`,
			getStatus:     http.StatusOK,
			getBody:       heartbeat,
			wantHeartbeat: true,
		},
		{
			name:        "other monitor types keep the API error",
			logsStatus:  http.StatusForbidden,
			logsBody:    `{"code":"permission_denied","message":"Upgrade for response logs"}`,
			getStatus:   http.StatusOK,
			getBody:     httpMonitor,
			wantInError: "permission denied",
		},
		{
			name:        "failed lookup keeps the API error",
			logsStatus:  http.StatusBadRequest,
			logsBody:    `{"code":"invalid_argument","message":"limit out of range"}`,
			getStatus:   http.StatusInternalServerError,
			getBody:     `{"code":"internal","message":"boom"}`,
			wantInError: "limit out of range",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			interceptor := &interceptorHTTPClient{
				f: func(req *http.Request) (*http.Response, error) {
					if strings.HasSuffix(req.URL.Path, "GetMonitor") {
						return respond(tc.getStatus, tc.getBody), nil
					}
					return respond(tc.logsStatus, tc.logsBody), nil
				},
			}

			err := monitors.ListMonitorResponseLogsWithHTTPClient(context.Background(), interceptor.GetHTTPClient(), "test-token", "7", 0, 0, "", "")
			if err == nil {
				t.Fatal("expected an error")
			}
			if got := strings.Contains(err.Error(), "heartbeat monitor"); got != tc.wantHeartbeat {
				t.Errorf("heartbeat explanation = %t, want %t: %v", got, tc.wantHeartbeat, err)
			}
			if tc.wantHeartbeat && (!strings.Contains(err.Error(), "openstatus monitors pings 7") || strings.Contains(err.Error(), "dashboard")) {
				t.Errorf("expected the explanation to point to monitors pings: %v", err)
			}
			if !strings.Contains(err.Error(), tc.wantInError) {
				t.Errorf("expected %q in error: %v", tc.wantInError, err)
			}
		})
	}
}

func Test_listMonitorResponseLogs(t *testing.T) {
	t.Parallel()

	t.Run("Successfully returns logs", func(t *testing.T) {
		body := `{"logs":[{"id":"log-1","latency":123,"statusCode":200,"monitorId":"1","requestStatus":"HTTP_RESPONSE_LOG_REQUEST_STATUS_SUCCESS","region":"REGION_FLY_IAD","cronTimestamp":"1715000000000","trigger":"HTTP_RESPONSE_LOG_TRIGGER_CRON","timestamp":"1715000000000"}],"pagination":{"limit":25,"offset":0,"hasMore":false}}`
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
		err := monitors.ListMonitorResponseLogsWithHTTPClient(context.Background(), interceptor.GetHTTPClient(), "test-token", "1", 0, 0, "", "")
		if err != nil {
			t.Errorf("Expected no error, got %v", err)
		}
	})

	t.Run("Returns empty list", func(t *testing.T) {
		body := `{"logs":[],"pagination":{"limit":25,"offset":0,"hasMore":false}}`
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
		err := monitors.ListMonitorResponseLogsWithHTTPClient(context.Background(), interceptor.GetHTTPClient(), "test-token", "1", 0, 0, "", "")
		if err != nil {
			t.Errorf("Expected no error, got %v", err)
		}
	})

	t.Run("API error returns error", func(t *testing.T) {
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
		err := monitors.ListMonitorResponseLogsWithHTTPClient(context.Background(), interceptor.GetHTTPClient(), "test-token", "1", 0, 0, "", "")
		if err == nil {
			t.Error("Expected error, got nil")
		}
	})

	t.Run("Empty monitor ID returns error", func(t *testing.T) {
		interceptor := &interceptorHTTPClient{
			f: func(req *http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader([]byte(`{}`)))}, nil
			},
		}

		err := monitors.ListMonitorResponseLogsWithHTTPClient(context.Background(), interceptor.GetHTTPClient(), "test-token", "", 0, 0, "", "")
		if err == nil {
			t.Error("Expected error for empty monitor ID, got nil")
		}
	})
}

func Test_FollowMonitorResponseLogs(t *testing.T) {
	var calls atomic.Int32
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	interceptor := &interceptorHTTPClient{
		f: func(req *http.Request) (*http.Response, error) {
			n := calls.Add(1)
			body := `{"logs":[{"id":"log-2","latency":40,"statusCode":200,"monitorId":"1","requestStatus":"HTTP_RESPONSE_LOG_REQUEST_STATUS_SUCCESS","region":"REGION_FLY_FRA","timestamp":"1715000010000"},{"id":"log-1","latency":50,"statusCode":200,"monitorId":"1","requestStatus":"HTTP_RESPONSE_LOG_REQUEST_STATUS_SUCCESS","region":"REGION_FLY_IAD","timestamp":"1715000000000"}]}`
			if n >= 2 {
				body = `{"logs":[{"id":"log-3","latency":25,"statusCode":200,"monitorId":"1","requestStatus":"HTTP_RESPONSE_LOG_REQUEST_STATUS_SUCCESS","region":"REGION_FLY_SIN","timestamp":"1715000020000"},{"id":"log-2","latency":40,"statusCode":200,"monitorId":"1","requestStatus":"HTTP_RESPONSE_LOG_REQUEST_STATUS_SUCCESS","region":"REGION_FLY_FRA","timestamp":"1715000010000"},{"id":"log-1","latency":50,"statusCode":200,"monitorId":"1","requestStatus":"HTTP_RESPONSE_LOG_REQUEST_STATUS_SUCCESS","region":"REGION_FLY_IAD","timestamp":"1715000000000"}]}`
			}
			if n >= 3 {
				cancel()
			}
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(body)),
				Header:     http.Header{"Content-Type": []string{"application/json"}},
			}, nil
		},
	}

	client := monitors.NewMonitorClientWithHTTPClient(interceptor.GetHTTPClient(), "test-token")
	var out bytes.Buffer
	err := monitors.FollowMonitorResponseLogs(ctx, client, "1", 25, "", 10*time.Millisecond, &out)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	got := out.String()
	if strings.Count(got, "log-1") != 1 || strings.Count(got, "log-2") != 1 || strings.Count(got, "log-3") != 1 {
		t.Errorf("expected each log ID exactly once, got:\n%s", got)
	}

	t.Run("empty first poll prints table header on first non-empty batch", func(t *testing.T) {
		var calls2 atomic.Int32
		ctx2, cancel2 := context.WithCancel(context.Background())
		defer cancel2()

		c := &interceptorHTTPClient{
			f: func(req *http.Request) (*http.Response, error) {
				n := calls2.Add(1)
				body := `{"logs":[]}`
				if n >= 2 {
					body = `{"logs":[{"id":"log-9","latency":12,"statusCode":200,"monitorId":"1","requestStatus":"HTTP_RESPONSE_LOG_REQUEST_STATUS_SUCCESS","region":"REGION_FLY_FRA","timestamp":"1715000030000"}]}`
				}
				if n >= 3 {
					cancel2()
				}
				return &http.Response{
					StatusCode: http.StatusOK,
					Body:       io.NopCloser(strings.NewReader(body)),
					Header:     http.Header{"Content-Type": []string{"application/json"}},
				}, nil
			},
		}
		client2 := monitors.NewMonitorClientWithHTTPClient(c.GetHTTPClient(), "test-token")
		var buf bytes.Buffer
		if err := monitors.FollowMonitorResponseLogs(ctx2, client2, "1", 25, "", 10*time.Millisecond, &buf); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		outStr := buf.String()
		if !strings.Contains(outStr, "Waiting for response logs...") || !strings.Contains(outStr, "ID") || !strings.Contains(outStr, "log-9") {
			t.Errorf("expected waiting message, table header, and log-9, got:\n%s", outStr)
		}
	})
}
