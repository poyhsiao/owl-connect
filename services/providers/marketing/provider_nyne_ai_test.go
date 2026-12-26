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

const nyneAiTestCredentials = `{"apiKey":"nyne-key","apiSecret":"nyne-secret"}`

func newNyneAiTestExecutor(t *testing.T, handler http.HandlerFunc) *nyneAIExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewNyneAIExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestNyneAIActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		method string
		path   string
		query  string
		body   map[string]any
	}{
		{"nyne_ai.get_usage", map[string]any{"month": 3, "year": 2026}, http.MethodGet, "/usage", "month=3&year=2026", nil},
		{"nyne_ai.get_person_search", map[string]any{"requestId": "r1"}, http.MethodGet, "/person/search", "request_id=r1", nil},
		{"nyne_ai.get_company_search", map[string]any{"requestId": "r1"}, http.MethodGet, "/company/search", "request_id=r1", nil},
		{"nyne_ai.get_person_enrichment", map[string]any{"requestId": "r1"}, http.MethodGet, "/person/enrichment", "request_id=r1", nil},
		{"nyne_ai.get_company_enrichment", map[string]any{"requestId": "r1"}, http.MethodGet, "/company/enrichment", "request_id=r1", nil},
		{"nyne_ai.submit_company_search", map[string]any{"query": "acme", "limit": 10}, http.MethodPost, "/company/search", "", map[string]any{"query": "acme", "limit": float64(10)}},
		{"nyne_ai.submit_company_enrichment", map[string]any{"domain": "acme.com"}, http.MethodPost, "/company/enrichment", "", map[string]any{"domain": "acme.com"}},
		{"nyne_ai.submit_person_search", map[string]any{"query": "ada", "showEmails": true}, http.MethodPost, "/person/search", "", map[string]any{"query": "ada", "show_emails": true}},
		{"nyne_ai.submit_person_enrichment", map[string]any{"email": "ada@acme.com"}, http.MethodPost, "/person/enrichment", "", map[string]any{"email": "ada@acme.com"}},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			called := false
			executor := newNyneAiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				called = true
				if r.Method != tc.method || r.URL.Path != tc.path || r.URL.RawQuery != tc.query {
					t.Errorf("got %s %s?%s, want %s %s?%s", r.Method, r.URL.Path, r.URL.RawQuery, tc.method, tc.path, tc.query)
				}
				if r.Header.Get("X-API-Key") != "nyne-key" || r.Header.Get("X-API-Secret") != "nyne-secret" {
					t.Errorf("missing api key/secret headers")
				}
				if tc.body != nil {
					var got map[string]any
					if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
						t.Fatalf("decode body: %v", err)
					}
					want, _ := json.Marshal(tc.body)
					have, _ := json.Marshal(got)
					if string(have) != string(want) {
						t.Errorf("body = %s, want %s", have, want)
					}
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"request_id":"r1","status":"completed","completed":true,"month":3,"year":2026,"period":"2026-03","limits":{"available_credits":50},"results":[{"id":"p1"}]}`))
			})
			result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    tc.action,
				Credentials: nyneAiTestCredentials,
				Input:       tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if !called {
				t.Fatal("upstream was not called")
			}
			body := result.(map[string]any)
			if tc.action == "nyne_ai.get_usage" {
				if body["period"] != "2026-03" {
					t.Fatalf("usage = %#v", body)
				}
			} else if body["requestId"] != "r1" {
				t.Fatalf("result = %#v", body)
			}
		})
	}
}

func TestNyneAIValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newNyneAiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"error":{"message":"nyne-secret rejected"}}`))
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"nyne_ai.get_usage", map[string]any{"month": 13}},
		{"nyne_ai.get_usage", map[string]any{"year": 2019}},
		{"nyne_ai.get_person_search", nil},
		{"nyne_ai.submit_person_search", nil},
		{"nyne_ai.submit_person_enrichment", nil},
		{"nyne_ai.submit_company_enrichment", nil},
		{"nyne_ai.submit_company_search", nil},
		{"nyne_ai.submit_person_enrichment", map[string]any{"email": "a@b.com", "callbackUrl": "http://127.0.0.1/hook"}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    tc.action,
			Credentials: nyneAiTestCredentials,
			Input:       tc.input,
		})
		providertest.RequireRuntimeStatus(t, err, contract.ErrInvalidInput.Code, http.StatusUnprocessableEntity)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "nyne_ai.unknown",
		Credentials: nyneAiTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, contract.ErrActionNotFound.Code, http.StatusNotFound)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "nyne_ai.get_usage",
		Credentials: `{"apiKey":"nyne-key"}`,
	})
	providertest.RequireRuntimeStatus(t, err, contract.ErrCredentialInvalid.Code, http.StatusUnprocessableEntity)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "nyne_ai.get_usage",
		Credentials: nyneAiTestCredentials,
	})
	if err == nil || strings.Contains(err.Error(), "nyne-secret") || strings.Contains(err.Error(), "nyne-key") {
		t.Fatalf("expected redacted upstream error, got %v", err)
	}
	providertest.AssertRuntimeCode(t, err, "provider_error")
}
