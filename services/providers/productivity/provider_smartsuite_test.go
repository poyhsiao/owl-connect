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

const smartsuiteTestCredentials = `{"apiKey":"smartsuite-secret","workspaceId":"ws1"}`

func newSmartsuiteTestExecutor(t *testing.T, handler http.HandlerFunc) *smartsuiteExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSmartsuiteExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestSmartsuiteActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantKey    string
		body       map[string]any
		response   string
	}{
		{action: "smartsuite.list_solutions", wantPath: "/solutions/", wantKey: "solutions", response: `[{"id":"s1"}]`},
		{action: "smartsuite.list_tables", input: map[string]any{"solutionId": "s1"}, wantPath: "/applications/", wantKey: "tables", response: `[{"id":"t1"}]`},
		{action: "smartsuite.list_records", input: map[string]any{"tableId": "t1", "limit": 10, "hydrated": true}, wantMethod: http.MethodPost,
			wantPath: "/applications/t1/records/list/", wantKey: "records", body: map[string]any{"hydrated": true},
			response: `{"total":1,"offset":0,"limit":10,"items":[{"id":"r1"}]}`},
		{action: "smartsuite.get_record", input: map[string]any{"tableId": "t1", "recordId": "r1"},
			wantPath: "/applications/t1/records/r1/", wantKey: "record", response: `{"id":"r1"}`},
		{action: "smartsuite.create_record", input: map[string]any{"tableId": "t1", "fields": map[string]any{"title": "Hi"}},
			wantMethod: http.MethodPost, wantPath: "/applications/t1/records/", wantKey: "record",
			body: map[string]any{"title": "Hi"}, response: `{"id":"r2"}`},
		{action: "smartsuite.update_record", input: map[string]any{"tableId": "t1", "recordId": "r1", "fields": map[string]any{"title": "Bye"}},
			wantMethod: http.MethodPatch, wantPath: "/applications/t1/records/r1/", wantKey: "record", response: `{"id":"r1"}`},
		{action: "smartsuite.delete_record", input: map[string]any{"tableId": "t1", "recordId": "r1"},
			wantMethod: http.MethodDelete, wantPath: "/applications/t1/records/r1/", wantKey: "deleted", response: ``},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			method := tc.wantMethod
			if method == "" {
				method = http.MethodGet
			}
			executor := newSmartsuiteTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != method || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, method, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "Token smartsuite-secret" {
					t.Errorf("authorization = %q", got)
				}
				if got := r.Header.Get("account-id"); got != "ws1" {
					t.Errorf("account-id = %q", got)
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
				ActionID: tc.action, Credentials: smartsuiteTestCredentials, Input: tc.input,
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

func TestSmartsuiteValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newSmartsuiteTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"message":"invalid smartsuite-secret"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "smartsuite.list_solutions", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "smartsuite.list_solutions", Credentials: `{"apiKey":"k"}`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "smartsuite.get_record", Credentials: smartsuiteTestCredentials, Input: map[string]any{"tableId": "t1"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "smartsuite.create_record", Credentials: smartsuiteTestCredentials, Input: map[string]any{"tableId": "t1"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "smartsuite.unknown", Credentials: smartsuiteTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "smartsuite.list_solutions", Credentials: smartsuiteTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadRequest)
	if strings.Contains(err.Error(), "smartsuite-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}

	limited := newSmartsuiteTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "smartsuite.list_solutions", Credentials: smartsuiteTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
