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

const shortMenuTestCredentials = `{"apiKey":"shortmenu-secret"}`

func newShortMenuTestExecutor(t *testing.T, handler http.HandlerFunc) *shortMenuExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewShortMenuExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestShortMenuActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		response   string
	}{
		{"short_menu.create_link", map[string]any{"destinationUrl": "https://example.com", "domain": "s.id", "tags": []any{map[string]any{"name": "promo"}}}, http.MethodPost, "/links", `{"id":"l1","createdAt":"2026-01-01","destinationUrl":"https://example.com","slug":"x","domain":{"id":"d1","name":"s.id"},"shortUrl":"https://s.id/x","tags":[{"name":"promo"}]}`},
		{"short_menu.update_link", map[string]any{"id": "l1", "destinationUrl": "https://new.example.com"}, http.MethodPut, "/links/l1", `{"id":"l1","createdAt":"2026-01-01","destinationUrl":"https://new.example.com","slug":"x","domain":{"id":"d1","name":"s.id"},"shortUrl":"https://s.id/x","tags":[]}`},
		{"short_menu.delete_link", map[string]any{"id": "l1"}, http.MethodDelete, "/links/l1", `{"deleted":true}`},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newShortMenuTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.wantMethod || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, tc.wantMethod, tc.wantPath)
				}
				if got := r.Header.Get("x-api-key"); got != "shortmenu-secret" {
					t.Errorf("x-api-key = %q", got)
				}
				if tc.wantMethod != http.MethodDelete {
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("decode body: %v", err)
					}
					if body["destinationUrl"] == nil {
						t.Errorf("missing destinationUrl in body: %v", body)
					}
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: shortMenuTestCredentials, Input: tc.input,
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

func TestShortMenuValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newShortMenuTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"errorDescription":"shortmenu-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "short_menu.create_link", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "short_menu.create_link", Credentials: shortMenuTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "short_menu.delete_link", Credentials: shortMenuTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "short_menu.create_link", Credentials: shortMenuTestCredentials, Input: map[string]any{"destinationUrl": "https://a.com", "domain": "s.id", "tags": []any{"x"}}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "short_menu.create_link", Credentials: shortMenuTestCredentials, Input: map[string]any{"destinationUrl": "https://a.com", "domain": "s.id"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "shortmenu-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "short_menu.unknown", Credentials: shortMenuTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newShortMenuTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"code":"LINK_LIMIT_REACHED","errorDescription":"limit reached"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "short_menu.create_link", Credentials: shortMenuTestCredentials,
		Input: map[string]any{"destinationUrl": "https://a.com", "domain": "s.id"},
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
