package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const teableTestCredentials = `{"apiKey":"tb-secret"}`

func newTeableTestExecutor(t *testing.T, handler http.HandlerFunc) *teableExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewTeableExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestTeableActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action   string
		input    map[string]any
		method   string
		wantPath string
		response string
	}{
		{action: "teable.get_current_user", method: http.MethodGet, wantPath: "/auth/user", response: `{"id":"u1","name":"Ada"}`},
		{action: "teable.list_spaces", method: http.MethodGet, wantPath: "/space", response: `[{"id":"sp1"}]`},
		{action: "teable.list_bases", input: map[string]any{"spaceId": "sp1"}, method: http.MethodGet, wantPath: "/space/sp1/base", response: `[{"id":"b1"}]`},
		{action: "teable.list_tables", input: map[string]any{"baseId": "b1"}, method: http.MethodGet, wantPath: "/base/b1/table", response: `[{"id":"t1"}]`},
		{action: "teable.list_records", input: map[string]any{"tableId": "t1", "take": 5}, method: http.MethodGet, wantPath: "/table/t1/record?take=5", response: `{"records":[{"id":"r1"}],"extra":{"total":1}}`},
		{action: "teable.get_record", input: map[string]any{"tableId": "t1", "recordId": "r1"}, method: http.MethodGet, wantPath: "/table/t1/record/r1", response: `{"id":"r1"}`},
		{action: "teable.create_records", input: map[string]any{"tableId": "t1", "records": []any{map[string]any{"fields": map[string]any{"Name": "A"}}}}, method: http.MethodPost, wantPath: "/table/t1/record", response: `{"records":[{"id":"r2"}]}`},
		{action: "teable.update_record", input: map[string]any{"tableId": "t1", "recordId": "r1", "fields": map[string]any{"Name": "B"}}, method: http.MethodPatch, wantPath: "/table/t1/record/r1", response: `{"id":"r1"}`},
		{action: "teable.delete_record", input: map[string]any{"tableId": "t1", "recordId": "r1"}, method: http.MethodDelete, wantPath: "/table/t1/record/r1", response: ``},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newTeableTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.RequestURI() != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.RequestURI(), tc.method, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer tb-secret" {
					t.Errorf("authorization = %q", got)
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: teableTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if _, ok := out.(map[string]any); !ok {
				t.Fatalf("output = %T, want object", out)
			}
		})
	}
}

func TestTeableValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newTeableTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"tb-secret rejected"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "teable.get_current_user", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "teable.get_record", Credentials: teableTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "teable.get_current_user", Credentials: teableTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "tb-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "teable.unknown", Credentials: teableTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
