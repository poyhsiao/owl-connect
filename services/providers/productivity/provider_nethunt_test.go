package productivity

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const nethuntTestCredentials = `{"apiKey":"nethunt-secret","email":"user@example.com"}`

func newNethuntTestExecutor(t *testing.T, handler http.HandlerFunc) *nethuntExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewNethuntExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestNethuntActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		method string
		path   string
		query  string
		body   map[string]any
		output string
	}{
		{"nethunt.auth_test", nil, http.MethodGet, "/triggers/auth-test", "", nil, `[{"user":{"emailAddress":"user@example.com"}}]`},
		{"nethunt.list_readable_folders", nil, http.MethodGet, "/triggers/readable-folder", "", nil, `[{"id":"f1"}]`},
		{"nethunt.list_writable_folders", nil, http.MethodGet, "/triggers/writable-folder", "", nil, `[{"id":"f1"}]`},
		{"nethunt.list_folder_fields", map[string]any{"folderId": "f1"}, http.MethodGet, "/triggers/folder-field/f1", "", nil, `[{"name":"Title"}]`},
		{"nethunt.find_records", map[string]any{"folderId": "f1", "query": "hello", "limit": 5}, http.MethodGet, "/searches/find-record/f1", "limit=5&query=hello", nil, `[{"id":"r1"}]`},
		{"nethunt.list_new_records", map[string]any{"folderId": "f1", "since": "2026-01-01"}, http.MethodGet, "/triggers/new-record/f1", "since=2026-01-01", nil, `[{"id":"r1"}]`},
		{"nethunt.list_updated_records", map[string]any{"folderId": "f1", "fieldName": []any{"Title"}}, http.MethodGet, "/triggers/updated-record/f1", "fieldName=Title", nil, `[{"id":"r1"}]`},
		{"nethunt.list_record_changes", map[string]any{"folderId": "f1"}, http.MethodGet, "/triggers/record-change/f1", "", nil, `[{"id":"c1"}]`},
		{"nethunt.list_new_comments", map[string]any{"folderId": "f1"}, http.MethodGet, "/triggers/new-comment/f1", "", nil, `[{"id":"c1"}]`},
		{"nethunt.list_new_call_logs", map[string]any{"folderId": "f1"}, http.MethodGet, "/triggers/new-call-log/f1", "", nil, `[{"id":"l1"}]`},
		{"nethunt.create_record", map[string]any{"folderId": "f1", "timeZone": "UTC", "fields": map[string]any{"Title": "x"}}, http.MethodPost, "/actions/create-record/f1", "", map[string]any{"timeZone": "UTC"}, `{"id":"r2"}`},
		{"nethunt.update_record", map[string]any{"recordId": "r1", "overwrite": true, "fieldActions": []any{map[string]any{"field": "Title"}}}, http.MethodPost, "/actions/update-record/r1", "overwrite=true", nil, `{"id":"r1"}`},
		{"nethunt.delete_record", map[string]any{"recordId": "r1"}, http.MethodPost, "/actions/delete-record/r1", "", nil, `{}`},
		{"nethunt.create_comment", map[string]any{"recordId": "r1", "text": "hi"}, http.MethodPost, "/actions/create-comment/r1", "", map[string]any{"text": "hi"}, `{"id":"c2"}`},
		{"nethunt.create_call_log", map[string]any{"recordId": "r1", "text": "call", "duration": 10}, http.MethodPost, "/actions/create-call-log/r1", "", map[string]any{"text": "call", "duration": float64(10)}, `{"id":"l2"}`},
	}

	wantAuth := "Basic " + base64.StdEncoding.EncodeToString([]byte("user@example.com:nethunt-secret"))
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			called := false
			executor := newNethuntTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				called = true
				if r.Method != tc.method || r.URL.Path != tc.path {
					t.Errorf("%s %s, want %s %s", r.Method, r.URL.Path, tc.method, tc.path)
				}
				if got := r.URL.RawQuery; got != tc.query {
					t.Errorf("query = %q, want %q", got, tc.query)
				}
				if got := r.Header.Get("Authorization"); got != wantAuth {
					t.Errorf("authorization = %q, want basic auth", got)
				}
				if tc.body != nil {
					var got map[string]any
					if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
						t.Fatalf("decode body: %v", err)
					}
					for k, v := range tc.body {
						if got[k] != v {
							t.Errorf("body[%s] = %#v, want %#v", k, got[k], v)
						}
					}
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tc.output))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: nethuntTestCredentials,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if !called {
				t.Fatal("upstream not called")
			}
			if _, ok := out.(map[string]any); !ok {
				t.Fatalf("output = %#v, want object", out)
			}
		})
	}
}

func TestNethuntValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newNethuntTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"message":"nethunt-secret rejected"}`))
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"nethunt.find_records", map[string]any{"folderId": "f1"}},
		{"nethunt.list_folder_fields", map[string]any{}},
		{"nethunt.create_record", map[string]any{"folderId": "f1"}},
		{"nethunt.delete_record", map[string]any{}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: nethuntTestCredentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "nethunt.auth_test", Credentials: `{"apiKey":"nethunt-secret"}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "nethunt.auth_test", Credentials: nethuntTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "nethunt-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "nethunt.unknown", Credentials: nethuntTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	rateLimited := newNethuntTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":"slow down"}`))
	})
	_, err = rateLimited.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "nethunt.auth_test", Credentials: nethuntTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
