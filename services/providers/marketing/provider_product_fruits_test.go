package marketing

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const productFruitsTestCredentials = `{"apiKey":"pf-secret"}`

func newProductFruitsTestExecutor(t *testing.T, handler http.HandlerFunc) *productFruitsExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewProductFruitsExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestProductFruitsActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		path   string
		query  string
	}{
		{"product_fruits.list_knowledge_base_categories", map[string]any{}, "/v1/knowledgebase/categories", ""},
		{"product_fruits.get_knowledge_base_category", map[string]any{"correlationId": "cat/1"}, "/v1/knowledgebase/categories/cat%2F1", ""},
		{"product_fruits.list_knowledge_base_articles", map[string]any{"correlationCategoryId": "null"}, "/v1/knowledgebase/articles", "correlationCategoryId=null"},
		{"product_fruits.get_knowledge_base_article_content", map[string]any{"correlationId": "a1", "lang": "en", "format": "markdown"}, "/v1/knowledge-base/articles/a1/content/en", "format=markdown"},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			called := false
			executor := newProductFruitsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				called = true
				if r.Method != http.MethodGet || r.URL.EscapedPath() != tc.path || r.URL.RawQuery != tc.query {
					t.Errorf("%s %s?%s, want GET %s?%s", r.Method, r.URL.EscapedPath(), r.URL.RawQuery, tc.path, tc.query)
				}
				if r.Header.Get("Authorization") != "Bearer pf-secret" {
					t.Error("missing Bearer auth")
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"items":[]}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: productFruitsTestCredentials,
			})
			if err != nil || !called || out == nil {
				t.Fatalf("Execute: out=%v err=%v called=%v", out, err, called)
			}
		})
	}
}

func TestProductFruitsValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newProductFruitsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"pf-secret rejected"}`))
	})
	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"product_fruits.get_knowledge_base_category", map[string]any{}},
		{"product_fruits.get_knowledge_base_article_content", map[string]any{"correlationId": "a1"}},
		{"product_fruits.get_knowledge_base_article_content", map[string]any{"lang": "en"}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: productFruitsTestCredentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "product_fruits.list_knowledge_base_categories", Credentials: `bad`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "product_fruits.list_knowledge_base_categories", Credentials: productFruitsTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "pf-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "product_fruits.unknown", Credentials: productFruitsTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
	limited := newProductFruitsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "product_fruits.list_knowledge_base_categories", Credentials: productFruitsTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
