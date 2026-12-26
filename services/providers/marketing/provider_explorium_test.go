package marketing

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const exploriumTestCredentials = `{"apiKey":"secret-explorium-key"}`

func newExploriumTestExecutor(t *testing.T, handler http.HandlerFunc) *exploriumExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewExploriumExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestExploriumActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		method string
		path   string
		query  url.Values
	}{
		{"explorium.autocomplete_businesses", map[string]any{"field": "country", "query": "unit"}, http.MethodGet, "/businesses/autocomplete", url.Values{"field": {"country"}, "query": {"unit"}}},
		{"explorium.enrich_firmographics", map[string]any{"business_ids": []any{"b1"}}, http.MethodPost, "/businesses/firmographics/bulk_enrich", nil},
		{"explorium.enrich_technographics", map[string]any{"business_ids": []any{"b1"}}, http.MethodPost, "/businesses/technographics/bulk_enrich", nil},
		{"explorium.match_businesses", map[string]any{"businesses_to_match": []any{map[string]any{"name": "Acme"}}}, http.MethodPost, "/businesses/match", nil},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var gotMethod, gotPath, gotKey string
			var gotQuery url.Values
			var gotBody map[string]any
			executor := newExploriumTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				gotMethod, gotPath, gotKey, gotQuery = r.Method, r.URL.Path, r.Header.Get("api_key"), r.URL.Query()
				if r.ContentLength != 0 {
					_ = json.NewDecoder(r.Body).Decode(&gotBody)
				}
				if tc.method == http.MethodGet {
					_, _ = io.WriteString(w, `[{"name":"United States"}]`)
				} else {
					_, _ = io.WriteString(w, `{"results":[]}`)
				}
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: exploriumTestCredentials,
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if gotMethod != tc.method || gotPath != tc.path || gotKey != "secret-explorium-key" {
				t.Errorf("request = %s %s key=%q, want %s %s", gotMethod, gotPath, gotKey, tc.method, tc.path)
			}
			for key, want := range tc.query {
				if gotQuery.Get(key) != want[0] {
					t.Errorf("query[%s] = %v, want %v", key, gotQuery[key], want)
				}
			}
			if tc.method == http.MethodPost && len(gotBody) == 0 {
				t.Errorf("body = %#v", gotBody)
			}
			if out == nil {
				t.Fatal("nil output")
			}
		})
	}
}

func TestExploriumValidationCredentialErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	executor := newExploriumTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "explorium.autocomplete_businesses", Input: map[string]any{}, Credentials: exploriumTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "explorium.enrich_firmographics", Input: map[string]any{}, Credentials: exploriumTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "explorium.match_businesses", Input: map[string]any{}, Credentials: exploriumTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "explorium.autocomplete_businesses", Input: map[string]any{"field": "country"}, Credentials: `{}`,
	})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "explorium.unknown", Credentials: exploriumTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	bad := newExploriumTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"detail":"rate limit for secret-explorium-key"}`)
	})
	_, err = bad.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "explorium.autocomplete_businesses", Input: map[string]any{"field": "country"}, Credentials: exploriumTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
	if strings.Contains(err.Error(), "secret-explorium-key") {
		t.Fatalf("secret leaked in error: %v", err)
	}
}
