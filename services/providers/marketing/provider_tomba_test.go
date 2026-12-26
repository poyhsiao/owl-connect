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

const tombaTestCredentials = `{"apiKey":"tomba-key","apiSecret":"tomba-secret"}`

func newTombaTestExecutor(t *testing.T, handler http.HandlerFunc) *tombaExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewTombaExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestTombaActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action    string
		input     map[string]any
		method    string
		wantPath  string
		wantQuery map[string]string
	}{
		{action: "tomba.get_account", method: http.MethodGet, wantPath: "/me"},
		{action: "tomba.domain_search", input: map[string]any{"domain": "example.com", "limit": 10}, method: http.MethodGet, wantPath: "/domain-search", wantQuery: map[string]string{"domain": "example.com", "limit": "10"}},
		{action: "tomba.email_finder", input: map[string]any{"domain": "example.com", "firstName": "Jane", "lastName": "Doe"}, method: http.MethodGet, wantPath: "/email-finder", wantQuery: map[string]string{"domain": "example.com", "first_name": "Jane", "last_name": "Doe"}},
		{action: "tomba.email_verifier", input: map[string]any{"email": "a@example.com"}, method: http.MethodGet, wantPath: "/email-verifier", wantQuery: map[string]string{"email": "a@example.com"}},
		{action: "tomba.email_sources", input: map[string]any{"email": "a@example.com"}, method: http.MethodGet, wantPath: "/email-sources", wantQuery: map[string]string{"email": "a@example.com"}},
		{action: "tomba.email_count", input: map[string]any{"domain": "example.com"}, method: http.MethodGet, wantPath: "/email-count", wantQuery: map[string]string{"domain": "example.com"}},
		{action: "tomba.technology", input: map[string]any{"domain": "example.com"}, method: http.MethodGet, wantPath: "/technology", wantQuery: map[string]string{"domain": "example.com"}},
		{action: "tomba.linkedin", input: map[string]any{"url": "https://linkedin.com/in/jane"}, method: http.MethodGet, wantPath: "/linkedin", wantQuery: map[string]string{"url": "https://linkedin.com/in/jane"}},
		{action: "tomba.enrich", input: map[string]any{"email": "a@example.com"}, method: http.MethodGet, wantPath: "/enrich", wantQuery: map[string]string{"email": "a@example.com"}},
		{action: "tomba.search_companies", input: map[string]any{"query": "acme", "page": 2}, method: http.MethodPost, wantPath: "/reveal/search"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newTombaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, tc.method, tc.wantPath)
				}
				if got := r.Header.Get("x-tomba-key"); got != "tomba-key" {
					t.Errorf("x-tomba-key = %q", got)
				}
				if got := r.Header.Get("x-tomba-secret"); got != "tomba-secret" {
					t.Errorf("x-tomba-secret = %q", got)
				}
				for key, want := range tc.wantQuery {
					if got := r.URL.Query().Get(key); got != want {
						t.Errorf("query %s = %q, want %q", key, got, want)
					}
				}
				if tc.action == "tomba.search_companies" {
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("body decode: %v", err)
					}
					if body["query"] != "acme" || body["page"] != float64(2) {
						t.Errorf("body = %v", body)
					}
				}
				_, _ = w.Write([]byte(`{"data":{"email":"owner@example.com","user_id":42,"pricing":{"name":"Pro"}}}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: tombaTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			record, ok := out.(map[string]any)
			if !ok {
				t.Fatalf("output = %T, want object", out)
			}
			if tc.action == "tomba.get_account" {
				if record["email"] != "owner@example.com" || record["userId"] != 42 || record["planName"] != "Pro" {
					t.Errorf("normalized account = %v", record)
				}
			} else if _, ok := record["raw"]; !ok {
				t.Errorf("output missing raw: %v", record)
			}
		})
	}
}

func TestTombaValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newTombaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"tomba-key / tomba-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tomba.get_account", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tomba.get_account", Credentials: `{"apiKey":"tomba-key"}`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tomba.email_verifier", Credentials: tombaTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tomba.search_companies", Credentials: tombaTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tomba.get_account", Credentials: tombaTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "tomba-key") || strings.Contains(err.Error(), "tomba-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tomba.unknown", Credentials: tombaTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
