package devtools

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const statuscakeTestCredentials = `{"apiKey":"statuscake-secret"}`

func newStatuscakeTestExecutor(t *testing.T, handler http.HandlerFunc) *statuscakeExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewStatuscakeExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestStatuscakeActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action, method, path, body string
		input                      map[string]any
	}{
		{"statuscake.list_uptime_tests", http.MethodGet, "/uptime?limit=5", "", map[string]any{"limit": 5}},
		{"statuscake.get_uptime_test", http.MethodGet, "/uptime/7", "", map[string]any{"test_id": "7"}},
		{"statuscake.create_uptime_test", http.MethodPost, "/uptime", "name=Site", map[string]any{"name": "Site"}},
		{"statuscake.update_uptime_test", http.MethodPut, "/uptime/7", "name=Renamed", map[string]any{"test_id": "7", "name": "Renamed"}},
		{"statuscake.delete_uptime_test", http.MethodDelete, "/uptime/7", "", map[string]any{"test_id": "7"}},
		{"statuscake.list_uptime_test_history", http.MethodGet, "/uptime/7/history?before=10", "", map[string]any{"test_id": "7", "before": 10}},
		{"statuscake.list_uptime_test_periods", http.MethodGet, "/uptime/7/periods", "", map[string]any{"test_id": "7"}},
		{"statuscake.list_uptime_test_alerts", http.MethodGet, "/uptime/7/alerts", "", map[string]any{"test_id": "7"}},
		{"statuscake.list_uptime_locations", http.MethodGet, "/uptime-locations", "", nil},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newStatuscakeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.RequestURI() != tc.path {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.RequestURI(), tc.method, tc.path)
				}
				if r.Header.Get("authorization") != "Bearer statuscake-secret" {
					t.Errorf("authorization = %q", r.Header.Get("authorization"))
				}
				if tc.body != "" {
					body := make([]byte, r.ContentLength)
					_, _ = r.Body.Read(body)
					if !strings.Contains(string(body), tc.body) {
						t.Errorf("body = %q, want %q", body, tc.body)
					}
				}
				data := `[{"id":7}]`
				if strings.HasPrefix(tc.action, "statuscake.get_uptime_test") || tc.action == "statuscake.create_uptime_test" || tc.action == "statuscake.update_uptime_test" {
					data = `{"id":7}`
				}
				_, _ = w.Write([]byte(`{"data":` + data + `,"metadata":{"total_count":1},"links":{}}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: statuscakeTestCredentials, Input: tc.input,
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

func TestStatuscakeValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newStatuscakeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"statuscake-secret rejected"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "statuscake.list_uptime_tests", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "statuscake.get_uptime_test", Credentials: statuscakeTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "statuscake.list_uptime_tests", Credentials: statuscakeTestCredentials})
	if err == nil || strings.Contains(err.Error(), "statuscake-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("expected redacted upstream error, got %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "statuscake.unknown", Credentials: statuscakeTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
