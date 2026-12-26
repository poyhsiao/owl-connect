package finance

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

const faktooraTestCredentials = `{"apiKey":"secret-faktoora-key"}`

func newFaktooraTestExecutor(t *testing.T, handler http.HandlerFunc) *faktooraExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewFaktooraExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestFaktooraActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		method string
		path   string
		query  url.Values
		body   map[string]any
	}{
		{"faktoora.list_projects", map[string]any{"page": float64(1), "status": []any{"open", "done"}}, http.MethodGet, "/projects", url.Values{"page": {"1"}, "status": {"open", "done"}}, nil},
		{"faktoora.create_project", map[string]any{"name": "Project A"}, http.MethodPost, "/project", nil, map[string]any{"name": "Project A"}},
		{"faktoora.get_project", map[string]any{"projectId": "p1"}, http.MethodGet, "/project/p1", nil, nil},
		{"faktoora.update_project", map[string]any{"projectId": "p1", "status": "done"}, http.MethodPatch, "/project/p1", nil, map[string]any{"status": "done"}},
		{"faktoora.delete_project", map[string]any{"projectId": "p1"}, http.MethodDelete, "/project/p1", nil, nil},
		{"faktoora.attach_project_document", map[string]any{"projectId": "p1", "documentId": "d1", "documentType": "invoice"}, http.MethodPost, "/project/p1/document", nil, map[string]any{"documentId": "d1", "documentType": "invoice"}},
		{"faktoora.detach_project_document", map[string]any{"projectId": "p1", "documentId": "d1", "documentType": "invoice"}, http.MethodDelete, "/project/p1/document", nil, map[string]any{"documentId": "d1", "documentType": "invoice"}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var gotMethod, gotPath, gotKey string
			var gotQuery url.Values
			var gotBody map[string]any
			executor := newFaktooraTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				gotMethod, gotPath, gotKey, gotQuery = r.Method, r.URL.Path, r.Header.Get("x-api-key"), r.URL.Query()
				if r.ContentLength != 0 {
					_ = json.NewDecoder(r.Body).Decode(&gotBody)
				}
				_, _ = io.WriteString(w, `{"id":"p1"}`)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: faktooraTestCredentials,
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if gotMethod != tc.method || gotPath != tc.path || gotKey != "secret-faktoora-key" {
				t.Errorf("request = %s %s key=%q, want %s %s", gotMethod, gotPath, gotKey, tc.method, tc.path)
			}
			for key, want := range tc.query {
				got := gotQuery[key]
				if strings.Join(got, ",") != strings.Join(want, ",") {
					t.Errorf("query[%s] = %v, want %v", key, got, want)
				}
			}
			for key, want := range tc.body {
				if gotBody[key] != want {
					t.Errorf("body[%s] = %#v, want %#v", key, gotBody[key], want)
				}
			}
			if out == nil {
				t.Fatal("nil output")
			}
		})
	}
}

func TestFaktooraValidationCredentialErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	executor := newFaktooraTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "faktoora.get_project", Input: map[string]any{}, Credentials: faktooraTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "faktoora.attach_project_document",
		Input:       map[string]any{"projectId": "p1", "documentId": "d1"},
		Credentials: faktooraTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "faktoora.list_projects", Credentials: `{}`,
	})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "faktoora.unknown", Credentials: faktooraTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	bad := newFaktooraTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"message":"invalid secret-faktoora-key"}`)
	})
	_, err = bad.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "faktoora.list_projects", Credentials: faktooraTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "secret-faktoora-key") {
		t.Fatalf("secret leaked in error: %v", err)
	}
}
