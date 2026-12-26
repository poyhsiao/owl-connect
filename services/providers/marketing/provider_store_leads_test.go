package marketing

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const storeLeadsTestCredentials = `{"apiKey":"leads-secret"}`

func newStoreLeadsTestExecutor(t *testing.T, handler http.HandlerFunc) *storeLeadsExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewStoreLeadsExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestStoreLeadsActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action    string
		input     map[string]any
		wantPath  string
		wantQuery string
		wantKey   string
	}{
		{action: "store_leads.get_domain", input: map[string]any{"domain": "example.com", "follow_redirects": true, "fields": "name"}, wantPath: "/domain/example.com", wantQuery: "fields=name&follow_redirects=true", wantKey: "domain"},
		{action: "store_leads.list_domains", input: map[string]any{"cursor": "c1", "page_size": 10}, wantPath: "/domain", wantQuery: "cursor=c1&page_size=10", wantKey: "domains"},
		{action: "store_leads.get_app", input: map[string]any{"app_id": "123"}, wantPath: "/app/123", wantKey: "app"},
		{action: "store_leads.list_apps", input: map[string]any{"page": 2, "platform": "shopify"}, wantPath: "/app", wantQuery: "f%3Ap=shopify&page=2", wantKey: "apps"},
		{action: "store_leads.get_technology", input: map[string]any{"technology": "React"}, wantPath: "/technology/React", wantKey: "technology"},
		{action: "store_leads.list_technologies", input: map[string]any{"q": "react", "sort": "name"}, wantPath: "/technology", wantQuery: "q=react&sort=name", wantKey: "technologies"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newStoreLeadsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want GET %s", r.Method, r.URL.Path, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer leads-secret" {
					t.Errorf("authorization = %q", got)
				}
				if r.URL.RawQuery != tc.wantQuery {
					t.Errorf("query = %q, want %q", r.URL.RawQuery, tc.wantQuery)
				}
				var value any = map[string]any{"id": "1"}
				if strings.HasSuffix(tc.wantKey, "s") {
					value = []any{map[string]any{"id": "1"}}
				}
				_ = json.NewEncoder(w).Encode(map[string]any{tc.wantKey: value, "next_cursor": "n1"})
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: storeLeadsTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			record, ok := out.(map[string]any)
			if !ok {
				t.Fatalf("output = %T, want object", out)
			}
			if _, ok := record[tc.wantKey]; !ok {
				t.Fatalf("output missing %s: %v", tc.wantKey, record)
			}
		})
	}
}

func TestStoreLeadsValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newStoreLeadsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"leads-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "store_leads.list_domains", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "store_leads.get_domain", Credentials: storeLeadsTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "store_leads.get_app", Credentials: storeLeadsTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "store_leads.list_domains", Credentials: storeLeadsTestCredentials})
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "leads-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "store_leads.unknown", Credentials: storeLeadsTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newStoreLeadsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "store_leads.list_domains", Credentials: storeLeadsTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
