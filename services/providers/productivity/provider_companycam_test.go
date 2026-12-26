package productivity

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

const companycamTestCredentials = `{"apiKey":"ccam_secret"}`

func newCompanycamTestExecutor(t *testing.T, handler http.HandlerFunc) *CompanycamExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewCompanycamExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestCompanycamActions(t *testing.T) {
	t.Parallel()

	type captured struct {
		method, uri, auth, userHeader string
		body                          map[string]any
	}
	var calls []captured
	executor := newCompanycamTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		calls = append(calls, captured{r.Method, r.URL.RequestURI(), r.Header.Get("Authorization"), r.Header.Get("X-Companycam-User"), body})
		if r.Method == http.MethodDelete {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.Method == http.MethodGet && (r.URL.Path == "/projects" || r.URL.Path == "/users" || r.URL.Path == "/tags") {
			_, _ = io.WriteString(w, `[{"id":1,"name":"Item"}]`)
			return
		}
		_, _ = io.WriteString(w, `{"id":1,"name":"Item"}`)
	})

	cases := []struct {
		actionID string
		input    map[string]any
		method   string
		uri      string
	}{
		{"companycam.get_company", nil, http.MethodGet, "/company"},
		{"companycam.get_current_user", nil, http.MethodGet, "/users/current"},
		{"companycam.list_projects", map[string]any{"page": float64(2), "perPage": float64(25)}, http.MethodGet, "/projects?page=2&per_page=25"},
		{"companycam.get_project", map[string]any{"projectId": "1"}, http.MethodGet, "/projects/1"},
		{"companycam.create_project", map[string]any{"name": "Job", "currentUserEmail": "a@example.com", "address": map[string]any{"city": "NYC"}}, http.MethodPost, "/projects"},
		{"companycam.update_project", map[string]any{"projectId": "1", "name": "Job2"}, http.MethodPut, "/projects/1"},
		{"companycam.archive_project", map[string]any{"projectId": "1"}, http.MethodPatch, "/projects/1/archive"},
		{"companycam.restore_project", map[string]any{"projectId": "1"}, http.MethodPut, "/projects/1/restore"},
		{"companycam.list_users", nil, http.MethodGet, "/users"},
		{"companycam.get_user", map[string]any{"userId": "2"}, http.MethodGet, "/users/2"},
		{"companycam.list_tags", nil, http.MethodGet, "/tags"},
		{"companycam.get_tag", map[string]any{"tagId": "3"}, http.MethodGet, "/tags/3"},
		{"companycam.create_tag", map[string]any{"displayValue": "Roof"}, http.MethodPost, "/tags"},
		{"companycam.update_tag", map[string]any{"tagId": "3", "displayValue": "Roof2"}, http.MethodPut, "/tags/3"},
		{"companycam.delete_tag", map[string]any{"tagId": "3"}, http.MethodDelete, "/tags/3"},
	}
	for _, tc := range cases {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.actionID, Input: tc.input, Credentials: companycamTestCredentials,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.actionID, err)
		}
		if out == nil {
			t.Fatalf("%s returned nil", tc.actionID)
		}
	}
	if len(calls) != len(cases) {
		t.Fatalf("calls = %d, want %d", len(calls), len(cases))
	}
	for i, tc := range cases {
		if calls[i].method != tc.method || calls[i].uri != tc.uri || calls[i].auth != "Bearer ccam_secret" {
			t.Fatalf("call %d (%s) = %s %s auth %q", i, tc.actionID, calls[i].method, calls[i].uri, calls[i].auth)
		}
	}
	if calls[4].userHeader != "a@example.com" || calls[4].body["address"].(map[string]any)["city"] != "NYC" {
		t.Fatalf("create_project = %#v header %q", calls[4].body, calls[4].userHeader)
	}
	if calls[12].body["tag"].(map[string]any)["display_value"] != "Roof" {
		t.Fatalf("create_tag body = %#v", calls[12].body)
	}
}

func TestCompanycamErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	executor := newCompanycamTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/company":
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"errors":["bad ccam_secret"]}`)
		default:
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = io.WriteString(w, `{"message":"slow down"}`)
		}
	})

	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "companycam.get_company", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "companycam.get_project", Input: map[string]any{}, Credentials: companycamTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "companycam.get_company", Credentials: companycamTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadRequest)
	if strings.Contains(err.Error(), "ccam_secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "companycam.list_users", Credentials: companycamTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
