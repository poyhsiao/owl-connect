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

func TestMemosExecutorActions(t *testing.T) {
	t.Parallel()

	var lastRequest *http.Request
	var lastBody string
	status := http.StatusOK
	body := `{}`
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/file.bin" {
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, "hello")
			return
		}
		lastRequest = r
		raw, _ := io.ReadAll(r.Body)
		lastBody = string(raw)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})

	executor := NewMemosExecutor()
	executor.client, executor.baseURL, executor.AllowPrivateNetwork = server.Client(), server.URL, true
	credentials := `{"apiKey":"memos-secret","baseUrl":"` + server.URL + `"}`
	execute := func(action string, creds string, input map[string]any) (any, error) {
		t.Helper()

		return executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    action,
			Input:       input,
			Credentials: creds,
		})
	}

	cases := []struct {
		action, method, path string
		input                map[string]any
		response             string
	}{
		{"memos.create_memo", http.MethodPost, "/api/v1/memos", map[string]any{"content": "hi"}, `{"name":"memos/1"}`},
		{"memos.list_memos", http.MethodGet, "/api/v1/memos", map[string]any{"pageSize": 10}, `{"memos":[]}`},
		{"memos.get_memo", http.MethodGet, "/api/v1/memos/1", map[string]any{"name": "memos/1"}, `{"name":"memos/1"}`},
		{"memos.update_memo", http.MethodPatch, "/api/v1/memos/1", map[string]any{"name": "memos/1", "content": "bye"}, `{"name":"memos/1"}`},
		{"memos.delete_memo", http.MethodDelete, "/api/v1/memos/1", map[string]any{"name": "memos/1"}, ``},
		{"memos.upload_attachment", http.MethodPost, "/api/v1/attachments", map[string]any{"filename": "f.txt", "fileUrl": server.URL + "/file.bin", "type": "text/plain"}, `{"name":"attachments/1"}`},
		{"memos.list_attachments", http.MethodGet, "/api/v1/attachments", map[string]any{"pageSize": 5}, `{"attachments":[]}`},
		{"memos.get_attachment", http.MethodGet, "/api/v1/attachments/1", map[string]any{"name": "attachments/1"}, `{"name":"attachments/1"}`},
		{"memos.delete_attachment", http.MethodDelete, "/api/v1/attachments/1", map[string]any{"name": "attachments/1"}, ``},
		{"memos.list_memo_attachments", http.MethodGet, "/api/v1/memos/1/attachments", map[string]any{"name": "memos/1"}, `{"attachments":[]}`},
		{"memos.set_memo_attachments", http.MethodPatch, "/api/v1/memos/1/attachments", map[string]any{"name": "memos/1", "attachmentNames": []any{"attachments/1"}}, ``},
		{"memos.get_current_user", http.MethodGet, "/api/v1/auth/me", nil, `{"user":{"name":"users/1"}}`},
		{"memos.list_users", http.MethodGet, "/api/v1/users", nil, `{"users":[]}`},
		{"memos.get_user", http.MethodGet, "/api/v1/users/1", map[string]any{"name": "users/1"}, `{"name":"users/1"}`},
	}
	for _, tc := range cases {
		status, body = http.StatusOK, tc.response
		out, err := execute(tc.action, credentials, tc.input)
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if lastRequest.Method != tc.method || lastRequest.URL.Path != tc.path || lastRequest.Header.Get("Authorization") != "Bearer memos-secret" {
			t.Fatalf("%s = %s %s auth %s", tc.action, lastRequest.Method, lastRequest.URL.Path, lastRequest.Header.Get("Authorization"))
		}
		if tc.action == "memos.upload_attachment" && !strings.Contains(lastBody, `"content":"aGVsbG8="`) {
			t.Fatalf("upload_attachment body = %s", lastBody)
		}
		if tc.action == "memos.get_current_user" {
			user, _ := out.(map[string]any)["user"].(map[string]any)
			if user["name"] != "users/1" {
				t.Fatalf("get_current_user = %#v", out)
			}
		}
	}
	if lastRequest.URL.Query().Get("updateMask") != "" && !strings.Contains(lastBody, `"content":"bye"`) {
		t.Fatalf("update_memo body = %s", lastBody)
	}

	status, body = http.StatusUnauthorized, `{"message":"bad token memos-secret"}`
	_, err := execute("memos.get_current_user", credentials, nil)
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "memos-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	status, body = http.StatusTooManyRequests, `{"message":"slow"}`
	_, err = execute("memos.get_current_user", credentials, nil)
	providertest.AssertRuntimeCode(t, err, "rate_limited")
	_, err = execute("memos.get_current_user", `{}`, nil)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	_, err = execute("memos.get_memo", credentials, map[string]any{"name": "memos/../secret"})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = execute("memos.update_memo", credentials, map[string]any{"name": "memos/1"})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = execute("memos.set_memo_attachments", credentials, map[string]any{"name": "memos/1"})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
}
