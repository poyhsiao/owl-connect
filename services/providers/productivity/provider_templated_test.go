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

const templatedTestCredentials = `{"apiKey":"templated-secret"}`

func newTemplatedTestExecutor(t *testing.T, handler http.HandlerFunc) *templatedExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewTemplatedExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestTemplatedActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantQuery  map[string]string
		wantBody   map[string]any
		response   string
		wantKey    string
	}{
		{action: "templated.get_account", wantPath: "/account", response: `{"id":"a1","email":"dev@example.com"}`, wantKey: "account"},
		{action: "templated.list_templates", input: map[string]any{"tags": []any{"a", "b"}}, wantPath: "/templates", wantQuery: map[string]string{"tags": "a,b"}, response: `{"data":[{"id":"t1","name":"T1"}]}`, wantKey: "templates"},
		{action: "templated.get_template", input: map[string]any{"templateId": "t1"}, wantPath: "/template/t1", response: `{"id":"t1","name":"T1"}`, wantKey: "template"},
		{action: "templated.create_render", input: map[string]any{"templateId": "t1", "format": "png"}, wantMethod: http.MethodPost, wantPath: "/render", wantBody: map[string]any{"template": "t1", "format": "png"}, response: `{"id":"r1","url":"https://example.com/r1.png"}`, wantKey: "renders"},
		{action: "templated.list_renders", wantPath: "/renders", response: `[{"id":"r1"}]`, wantKey: "renders"},
		{action: "templated.get_render", input: map[string]any{"renderId": "r1"}, wantPath: "/render/r1", response: `{"id":"r1"}`, wantKey: "render"},
		{action: "templated.delete_render", input: map[string]any{"renderId": "r1"}, wantMethod: http.MethodDelete, wantPath: "/render/r1", response: ``, wantKey: "deleted"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			method := tc.wantMethod
			if method == "" {
				method = http.MethodGet
			}
			executor := newTemplatedTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != method || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, method, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer templated-secret" {
					t.Errorf("authorization = %q", got)
				}
				for key, want := range tc.wantQuery {
					if got := r.URL.Query().Get(key); got != want {
						t.Errorf("query[%s] = %q, want %q", key, got, want)
					}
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
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: templatedTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			object, ok := out.(map[string]any)
			if !ok {
				t.Fatalf("output = %T, want object", out)
			}
			if _, ok := object[tc.wantKey]; !ok {
				t.Fatalf("output missing %q: %v", tc.wantKey, object)
			}
		})
	}
}

func TestTemplatedValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newTemplatedTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"templated-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "templated.get_account", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "templated.get_template", Credentials: templatedTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "templated.create_render", Credentials: templatedTestCredentials, Input: map[string]any{"templateId": "t1", "layers": "bad"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "templated.get_account", Credentials: templatedTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "templated-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "templated.unknown", Credentials: templatedTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
