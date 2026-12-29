package comms

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const postgridTestCredentials = `{"apiKey":"postgrid-secret"}`

func newPostgridTestExecutor(t *testing.T, handler http.HandlerFunc) *postgridExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPostgridExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestPostgridActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		method string
		path   string
		query  string
	}{
		{"postgrid.create_contact", map[string]any{"addressLine1": "123 Main", "countryCode": "us", "skipVerification": true}, http.MethodPost, "/contacts", ""},
		{"postgrid.list_contacts", map[string]any{"skip": float64(5), "limit": float64(10), "search": "Alice"}, http.MethodGet, "/contacts", "limit=10&search=Alice&skip=5"},
		{"postgrid.get_contact", map[string]any{"id": "c1"}, http.MethodGet, "/contacts/c1", ""},
		{"postgrid.delete_contact", map[string]any{"id": "c1"}, http.MethodDelete, "/contacts/c1", ""},
		{"postgrid.create_template", map[string]any{"html": "<b>hi</b>"}, http.MethodPost, "/templates", ""},
		{"postgrid.list_templates", map[string]any{"limit": float64(2)}, http.MethodGet, "/templates", "limit=2"},
		{"postgrid.get_template", map[string]any{"id": "t1"}, http.MethodGet, "/templates/t1", ""},
		{"postgrid.update_template", map[string]any{"id": "t1", "description": "new"}, http.MethodPost, "/templates/t1", ""},
		{"postgrid.delete_template", map[string]any{"id": "t1"}, http.MethodDelete, "/templates/t1", ""},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var method, path, query, key string
			var body map[string]any
			executor := newPostgridTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				method, path, query, key = r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Get("x-api-key")
				if r.Method == http.MethodPost {
					_ = json.NewDecoder(r.Body).Decode(&body)
				}
				_, _ = io.WriteString(w, `{"id":"c1"}`)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: postgridTestCredentials,
			})
			if err != nil {
				t.Fatalf("execute: %v", err)
			}
			if method != tc.method || path != tc.path || query != tc.query || key != "postgrid-secret" || out == nil {
				t.Fatalf("%s %s?%s key=%q out=%#v", method, path, query, key, out)
			}
			if tc.action == "postgrid.create_contact" && body["countryCode"] != "US" {
				t.Fatalf("countryCode = %v", body["countryCode"])
			}
		})
	}
}

func TestPostgridValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newPostgridTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"message":"postgrid-secret rejected"}`)
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"postgrid.create_contact", map[string]any{"addressLine1": "123 Main"}},
		{"postgrid.get_contact", map[string]any{}},
		{"postgrid.delete_template", map[string]any{}},
		{"postgrid.list_contacts", map[string]any{"limit": "ten"}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: postgridTestCredentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "postgrid.unknown", Credentials: postgridTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	for _, credentials := range []string{"", "bad", `{}`, `{"apiKey":" "}`} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "postgrid.list_contacts", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "postgrid.list_contacts", Credentials: postgridTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "postgrid-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	limited := newPostgridTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"message":"slow down"}`)
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "postgrid.list_contacts", Credentials: postgridTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
