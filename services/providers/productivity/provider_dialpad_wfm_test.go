package productivity

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const dialpadWfmTestCredentials = `{"apiKey":"wfm-secret"}`

func newDialpadWfmTestExecutor(t *testing.T, handler http.HandlerFunc) *dialpadWfmExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &dialpadWfmExecutor{client: server.Client(), baseURL: server.URL + "/api/v1"}
}

func TestDialpadWfmActions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		action   string
		path     string
		wantKey  string
		response string
	}{
		{"dialpad_wfm.get_schedule", "/schedule", "data", `{"data":[{"id":1}],"links":{"self":"s","next":null}}`},
		{"dialpad_wfm.list_agent_metrics", "/metrics/agent", "items", `{"items":[{"agent":"a"}],"cursor":null}`},
		{"dialpad_wfm.list_activity_metrics", "/metrics/activity", "items", `{"items":[{"activity":"a"}],"cursor":null}`},
	}
	for _, test := range tests {
		t.Run(test.action, func(t *testing.T) {
			t.Parallel()

			executor := newDialpadWfmTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if got := strings.TrimPrefix(r.URL.Path, "/api/v1"); r.Method != http.MethodGet || got != test.path {
					t.Errorf("request = %s %s, want GET %s", r.Method, got, test.path)
				}
				if r.URL.Query().Get("start") != "2026-01-01" || r.URL.Query().Get("end") != "2026-01-02" {
					t.Errorf("query = %q", r.URL.RawQuery)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer wfm-secret" {
					t.Errorf("Authorization = %q", got)
				}
				_, _ = io.WriteString(w, test.response)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: test.action, Credentials: dialpadWfmTestCredentials,
				Input: map[string]any{"start": "2026-01-01", "end": "2026-01-02"},
			})
			if err != nil {
				t.Fatalf("%s: %v", test.action, err)
			}
			if _, ok := out.(map[string]any)[test.wantKey]; !ok {
				t.Errorf("output = %#v, want key %q", out, test.wantKey)
			}
		})
	}
}

func TestDialpadWfmValidationCredentialAndUpstreamErrors(t *testing.T) {
	t.Parallel()

	executor := newDialpadWfmTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"errors":[{"detail":"slow down wfm-secret"}]}`)
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "dialpad_wfm.get_schedule", Credentials: dialpadWfmTestCredentials,
		Input: map[string]any{"start": "2026-01-01", "end": "2026-01-02"},
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
	if strings.Contains(err.Error(), "wfm-secret") {
		t.Errorf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "dialpad_wfm.get_schedule", Credentials: dialpadWfmTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "dialpad_wfm.get_schedule", Credentials: `{}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
}
