package marketing

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const renderformTestCredentials = `{"apiKey":"renderform-secret"}`

func newRenderformTestExecutor(t *testing.T, handler http.HandlerFunc) *renderformExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewRenderformExecutor()
	executor.client, executor.baseURL, executor.openAPIBase = server.Client(), server.URL, server.URL
	return executor
}

func TestRenderformActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantQuery  map[string]string
		wantBody   map[string]any
	}{
		{action: "renderform.get_usage", wantPath: "/api/v1/usage"},
		{action: "renderform.list_templates", input: map[string]any{"name": "poster", "page": float64(1), "tags": []any{"social", "ad"}}, wantPath: "/api/v2/my-templates", wantQuery: map[string]string{"name": "poster", "page": "1", "tags": "social,ad"}},
		{action: "renderform.get_template", input: map[string]any{"templateId": "t1"}, wantPath: "/api/v2/my-templates/t1"},
		{action: "renderform.render_image", input: map[string]any{"template": "t1", "data": map[string]any{"title": "Hi"}, "width": float64(800)}, wantMethod: http.MethodPost, wantPath: "/api/v2/render", wantBody: map[string]any{"template": "t1", "width": float64(800)}},
		{action: "renderform.list_results", input: map[string]any{"page": float64(2)}, wantPath: "/api/v2/results", wantQuery: map[string]string{"page": "2"}},
		{action: "renderform.take_screenshot", input: map[string]any{"url": "https://example.com", "width": float64(1280), "height": float64(720)}, wantMethod: http.MethodPost, wantPath: "/api/v1/screenshots", wantBody: map[string]any{"url": "https://example.com", "width": float64(1280), "height": float64(720)}},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			method := tc.wantMethod
			if method == "" {
				method = http.MethodGet
			}
			executor := newRenderformTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != method || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, method, tc.wantPath)
				}
				if got := r.Header.Get("x-api-key"); got != "renderform-secret" {
					t.Errorf("x-api-key = %q", got)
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
				switch tc.action {
				case "renderform.get_usage":
					_, _ = w.Write([]byte(`{"identifier":"user-1","credits":{"used":3,"total":10},"uploads":{"used":1,"total":5}}`))
				case "renderform.get_template":
					_, _ = w.Write([]byte(`{"identifier":"t1","name":"Poster","tags":["social"]}`))
				case "renderform.list_templates":
					_, _ = w.Write([]byte(`{"items":[{"identifier":"t1","name":"Poster"}],"number":0,"size":1}`))
				case "renderform.list_results":
					_, _ = w.Write([]byte(`{"content":[{"identifier":"r1","href":"https://cdn.example.com/r1.png"}],"number":1,"size":1}`))
				default:
					_, _ = w.Write([]byte(`{"requestId":"req-1","href":"https://api.renderform.io/requests/req-1"}`))
				}
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: renderformTestCredentials, Input: tc.input,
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

func TestRenderformValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newRenderformTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"msg":"renderform-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "renderform.get_usage", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "renderform.get_template", Credentials: renderformTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "renderform.take_screenshot", Credentials: renderformTestCredentials, Input: map[string]any{"url": "https://example.com", "width": float64(100)}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "renderform.get_usage", Credentials: renderformTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "renderform-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "renderform.unknown", Credentials: renderformTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
