package marketing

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

const linklyTestCredentials = `{"apiKey":"linkly-secret"}`

func newLinklyTestExecutor(t *testing.T, handler http.HandlerFunc) *linklyExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewLinklyExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestLinklyActions(t *testing.T) {
	t.Parallel()

	executor := newLinklyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("authorization") != "Bearer linkly-secret" {
			t.Errorf("authorization=%q", r.Header.Get("authorization"))
		}
		switch {
		case r.URL.Path == "/api/v1/workspaces":
			_, _ = io.WriteString(w, `[{"id":1,"name":"Main"}]`)
		case r.URL.Path == "/api/v1/workspace/w1/list_links":
			if r.URL.Query().Get("filter[domain]") != "sho.rt" {
				t.Errorf("query=%v", r.URL.Query())
			}
			_, _ = io.WriteString(w, `{"links":[{"id":10}],"page_number":1,"page_size":20,"total_entries":1}`)
		case r.URL.Path == "/api/v1/link/10":
			_, _ = io.WriteString(w, `{"id":10,"url":"https://example.com"}`)
		case r.URL.Path == "/api/v1/workspace/w1/links" && r.Method == http.MethodPost:
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["url"] != "https://example.com" {
				t.Errorf("body=%#v", body)
			}
			_, _ = io.WriteString(w, `{"id":11,"url":"https://example.com"}`)
		case r.URL.Path == "/api/v1/workspace/w1/links/10" && r.Method == http.MethodDelete:
			_, _ = io.WriteString(w, `{"message":"Link deleted."}`)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
	})

	for _, action := range []string{
		"linkly.list_workspaces", "linkly.list_links", "linkly.get_link",
		"linkly.create_link", "linkly.update_link", "linkly.delete_link",
	} {
		input := map[string]any{}
		switch action {
		case "linkly.list_links", "linkly.create_link", "linkly.update_link", "linkly.delete_link":
			input["workspace_id"] = "w1"
		}
		switch action {
		case "linkly.list_links":
			input["filter"] = map[string]any{"domain": "sho.rt"}
		case "linkly.get_link", "linkly.update_link", "linkly.delete_link":
			input["id"] = float64(10)
		}
		if action == "linkly.create_link" || action == "linkly.update_link" {
			input["url"] = "https://example.com"
		}
		if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: action, Input: input, Credentials: linklyTestCredentials,
		}); err != nil {
			t.Errorf("%s: %v", action, err)
		}
	}
}

func TestLinklyInputCredentialAndUpstreamErrors(t *testing.T) {
	t.Parallel()

	executor := newLinklyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"error":"linkly-secret leaked"}`)
	})

	for _, req := range []contract.ExecuteRequest{
		{ActionID: "linkly.list_links", Credentials: linklyTestCredentials},
		{ActionID: "linkly.create_link", Input: map[string]any{"workspace_id": "w1"}, Credentials: linklyTestCredentials},
		{ActionID: "linkly.get_link", Credentials: linklyTestCredentials},
	} {
		_, err := executor.Execute(context.Background(), req)
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "linkly.list_workspaces", Credentials: `{}`,
	})
	providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "linkly.list_workspaces", Credentials: linklyTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "linkly-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("error not redacted: %v", err)
	}
}
