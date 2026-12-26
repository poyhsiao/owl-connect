package productivity

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const mementoTestCredentials = `{"apiKey":"md+secret/1"}`

func TestMementoDatabaseExecutorActions(t *testing.T) {
	t.Parallel()

	var lastRequest *http.Request
	var lastBody string
	status := http.StatusOK
	body := `{"ok":true}`
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		lastRequest = r
		raw, _ := io.ReadAll(r.Body)
		lastBody = string(raw)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})

	executor := NewMementoDatabaseExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	execute := func(action string, credentials string, input map[string]any) (any, error) {
		t.Helper()

		return executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    action,
			Input:       input,
			Credentials: credentials,
		})
	}

	cases := []struct {
		action, method, path string
		input                map[string]any
		response             string
	}{
		{"memento_database.list_libraries", http.MethodGet, "/libraries", nil, `{"libraries":[]}`},
		{"memento_database.get_library", http.MethodGet, "/libraries/lib1", map[string]any{"libraryId": "lib1"}, `{"id":"lib1"}`},
		{"memento_database.list_entries", http.MethodGet, "/libraries/lib1/entries", map[string]any{"libraryId": "lib1", "pageSize": 10}, `{"entries":[]}`},
		{"memento_database.get_entry", http.MethodGet, "/libraries/lib1/entries/e1", map[string]any{"libraryId": "lib1", "entryId": "e1"}, `{"id":"e1"}`},
		{"memento_database.search_entries", http.MethodGet, "/libraries/lib1/search", map[string]any{"libraryId": "lib1", "q": "tea"}, `{"entries":[]}`},
		{"memento_database.create_entry", http.MethodPost, "/libraries/lib1/entries", map[string]any{"libraryId": "lib1", "fields": map[string]any{"Title": "A"}}, `{"id":"e2"}`},
		{"memento_database.update_entry", http.MethodPatch, "/libraries/lib1/entries/e1", map[string]any{"libraryId": "lib1", "entryId": "e1", "fields": map[string]any{"Title": "B"}}, `{"id":"e1"}`},
		{"memento_database.delete_entry", http.MethodDelete, "/libraries/lib1/entries/e1", map[string]any{"libraryId": "lib1", "entryId": "e1"}, ``},
	}
	for _, tc := range cases {
		status, body = http.StatusOK, tc.response
		if tc.action == "memento_database.delete_entry" {
			status = http.StatusNoContent
		}
		if _, err := execute(tc.action, mementoTestCredentials, tc.input); err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if lastRequest.Method != tc.method || lastRequest.URL.Path != tc.path {
			t.Fatalf("%s = %s %s", tc.action, lastRequest.Method, lastRequest.URL.Path)
		}
		if got := lastRequest.URL.Query().Get("token"); got != "md+secret/1" {
			t.Fatalf("%s token = %q", tc.action, got)
		}
		if tc.action == "memento_database.update_entry" && !strings.Contains(lastBody, `"Title":"B"`) {
			t.Fatalf("update_entry body = %s", lastBody)
		}
		if tc.action == "memento_database.search_entries" && lastRequest.URL.Query().Get("q") != "tea" {
			t.Fatalf("search_entries query = %s", lastRequest.URL.RawQuery)
		}
	}

	status, body = http.StatusUnauthorized, `{"message":"bad token md+secret/1"}`
	_, err := execute("memento_database.list_libraries", mementoTestCredentials, nil)
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "md+secret/1") || strings.Contains(err.Error(), "md%2Bsecret%2F1") {
		t.Fatalf("secret leaked: %v", err)
	}
	status, body = http.StatusTooManyRequests, `{"message":"slow"}`
	_, err = execute("memento_database.list_libraries", mementoTestCredentials, nil)
	providertest.AssertRuntimeCode(t, err, "rate_limited")
	_, err = execute("memento_database.list_libraries", `{}`, nil)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	_, err = execute("memento_database.get_library", mementoTestCredentials, map[string]any{"libraryId": ".."})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = execute("memento_database.search_entries", mementoTestCredentials, map[string]any{"libraryId": "lib1"})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
}
