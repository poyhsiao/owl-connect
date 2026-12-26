package marketing

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const discolikeTestCredentials = `{"apiKey":"dlk-secret"}`

func newDiscolikeTestExecutor(t *testing.T, handler http.HandlerFunc) *discolikeExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &discolikeExecutor{client: server.Client(), baseURL: server.URL + "/v1"}
}

func TestDiscolikeActions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		action   string
		path     string
		input    map[string]any
		wantKey  string
		response string
	}{
		{"discolike.discover_companies", "/discover", map[string]any{"countries": []any{"US"}}, "results", `[{"domain":"a.com"}]`},
		{"discolike.count_matching_domains", "/count", map[string]any{"employeeRange": "10-50"}, "count", `{"count":42}`},
		{"discolike.get_business_profile", "/bizdata", map[string]any{"domain": "a.com"}, "company", `{"domain":"a.com"}`},
		{"discolike.get_digital_footprint_score", "/score", map[string]any{"domain": "a.com"}, "score", `{"score":80}`},
		{"discolike.get_growth_metrics", "/growth", map[string]any{"domain": "a.com"}, "growth", `{"growth":1.2}`},
		{"discolike.get_certificate_metrics", "/metrics", map[string]any{"domain": "a.com"}, "metrics", `{"ssl":true}`},
		{"discolike.get_usage", "/usage", map[string]any{}, "usage", `{"account_status":"active"}`},
	}
	for _, test := range tests {
		t.Run(test.action, func(t *testing.T) {
			t.Parallel()

			executor := newDiscolikeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || strings.TrimPrefix(r.URL.Path, "/v1") != test.path {
					t.Errorf("request = %s %s, want GET %s", r.Method, r.URL.Path, test.path)
				}
				if got := r.Header.Get("X-API-Key"); got != "dlk-secret" {
					t.Errorf("X-API-Key = %q", got)
				}
				_, _ = io.WriteString(w, test.response)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: test.action, Credentials: discolikeTestCredentials, Input: test.input,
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

func TestDiscolikeValidationCredentialAndUpstreamErrors(t *testing.T) {
	t.Parallel()

	executor := newDiscolikeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"detail":"denied dlk-secret"}`)
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "discolike.get_usage", Credentials: discolikeTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "dlk-secret") {
		t.Errorf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "discolike.get_business_profile", Credentials: discolikeTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "discolike.get_usage", Credentials: `{"apiKey":""}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
}
