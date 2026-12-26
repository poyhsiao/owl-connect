package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const renderTestCredentials = `{"apiKey":"render-secret"}`

func newRenderTestExecutor(t *testing.T, handler http.HandlerFunc) *renderExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewRenderExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestRenderActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantQuery  map[string]string
		wantBody   map[string]any
	}{
		{action: "render.get_current_user", wantPath: "/users"},
		{action: "render.list_workspaces", input: map[string]any{"name": []any{"acme"}, "limit": float64(5)}, wantPath: "/owners", wantQuery: map[string]string{"name": "acme", "limit": "5"}},
		{action: "render.list_services", input: map[string]any{"type": []any{"web_service"}, "includePreviews": true}, wantPath: "/services", wantQuery: map[string]string{"type": "web_service", "includePreviews": "true"}},
		{action: "render.get_service", input: map[string]any{"serviceId": "srv-1"}, wantPath: "/services/srv-1"},
		{action: "render.list_deploys", input: map[string]any{"serviceId": "srv-1", "status": []any{"live", "build_failed"}}, wantPath: "/services/srv-1/deploys", wantQuery: map[string]string{"status": "live,build_failed"}},
		{action: "render.trigger_deploy", input: map[string]any{"serviceId": "srv-1", "clearCache": true}, wantMethod: http.MethodPost, wantPath: "/services/srv-1/deploys", wantBody: map[string]any{"clearCache": "clear"}},
		{action: "render.rollback_deploy", input: map[string]any{"serviceId": "srv-1", "deployId": "dep-1"}, wantMethod: http.MethodPost, wantPath: "/services/srv-1/rollback", wantBody: map[string]any{"deployId": "dep-1"}},
		{action: "render.restart_service", input: map[string]any{"serviceId": "srv-1"}, wantMethod: http.MethodPost, wantPath: "/services/srv-1/restart"},
		{action: "render.suspend_service", input: map[string]any{"serviceId": "srv-1"}, wantMethod: http.MethodPost, wantPath: "/services/srv-1/suspend"},
		{action: "render.resume_service", input: map[string]any{"serviceId": "srv-1"}, wantMethod: http.MethodPost, wantPath: "/services/srv-1/resume"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			method := tc.wantMethod
			if method == "" {
				method = http.MethodGet
			}
			executor := newRenderTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != method || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, method, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer render-secret" {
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
				if strings.HasSuffix(tc.wantPath, "/restart") || strings.HasSuffix(tc.wantPath, "/suspend") || strings.HasSuffix(tc.wantPath, "/resume") {
					w.WriteHeader(http.StatusNoContent)
					return
				}
				if strings.HasPrefix(tc.wantPath, "/owners") || strings.HasSuffix(tc.wantPath, "/deploys") && method == http.MethodGet || tc.wantPath == "/services" {
					_, _ = w.Write([]byte(`[{"cursor":"c1","service":{"id":"srv-1"},"owner":{"id":"o1"},"deploy":{"id":"d1"}}]`))
					return
				}
				_, _ = w.Write([]byte(`{"id":"srv-1"}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: renderTestCredentials, Input: tc.input,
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

func TestRenderValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newRenderTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"render-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "render.get_current_user", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "render.get_service", Credentials: renderTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "render.trigger_deploy", Credentials: renderTestCredentials, Input: map[string]any{"serviceId": "s", "deployMode": "main", "clearCache": true}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "render.get_current_user", Credentials: renderTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "render-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "render.unknown", Credentials: renderTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
