package devtools

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const plasmicTestCredentials = `{"apiKey":"plasmic-secret","cmsId":"cms1"}`

func newPlasmicTestExecutor(t *testing.T, handler http.HandlerFunc) *plasmicExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPlasmicExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestPlasmicActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action   string
		wantPath string
		response string
	}{
		{"plasmic.list_items", "/api/v1/cms/databases/cms1/tables/articles/query", `{"items":[{"id":"i1"}]}`},
		{"plasmic.count_items", "/api/v1/cms/databases/cms1/tables/articles/count", `{"count":3}`},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newPlasmicTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != tc.wantPath || r.Header.Get("x-plasmic-api-cms-tokens") != "cms1:plasmic-secret" {
					t.Errorf("request = %s %s token=%q", r.Method, r.URL.Path, r.Header.Get("x-plasmic-api-cms-tokens"))
				}
				if r.URL.Query().Get("draft") != "1" || r.URL.Query().Get("locale") != "en" {
					t.Errorf("query = %q", r.URL.RawQuery)
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: plasmicTestCredentials,
				Input: map[string]any{"modelId": "articles", "draft": true, "locale": "en", "query": map[string]any{"status": "published"}},
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if _, ok := out.(map[string]any); !ok {
				t.Fatalf("out = %v", out)
			}
		})
	}
}

func TestPlasmicErrors(t *testing.T) {
	t.Parallel()
	executor := newPlasmicTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"bad plasmic-secret"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "plasmic.list_items", Credentials: plasmicTestCredentials, Input: map[string]any{"modelId": "articles"},
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "plasmic-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "plasmic.list_items"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "plasmic.list_items", Credentials: plasmicTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "plasmic.unknown", Credentials: plasmicTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
