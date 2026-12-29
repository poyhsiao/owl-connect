package comms

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const pylonTestCredentials = `{"apiKey":"pylon-secret"}`

func newPylonTestExecutor(t *testing.T, handler http.HandlerFunc) *pylonExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPylonExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestPylonActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantBody   map[string]any
		listKey    string
		singleKey  string
	}{
		{action: "pylon.get_me", wantPath: "/me", singleKey: "organization"},
		{action: "pylon.list_issues", input: map[string]any{"start_time": "2026-01-01T00:00:00Z", "end_time": "2026-01-02T00:00:00Z", "limit": 5}, wantPath: "/issues", listKey: "issues"},
		{action: "pylon.get_issue", input: map[string]any{"id": "iss/1"}, wantPath: "/issues/iss%2F1", singleKey: "issue"},
		{action: "pylon.create_issue", input: map[string]any{"title": "Bug", "body_html": "<p>hi</p>"}, wantMethod: http.MethodPost, wantPath: "/issues", wantBody: map[string]any{"title": "Bug"}, singleKey: "issue"},
		{action: "pylon.update_issue", input: map[string]any{"id": "42", "state": "closed"}, wantMethod: http.MethodPatch, wantPath: "/issues/42", wantBody: map[string]any{"state": "closed"}, singleKey: "issue"},
		{action: "pylon.list_issue_messages", input: map[string]any{"id": "42"}, wantPath: "/issues/42/messages", listKey: "messages"},
		{action: "pylon.create_issue_note", input: map[string]any{"id": "42", "body_html": "note"}, wantMethod: http.MethodPost, wantPath: "/issues/42/note", wantBody: map[string]any{"body_html": "note"}, singleKey: "note"},
		{action: "pylon.get_account", input: map[string]any{"id": "acct"}, wantPath: "/accounts/acct", singleKey: "account"},
		{action: "pylon.search_accounts", input: map[string]any{"filter": "{}"}, wantMethod: http.MethodPost, wantPath: "/accounts/search", wantBody: map[string]any{"filter": "{}"}, listKey: "accounts"},
		{action: "pylon.create_account", input: map[string]any{"name": "Acme"}, wantMethod: http.MethodPost, wantPath: "/accounts", wantBody: map[string]any{"name": "Acme"}, singleKey: "account"},
		{action: "pylon.get_contact", input: map[string]any{"id": "ct", "limit": 2}, wantPath: "/contacts/ct?limit=2", singleKey: "contact"},
		{action: "pylon.search_contacts", input: map[string]any{"filter": "{}"}, wantMethod: http.MethodPost, wantPath: "/contacts/search", wantBody: map[string]any{"filter": "{}"}, listKey: "contacts"},
		{action: "pylon.create_contact", input: map[string]any{"name": "Bob"}, wantMethod: http.MethodPost, wantPath: "/contacts", wantBody: map[string]any{"name": "Bob"}, singleKey: "contact"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			method := tc.wantMethod
			if method == "" {
				method = http.MethodGet
			}
			executor := newPylonTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				wantURL := strings.SplitN(tc.wantPath, "?", 2)[0]
				if r.Method != method || r.URL.EscapedPath() != wantURL {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.EscapedPath(), method, wantURL)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer pylon-secret" {
					t.Errorf("authorization = %q", got)
				}
				if tc.wantBody != nil {
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("decode body: %v", err)
					}
					for key, want := range tc.wantBody {
						if body[key] != want {
							t.Errorf("body[%s] = %v, want %v", key, body[key], want)
						}
					}
				}
				if tc.listKey != "" {
					_, _ = w.Write([]byte(`{"request_id":"req-1","pagination":{"next":null},"data":[{"id":"row-1"}]}`))
				} else {
					_, _ = w.Write([]byte(`{"request_id":"req-1","data":{"id":"obj-1"}}`))
				}
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: pylonTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			result, ok := out.(map[string]any)
			if !ok || result["request_id"] != "req-1" {
				t.Fatalf("unexpected result: %#v", out)
			}
			if tc.listKey != "" {
				items, ok := result[tc.listKey].([]any)
				if !ok || len(items) != 1 {
					t.Fatalf("missing list key %s in %#v", tc.listKey, result)
				}
			} else if obj, ok := result[tc.singleKey].(map[string]any); !ok || obj["id"] != "obj-1" {
				t.Fatalf("missing object key %s in %#v", tc.singleKey, result)
			}
		})
	}
}

func TestPylonValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newPylonTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"errors":["pylon-secret invalid request"]}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "pylon.get_me", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "pylon.update_issue", Credentials: pylonTestCredentials, Input: map[string]any{"id": "1"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "pylon.list_issues", Credentials: pylonTestCredentials,
		Input: map[string]any{"start_time": "2026-02-01T00:00:00Z", "end_time": "2026-01-01T00:00:00Z"},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "pylon.list_issues", Credentials: pylonTestCredentials,
		Input: map[string]any{"start_time": "2026-01-01T00:00:00Z", "end_time": "2026-03-01T00:00:00Z"},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "pylon.get_contact", Credentials: pylonTestCredentials, Input: map[string]any{"id": "1"},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "pylon.get_me", Credentials: pylonTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "pylon-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "pylon.unknown", Credentials: pylonTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newPylonTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":"rate limited"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "pylon.get_me", Credentials: pylonTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
