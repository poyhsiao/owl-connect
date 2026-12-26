package devtools

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const speedtestTrackerTestCredentials = `{"apiKey":"speedtest-secret","baseUrl":"https://speedtest.example.com"}`

func newSpeedtestTrackerTestExecutor(t *testing.T, handler http.HandlerFunc) *speedtestTrackerExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSpeedtestTrackerExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestSpeedtestTrackerActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action, method, path string
		input                map[string]any
		response             string
	}{
		{"speedtest_tracker.check_health", http.MethodGet, "/api/healthcheck", nil, `{"message":"healthy"}`},
		{"speedtest_tracker.get_latest_result", http.MethodGet, "/api/v1/results/latest?filter%5Bping%5D=%3C%3D20", map[string]any{"ping": "<=20"}, `{"data":{"id":7,"ping":12}}`},
		{"speedtest_tracker.get_result", http.MethodGet, "/api/v1/results/7", map[string]any{"id": 7}, `{"data":{"id":7}}`},
		{"speedtest_tracker.get_stats", http.MethodGet, "/api/v1/stats", nil, `{"data":{"total_results":3}}`},
		{"speedtest_tracker.list_results", http.MethodGet, "/api/v1/results?page%5Bnumber%5D=2", map[string]any{"page": 2}, `{"data":[{"id":7}],"meta":{"current_page":2,"last_page":2,"per_page":10,"total":12}}`},
		{"speedtest_tracker.list_servers", http.MethodGet, "/api/v1/ookla/list-servers", nil, `{"data":[{"id":"123"}]}`},
		{"speedtest_tracker.run_speedtest", http.MethodPost, "/api/v1/speedtests/run?server_id=5", map[string]any{"serverId": 5}, `{"data":{"id":8},"message":"queued"}`},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newSpeedtestTrackerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.RequestURI() != tc.path {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.RequestURI(), tc.method, tc.path)
				}
				if r.Header.Get("authorization") != "Bearer speedtest-secret" {
					t.Errorf("authorization = %q", r.Header.Get("authorization"))
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: speedtestTrackerTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if out == nil {
				t.Fatalf("output = nil")
			}
		})
	}
}

func TestSpeedtestTrackerValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newSpeedtestTrackerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"Unauthenticated: speedtest-secret"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "speedtest_tracker.check_health", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "speedtest_tracker.list_results", Credentials: speedtestTrackerTestCredentials, Input: map[string]any{"ping": "abc"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "speedtest_tracker.check_health", Credentials: speedtestTrackerTestCredentials})
	if err == nil || strings.Contains(err.Error(), "speedtest-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("expected redacted upstream error, got %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "speedtest_tracker.unknown", Credentials: speedtestTrackerTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}

func TestSpeedtestTrackerNormalizeBaseURL(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ input, want string }{
		{"https://speedtest.example.com/api/v1/", "https://speedtest.example.com"},
		{"https://speedtest.example.com/proxy/api", "https://speedtest.example.com/proxy"},
	} {
		got, err := speedtestTrackerNormalizeBaseURL(tc.input)
		if err != nil || got != tc.want {
			t.Fatalf("normalize(%q) = %q, %v; want %q", tc.input, got, err, tc.want)
		}
	}
	if _, err := speedtestTrackerNormalizeBaseURL("http://speedtest.example.com"); err == nil {
		t.Fatal("expected http baseUrl rejection")
	}
}
