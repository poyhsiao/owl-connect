package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const sliteTestCredentials = `{"apiKey":"slite-secret"}`

func newSliteTestExecutor(t *testing.T, handler http.HandlerFunc) *sliteExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSliteExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestSliteActions(t *testing.T) {
	t.Parallel()

	const note = `{"id":"n1","title":"Roadmap","url":"https://slite.com/n1","createdAt":"2026-01-01","updatedAt":"2026-01-02","lastEditedAt":"2026-01-02","parentNoteId":null,"archivedAt":null,"attributes":["a"],"columns":null,"iconColor":null,"iconShape":null,"owner":null,"reviewState":"Verified","content":"# Roadmap"}`
	const group = `{"id":"g1","name":"Team","description":"Docs"}`

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantKey    string
		body       map[string]any
		response   string
	}{
		{action: "slite.list_notes", input: map[string]any{"ownerId": "o1"}, wantPath: "/v1/notes", wantKey: "notes",
			response: `{"hasNextPage":false,"nextCursor":null,"total":1,"notes":[` + note + `]}`},
		{action: "slite.get_note", input: map[string]any{"noteId": "n 1"}, wantPath: "/v1/notes/n%201", wantKey: "content", response: note},
		{action: "slite.create_note", input: map[string]any{"title": "Roadmap"}, wantMethod: http.MethodPost, wantPath: "/v1/notes", wantKey: "id", body: map[string]any{"title": "Roadmap"}, response: note},
		{action: "slite.update_note", input: map[string]any{"noteId": "n1", "title": "New"}, wantMethod: http.MethodPut, wantPath: "/v1/notes/n1", wantKey: "title", body: map[string]any{"title": "New"}, response: note},
		{action: "slite.delete_note", input: map[string]any{"noteId": "n1"}, wantMethod: http.MethodDelete, wantPath: "/v1/notes/n1", wantKey: "success", response: `{}`},
		{action: "slite.search_notes", input: map[string]any{"query": "road", "includeArchived": true}, wantPath: "/v1/search-notes", wantKey: "hits",
			response: `{"nbPages":1,"page":1,"hits":[{"id":"n1","title":"Roadmap","type":"rich_text","highlight":"<em>Roadmap</em>","updatedAt":"2026-01-02","lastEditedAt":"2026-01-02","archivedAt":null,"iconColor":null,"iconShape":null,"parentNotes":[],"reviewState":"Verified"}]}`},
		{action: "slite.search_groups", input: map[string]any{"query": "team"}, wantPath: "/v1/groups", wantKey: "groups",
			response: `{"groups":[` + group + `],"total":1,"hasNextPage":false,"nextCursor":null}`},
		{action: "slite.get_group", input: map[string]any{"groupId": "g1"}, wantPath: "/v1/groups/g1", wantKey: "name", response: group},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			method := tc.wantMethod
			if method == "" {
				method = http.MethodGet
			}
			executor := newSliteTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != method || r.URL.EscapedPath() != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.EscapedPath(), method, tc.wantPath)
				}
				if got := r.Header.Get("x-slite-api-key"); got != "slite-secret" {
					t.Errorf("api key header = %q", got)
				}
				if tc.body != nil {
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("decode body: %v", err)
					}
					for key, want := range tc.body {
						if body[key] != want {
							t.Errorf("body[%s] = %v, want %v", key, body[key], want)
						}
					}
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: sliteTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			result, ok := out.(map[string]any)
			if !ok {
				t.Fatalf("output = %T, want object", out)
			}
			if _, ok := result[tc.wantKey]; !ok {
				t.Fatalf("missing %q in %#v", tc.wantKey, result)
			}
		})
	}
}

func TestSliteValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newSliteTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"message":"invalid slite-secret"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "slite.list_notes", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "slite.get_note", Credentials: sliteTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "slite.update_note", Credentials: sliteTestCredentials, Input: map[string]any{"noteId": "n1"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "slite.search_groups", Credentials: sliteTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "slite.unknown", Credentials: sliteTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "slite.list_notes", Credentials: sliteTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadRequest)
	if strings.Contains(err.Error(), "slite-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}

	limited := newSliteTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "slite.list_notes", Credentials: sliteTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
