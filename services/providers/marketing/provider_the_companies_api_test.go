package marketing

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const theCompaniesAPITestCredentials = `{"apiKey":"secret"}`

func newTheCompaniesAPITestExecutor(t *testing.T, handler http.HandlerFunc) *TheCompaniesAPIExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &TheCompaniesAPIExecutor{Client: server.Client(), BaseURL: server.URL}
}

func TestTheCompaniesAPIActions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		action string
		input  map[string]any
		method string
		path   string
		query  map[string]string
		body   map[string]any
	}{
		{
			name:   "get company",
			action: "the_companies_api.get_company",
			input:  map[string]any{"domain": "example.com", "refresh": true},
			method: http.MethodGet,
			path:   "/v2/companies/example.com",
			query:  map[string]string{"refresh": "true"},
		},
		{
			name:   "get company by email",
			action: "the_companies_api.get_company_by_email",
			input:  map[string]any{"email": "person@example.com", "simplified": true},
			method: http.MethodGet,
			path:   "/v2/companies/by-email",
			query:  map[string]string{"email": "person@example.com", "simplified": "true"},
		},
		{
			name:   "get company by social",
			action: "the_companies_api.get_company_by_social",
			input:  map[string]any{"linkedin": "https://linkedin.com/company/example"},
			method: http.MethodGet,
			path:   "/v2/companies/by-social",
			query:  map[string]string{"linkedin": "https://linkedin.com/company/example"},
		},
		{
			name:   "search companies",
			action: "the_companies_api.search_companies",
			input:  map[string]any{"search": "acme", "size": 10},
			method: http.MethodPost,
			path:   "/v2/companies",
			body:   map[string]any{"search": "acme", "size": float64(10)},
		},
		{
			name:   "count companies",
			action: "the_companies_api.count_companies",
			input:  map[string]any{"query": []any{map[string]any{"attribute": "about.name"}}},
			method: http.MethodPost,
			path:   "/v2/companies/count",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			var request map[string]any
			executor := newTheCompaniesAPITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != test.method || r.URL.Path != test.path {
					t.Errorf("request = %s %s", r.Method, r.URL.Path)
				}
				if got := r.Header.Get("Authorization"); got != "Basic secret" {
					t.Errorf("Authorization = %q", got)
				}
				for name, want := range test.query {
					if got := r.URL.Query().Get(name); got != want {
						t.Errorf("query %s = %q, want %q", name, got, want)
					}
				}
				if _, ok := r.URL.Query()["domain"]; ok {
					t.Errorf("domain must not be repeated in the query")
				}
				raw, _ := io.ReadAll(r.Body)
				if len(raw) > 0 {
					_ = json.Unmarshal(raw, &request)
				}
				_, _ = io.WriteString(w, `{"id":"company_1","about":{"name":"Acme"}}`)
			})

			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    test.action,
				Credentials: theCompaniesAPITestCredentials,
				Input:       test.input,
			})
			if err != nil {
				t.Fatalf("%s: %v", test.action, err)
			}
			if out.(map[string]any)["id"] != "company_1" {
				t.Errorf("output = %#v", out)
			}
			for name, want := range test.body {
				if request[name] != want {
					t.Errorf("body[%s] = %#v, want %#v", name, request[name], want)
				}
			}
		})
	}
}

func TestTheCompaniesAPIInputValidation(t *testing.T) {
	t.Parallel()

	executor := newTheCompaniesAPITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("the executor must validate input before calling The Companies API")
	})

	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"the_companies_api.get_company", map[string]any{}},
		{"the_companies_api.get_company_by_email", map[string]any{}},
		{"the_companies_api.get_company_by_social", map[string]any{}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    test.action,
			Credentials: theCompaniesAPITestCredentials,
			Input:       test.input,
		})
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}
}

func TestTheCompaniesAPIUpstreamErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		status  int
		message string
		code    string
		want    int
	}{
		{"unauthorized", http.StatusUnauthorized, "nope", "provider_error", http.StatusBadGateway},
		{"token missing", http.StatusUnauthorized, "tokenNotFound", "authorization_failed", http.StatusUnauthorized},
		{"rate limited", http.StatusTooManyRequests, "slow down", "rate_limited", http.StatusTooManyRequests},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			executor := newTheCompaniesAPITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, `{"message":"`+test.message+`"}`)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "the_companies_api.search_companies",
				Credentials: theCompaniesAPITestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, test.code, test.want)
		})
	}
}

func TestTheCompaniesAPICredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newTheCompaniesAPITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("the executor must reject credentials before calling The Companies API")
	})
	for _, credentials := range []string{"", "not json", `{"apiKey":"  "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "the_companies_api.search_companies",
			Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestTheCompaniesAPIUnknownAction(t *testing.T) {
	t.Parallel()

	executor := newTheCompaniesAPITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("unknown actions must not reach The Companies API")
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "the_companies_api.get_user",
		Credentials: theCompaniesAPITestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}
