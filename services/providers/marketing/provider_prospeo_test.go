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

const prospeoTestCredentials = `{"apiKey":"prospeo-secret"}`

func newProspeoTestExecutor(t *testing.T, handler http.HandlerFunc) *prospeoExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewProspeoExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestProspeoActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		method string
		path   string
		want   map[string]any
	}{
		{"prospeo.get_account_information", map[string]any{}, http.MethodGet, "/account-information", nil},
		{"prospeo.enrich_person", map[string]any{"email": "a@example.com", "firstName": "Ada"}, http.MethodPost, "/enrich-person", map[string]any{"email": "a@example.com", "first_name": "Ada"}},
		{"prospeo.enrich_company", map[string]any{"domain": "example.com"}, http.MethodPost, "/enrich-company", map[string]any{"company_website": "example.com"}},
		{"prospeo.search_people", map[string]any{"page": 2, "filters": map[string]any{"location": "US"}}, http.MethodPost, "/search-person", map[string]any{"page": float64(2), "filters": map[string]any{"location": "US"}}},
		{"prospeo.search_companies", map[string]any{"filters": map[string]any{"industry": "SaaS"}}, http.MethodPost, "/search-company", map[string]any{"filters": map[string]any{"industry": "SaaS"}}},
		{"prospeo.search_suggestions", map[string]any{"jobTitleSearch": "engineer"}, http.MethodPost, "/search-suggestions", map[string]any{"job_title_search": "engineer"}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			called := false
			executor := newProspeoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				called = true
				if r.Method != tc.method || r.URL.Path != tc.path || r.Header.Get("X-KEY") != "prospeo-secret" {
					t.Errorf("%s %s X-KEY=%q", r.Method, r.URL.Path, r.Header.Get("X-KEY"))
				}
				if tc.want != nil {
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("decode: %v", err)
					}
					for key, want := range tc.want {
						got := body[key]
						if key == "email" || key == "first_name" || key == "company_website" {
							nested, _ := body["data"].(map[string]any)
							got = nested[key]
						}
						if got != nil && want != nil {
							gotJSON, _ := json.Marshal(got)
							wantJSON, _ := json.Marshal(want)
							if string(gotJSON) != string(wantJSON) {
								t.Errorf("body[%s] = %s, want %s", key, gotJSON, wantJSON)
							}
						}
					}
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"email":"team@example.com","people":[],"companies":[]}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: prospeoTestCredentials,
			})
			if err != nil || !called || out == nil {
				t.Fatalf("Execute: out=%v err=%v called=%v", out, err, called)
			}
		})
	}
}

func TestProspeoValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newProspeoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"prospeo-secret rejected"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "prospeo.search_people", Input: map[string]any{"filters": "bad"}, Credentials: prospeoTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "prospeo.get_account_information", Credentials: `bad`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "prospeo.get_account_information", Credentials: prospeoTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "prospeo-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "prospeo.unknown", Credentials: prospeoTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
	limited := newProspeoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "prospeo.get_account_information", Credentials: prospeoTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
