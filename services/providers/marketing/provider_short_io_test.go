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

const shortIOTestCredentials = `{"apiKey":"shortio-secret"}`

func newShortIOTestExecutor(t *testing.T, handler http.HandlerFunc) *shortIOExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewShortIOExecutor()
	executor.client, executor.baseURL, executor.statisticsBaseURL = server.Client(), server.URL, server.URL
	return executor
}

func TestShortIOActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		response   string
	}{
		{"short_io.list_domains", nil, http.MethodGet, "/api/domains", `{"domains":[{"id":1,"hostname":"s.id"}]}`},
		{"short_io.get_domain", map[string]any{"domainId": 1}, http.MethodGet, "/domains/1", `{"id":1}`},
		{"short_io.list_links", map[string]any{"domainId": 1, "limit": 5}, http.MethodGet, "/api/links", `{"links":[]}`},
		{"short_io.get_link", map[string]any{"linkId": "abc"}, http.MethodGet, "/links/abc", `{"id":"abc"}`},
		{"short_io.create_link", map[string]any{"domain": "s.id", "originalURL": "https://example.com"}, http.MethodPost, "/links", `{"shortURL":"https://s.id/abc"}`},
		{"short_io.update_link", map[string]any{"linkId": "abc", "title": "New", "redirectType": 301}, http.MethodPost, "/links/abc", `{"id":"abc"}`},
		{"short_io.delete_link", map[string]any{"linkId": "abc"}, http.MethodDelete, "/links/abc", `{"deleted":true}`},
		{"short_io.get_link_statistics", map[string]any{"linkId": "abc", "period": "7d"}, http.MethodGet, "/statistics/link/abc", `{"clicks":3}`},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newShortIOTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.wantMethod || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, tc.wantMethod, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "shortio-secret" {
					t.Errorf("authorization = %q", got)
				}
				if tc.action == "short_io.list_links" && r.URL.Query().Get("domain_id") != "1" {
					t.Errorf("query = %v", r.URL.Query())
				}
				if tc.action == "short_io.update_link" {
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("decode body: %v", err)
					}
					if body["title"] != "New" || body["redirectType"] != float64(301) {
						t.Errorf("body = %v", body)
					}
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: shortIOTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if _, ok := out.(map[string]any); !ok {
				t.Fatalf("output = %T, want object", out)
			}
		})
	}
}

func TestShortIOValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newShortIOTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"shortio-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "short_io.list_domains", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "short_io.get_domain", Credentials: shortIOTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "short_io.create_link", Credentials: shortIOTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "short_io.update_link", Credentials: shortIOTestCredentials, Input: map[string]any{"linkId": "abc"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "short_io.get_link_statistics", Credentials: shortIOTestCredentials, Input: map[string]any{"linkId": "abc", "period": "custom"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "short_io.list_domains", Credentials: shortIOTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "shortio-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "short_io.unknown", Credentials: shortIOTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newShortIOTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "short_io.list_domains", Credentials: shortIOTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
