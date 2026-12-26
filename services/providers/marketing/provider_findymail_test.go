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

func findymailTestExecutor(t *testing.T, handler http.HandlerFunc) *findymailExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewFindymailExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func findymailExecute(executor *findymailExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestFindymailExecutorActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		method string
		path   string
		body   map[string]any
		out    string
		key    string
	}{
		{"findymail.get_credits", nil, http.MethodGet, "/api/credits", nil, `{"credits":100}`, "credits"},
		{"findymail.verify_email", map[string]any{"email": "a@example.com"}, http.MethodPost, "/api/verify", map[string]any{"email": "a@example.com"}, `{"valid":true}`, "verification"},
		{"findymail.search_by_name", map[string]any{"firstName": "Jane", "lastName": "Doe", "domain": "example.com"}, http.MethodPost, "/api/search/name", map[string]any{"name": "Jane Doe", "domain": "example.com"}, `{"contact":{"email":"jane@example.com"}}`, "contact"},
		{"findymail.search_domain", map[string]any{"domain": "example.com"}, http.MethodPost, "/api/search/domain", map[string]any{"domain": "example.com"}, `{"contacts":[{"email":"a@example.com"}]}`, "contacts"},
		{"findymail.search_employees", map[string]any{"companyName": "Example", "limit": 5}, http.MethodPost, "/api/search/employees", map[string]any{"company_name": "Example", "limit": float64(5)}, `{"employees":[{"name":"Jane"}]}`, "employees"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var method, path, auth string
			var body map[string]any
			executor := findymailTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				method, path, auth = r.Method, r.URL.Path, r.Header.Get("Authorization")
				if r.Body != nil && r.ContentLength != 0 {
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("decode body: %v", err)
					}
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tc.out))
			})

			out, err := findymailExecute(executor, tc.action, tc.input, `{"apiKey":"secret"}`)
			if err != nil {
				t.Fatalf("execute: %v", err)
			}
			if method != tc.method || path != tc.path || auth != "Bearer secret" {
				t.Fatalf("request = %s %s auth=%q", method, path, auth)
			}
			for key, want := range tc.body {
				if got, ok := body[key]; !ok || got != want {
					t.Fatalf("body %s = %#v, want %#v", key, got, want)
				}
			}
			if _, ok := out.(map[string]any)[tc.key]; !ok {
				t.Fatalf("output missing %s: %#v", tc.key, out)
			}
		})
	}
}

func TestFindymailExecutorInputValidation(t *testing.T) {
	t.Parallel()

	executor := findymailTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("upstream must not be called")
	})
	cases := []struct {
		action string
		input  map[string]any
		code   string
	}{
		{"findymail.unknown", nil, contract.ErrActionNotFound.Code},
		{"findymail.verify_email", nil, contract.ErrInvalidInput.Code},
		{"findymail.search_by_name", map[string]any{"domain": "example.com"}, contract.ErrInvalidInput.Code},
		{"findymail.search_by_name", map[string]any{"name": "Jane Doe"}, contract.ErrInvalidInput.Code},
		{"findymail.search_domain", nil, contract.ErrInvalidInput.Code},
		{"findymail.search_employees", nil, contract.ErrInvalidInput.Code},
	}
	for _, tc := range cases {
		_, err := findymailExecute(executor, tc.action, tc.input, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, tc.code)
	}
}

func TestFindymailExecutorCredentialAndUpstreamErrors(t *testing.T) {
	t.Parallel()

	executor := findymailTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"bad secret"}`))
	})
	for _, credentials := range []string{"", "not-json", `{"apiKey":" "}`} {
		_, err := findymailExecute(executor, "findymail.get_credits", nil, credentials)
		providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	}
	_, err := findymailExecute(executor, "findymail.get_credits", nil, `{"apiKey":"secret"}`)
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	rateLimited := findymailTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = findymailExecute(rateLimited, "findymail.get_credits", nil, `{"apiKey":"secret"}`)
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
