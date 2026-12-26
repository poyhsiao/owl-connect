package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestHeyzineActionsAndValidation(t *testing.T) {
	t.Parallel()
	const secret = "heyzine-secret"
	seen := map[string]bool{}
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer "+secret {
			t.Errorf("authorization = %q", got)
		}
		seen[r.URL.Path] = true
		switch r.URL.Path {
		case "/api1/flipbook-list", "/api1/bookshelf-get":
			_, _ = w.Write([]byte(`[{"id":"f1","title":"Book"}]`))
		case "/api1/flipbook-get":
			_, _ = w.Write([]byte(`{"id":"f1","title":"Book","links":{}}`))
		case "/api1/bookshelf-list":
			_, _ = w.Write([]byte(`[{"id":"b1","title":"Shelf"}]`))
		default:
			_, _ = w.Write([]byte(`{"success":true,"code":200,"msg":"ok"}`))
		}
	})
	executor := NewHeyzineExecutor()
	executor.baseURL = server.URL
	creds := `{"apiKey":"` + secret + `"}`

	cases := []struct {
		action string
		input  map[string]any
		path   string
	}{
		{"heyzine.list_flipbooks", map[string]any{}, "/api1/flipbook-list"},
		{"heyzine.get_flipbook", map[string]any{"id": "f1"}, "/api1/flipbook-get"},
		{"heyzine.delete_flipbook", map[string]any{"id": "f1"}, "/api1/flipbook-delete"},
		{"heyzine.list_bookshelves", map[string]any{}, "/api1/bookshelf-list"},
		{"heyzine.list_bookshelf_flipbooks", map[string]any{"id": "b1"}, "/api1/bookshelf-get"},
		{"heyzine.add_flipbook_to_bookshelf", map[string]any{"id": "b1", "flipbook_id": "f1", "position": 1}, "/api1/bookshelf-add"},
		{"heyzine.remove_flipbook_from_bookshelf", map[string]any{"id": "b1", "flipbook_id": "f1"}, "/api1/bookshelf-remove"},
		{"heyzine.set_flipbook_social_data", map[string]any{"id": "f1", "title": "Social"}, "/api1/flipbook-social"},
		{"heyzine.set_bookshelf_social_data", map[string]any{"id": "b1", "description": "Shelf"}, "/api1/bookshelf-social"},
	}
	for _, tc := range cases {
		if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: creds, Input: tc.input,
		}); err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if !seen[tc.path] {
			t.Errorf("%s did not reach %s", tc.action, tc.path)
		}
	}

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"heyzine.get_flipbook", map[string]any{}},
		{"heyzine.add_flipbook_to_bookshelf", map[string]any{"id": "b1"}},
		{"heyzine.set_flipbook_social_data", map[string]any{"id": "f1"}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: creds, Input: tc.input,
		})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "heyzine.list_flipbooks"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "heyzine.unknown", Credentials: creds})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestHeyzinePayloadStatusAndRedaction(t *testing.T) {
	t.Parallel()
	const secret = "heyzine-echo-key"
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"success":false,"code":401,"msg":"Invalid key ` + secret + `"}`))
	})
	executor := NewHeyzineExecutor()
	executor.baseURL = server.URL
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "heyzine.list_flipbooks", Credentials: `{"apiKey":"` + secret + `"}`,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), secret) {
		t.Fatalf("secret leaked: %v", err)
	}

	server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"success":false,"code":429,"msg":"rate limit"}`))
	})
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "heyzine.list_flipbooks", Credentials: `{"apiKey":"` + secret + `"}`,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
