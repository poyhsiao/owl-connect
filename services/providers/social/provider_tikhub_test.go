package social

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const tikhubTestCredentials = `{"apiKey":"tikhub-secret"}`

func newTikHubTestExecutor(t *testing.T, handler http.HandlerFunc) *tikhubExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewTikHubExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestTikHubActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action    string
		input     map[string]any
		wantPath  string
		wantQuery map[string]string
	}{
		{action: "tikhub.get_user_daily_usage", wantPath: "/api/v1/tikhub/user/get_user_daily_usage"},
		{action: "tikhub.get_user_info", wantPath: "/api/v1/tikhub/user/get_user_info"},
		{action: "tikhub.get_all_endpoints_info", wantPath: "/api/v1/tikhub/user/get_all_endpoints_info"},
		{action: "tikhub.get_endpoint_info", input: map[string]any{"endpoint": "TikTok.Web.UserDetail"}, wantPath: "/api/v1/tikhub/user/get_endpoint_info", wantQuery: map[string]string{"endpoint": "TikTok.Web.UserDetail"}},
		{action: "tikhub.calculate_price", input: map[string]any{"endpoint": "TikTok.Web.UserDetail", "requestPerDay": float64(3)}, wantPath: "/api/v1/tikhub/user/calculate_price", wantQuery: map[string]string{"endpoint": "TikTok.Web.UserDetail", "request_per_day": "3"}},
		{action: "tikhub.discover_endpoints", input: map[string]any{"limit": float64(10)}, wantPath: "/openapi.json"},
		{action: "tikhub.invoke_endpoint", input: map[string]any{"method": "GET", "path": "/api/v1/tiktok/web/user/detail/{id}", "request": map[string]any{"path": map[string]any{"id": "ada"}, "query": map[string]any{"lang": "en"}}}, wantPath: "/api/v1/tiktok/web/user/detail/ada", wantQuery: map[string]string{"lang": "en"}},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newTikHubTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want GET %s", r.Method, r.URL.Path, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer tikhub-secret" {
					t.Errorf("authorization = %q", got)
				}
				for key, want := range tc.wantQuery {
					if got := r.URL.Query().Get(key); got != want {
						t.Errorf("query[%s] = %q, want %q", key, got, want)
					}
				}
				if tc.action == "tikhub.discover_endpoints" {
					_, _ = w.Write([]byte(`{"openapi":"3.0.0","paths":{"/api/v1/tiktok/web/user/detail":{"get":{"summary":"User detail","operationId":"userDetail","x-category":"TikTok"}}}}`))
					return
				}
				_, _ = w.Write([]byte(`{"code":200,"request_id":"req1","message":"OK","data":{"ok":true}}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: tikhubTestCredentials, Input: tc.input,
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

func TestTikHubValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newTikHubTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"code":401,"message":"tikhub-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tikhub.get_user_info", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tikhub.get_endpoint_info", Credentials: tikhubTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tikhub.invoke_endpoint", Credentials: tikhubTestCredentials, Input: map[string]any{"method": "GET", "path": "/api/v1/tikhub/user/get_user_info"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tikhub.get_user_info", Credentials: tikhubTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "tikhub-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tikhub.unknown", Credentials: tikhubTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
