package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const streamwishTestCredentials = `{"apiKey":"wish-secret"}`

func newStreamwishTestExecutor(t *testing.T, handler http.HandlerFunc) *streamwishExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewStreamwishExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestStreamwishActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action    string
		input     map[string]any
		wantPath  string
		wantQuery map[string]string
	}{
		{action: "streamwish.get_account", wantPath: "/account/info", wantQuery: map[string]string{"key": "wish-secret"}},
		{action: "streamwish.get_account_stats", input: map[string]any{"last": 7}, wantPath: "/account/stats", wantQuery: map[string]string{"last": "7", "key": "wish-secret"}},
		{action: "streamwish.list_files", input: map[string]any{"f": "folder-1"}, wantPath: "/file/list", wantQuery: map[string]string{"f": "folder-1", "key": "wish-secret"}},
		{action: "streamwish.get_file_info", input: map[string]any{"file_code": "abc"}, wantPath: "/file/info", wantQuery: map[string]string{"file_code": "abc", "key": "wish-secret"}},
		{action: "streamwish.edit_file", input: map[string]any{"file_code": "abc"}, wantPath: "/file/edit"},
		{action: "streamwish.clone_file", input: map[string]any{"file_code": "abc"}, wantPath: "/file/clone"},
		{action: "streamwish.delete_file", input: map[string]any{"file_code": "abc"}, wantPath: "/file/delete"},
		{action: "streamwish.get_direct_link", input: map[string]any{"file_code": "abc"}, wantPath: "/file/direct_link"},
		{action: "streamwish.list_folders", wantPath: "/folder/list"},
		{action: "streamwish.create_folder", input: map[string]any{"name": "Media"}, wantPath: "/folder/create", wantQuery: map[string]string{"name": "Media"}},
		{action: "streamwish.edit_folder", input: map[string]any{"folder_code": "f1"}, wantPath: "/folder/edit"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newStreamwishTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want GET %s", r.Method, r.URL.Path, tc.wantPath)
				}
				for key, want := range tc.wantQuery {
					if got := r.URL.Query().Get(key); got != want {
						t.Errorf("query[%s] = %q, want %q", key, got, want)
					}
				}
				if got := r.URL.Query().Get("key"); got != "wish-secret" {
					t.Errorf("key = %q", got)
				}
				_, _ = w.Write([]byte(`{"msg":"Ok","status":200,"result":{"login":"demo"}}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: streamwishTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			record, ok := out.(map[string]any)
			if !ok {
				t.Fatalf("output = %T, want object", out)
			}
			if status, ok := streamwishInteger(record["status"]); !ok || status != 200 {
				t.Fatalf("output status = %v", record["status"])
			}
		})
	}
}

func TestStreamwishValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newStreamwishTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"msg":"wish-secret invalid","status":401}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "streamwish.get_account", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "streamwish.get_account", Credentials: streamwishTestCredentials})
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "wish-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "streamwish.unknown", Credentials: streamwishTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newStreamwishTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"msg":"slow down","status":429}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "streamwish.get_account", Credentials: streamwishTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
