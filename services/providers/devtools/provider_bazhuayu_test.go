package devtools

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const bazhuayuCredentials = `{"username":"alice@example.test","password":"bazhuayu-secret-password"}`

func newBazhuayuTestExecutor(t *testing.T, handler http.HandlerFunc) *bazhuayuExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewBazhuayuExecutor()
	executor.client, executor.origin = server.Client(), server.URL
	return executor
}

func TestBazhuayuActions(t *testing.T) {
	t.Parallel()
	var seen []string
	executor := newBazhuayuTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			body, _ := io.ReadAll(r.Body)
			if !strings.Contains(string(body), `"grant_type":"password"`) {
				t.Errorf("token body = %s", body)
			}
			_, _ = w.Write([]byte(`{"data":{"access_token":"bz-access-token","expires_in":3600}}`))
			return
		}
		if r.Header.Get("authorization") != "Bearer bz-access-token" {
			t.Errorf("authorization = %q", r.Header.Get("authorization"))
		}
		seen = append(seen, r.Method+" "+r.URL.Path+"?"+r.URL.RawQuery)
		_, _ = w.Write([]byte(`{"data":{"taskId":"t1","taskGroups":[{"id":"g1"}]},"requestId":"req-1"}`))
	})
	ctx := context.Background()
	for _, tc := range []struct {
		action string
		input  map[string]any
		want   string
	}{
		{"bazhuayu.list_task_groups", nil, "GET /taskGroup"},
		{"bazhuayu.list_tasks", map[string]any{"taskGroupId": "g1"}, "GET /task/search?taskGroupId=g1"},
		{"bazhuayu.get_task_stats", nil, "GET /cloudextraction/task/stats"},
		{"bazhuayu.start_task", map[string]any{"taskId": "t1"}, "POST /cloudextraction/start"},
		{"bazhuayu.get_task_statuses", map[string]any{"taskIds": []any{"t1"}}, "POST /cloudextraction/statuses/v2"},
		{"bazhuayu.copy_task", map[string]any{"taskId": "t1"}, "POST /task/copy?taskId=t1"},
	} {
		out, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: tc.action, Credentials: bazhuayuCredentials, Input: tc.input})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if out.(map[string]any)["requestId"] != "req-1" {
			t.Fatalf("%s output = %#v", tc.action, out)
		}
		if !strings.Contains(seen[len(seen)-1], tc.want) {
			t.Fatalf("%s request = %q, want %q", tc.action, seen[len(seen)-1], tc.want)
		}
	}
}

func TestBazhuayuErrors(t *testing.T) {
	t.Parallel()
	executor := newBazhuayuTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			_, _ = w.Write([]byte(`{"data":{"access_token":"bz-secret-token","expires_in":3600}}`))
			return
		}
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":{"code":"bad","message":"bz-secret-token rejected"}}`))
	})
	ctx := context.Background()
	_, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "bazhuayu.list_task_groups", Credentials: bazhuayuCredentials})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadRequest)
	if strings.Contains(err.Error(), "bz-secret-token") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}
	for _, tc := range []struct {
		credentials string
		action      string
		input       map[string]any
		code        string
	}{
		{"", "bazhuayu.list_task_groups", nil, contract.ErrCredentialInvalid.Code},
		{`{"username":"a"}`, "bazhuayu.list_task_groups", nil, contract.ErrCredentialInvalid.Code},
		{bazhuayuCredentials, "bazhuayu.copy_task", map[string]any{}, contract.ErrInvalidInput.Code},
		{bazhuayuCredentials, "bazhuayu.query_task_analytics", map[string]any{}, contract.ErrInvalidInput.Code},
		{bazhuayuCredentials, "bazhuayu.unknown", nil, contract.ErrActionNotFound.Code},
	} {
		_, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: tc.action, Credentials: tc.credentials, Input: tc.input})
		providertest.AssertRuntimeCode(t, err, tc.code)
	}
}
