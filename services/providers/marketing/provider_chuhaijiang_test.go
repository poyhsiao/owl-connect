package marketing

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func chuhaijiangTestExecutor(t *testing.T, handler http.HandlerFunc) *chuhaijiangExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewChuhaijiangExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func chuhaijiangExecute(executor *chuhaijiangExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestChuhaijiangExecutorSearchProducts(t *testing.T) {
	t.Parallel()
	var lastPath string
	var lastQuery url.Values
	var lastHeader http.Header
	executor := chuhaijiangTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		lastPath, lastQuery, lastHeader = r.URL.Path, r.URL.Query(), r.Header.Clone()
		_, _ = io.WriteString(w, `{"data":{"items":[{"id":"p1"},{"id":"p2"}],"total_count":2},"request_id":"req-1","usage":{"credits_cost":1,"credits_balance":9}}`)
	})

	out, err := chuhaijiangExecute(executor, "chuhaijiang.search_products", map[string]any{
		"country":        "us",
		"keyword":        "lamp",
		"page":           float64(2),
		"sort_field":     "price",
		"sort_direction": "asc",
	}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if lastPath != "/open/v1/products/search" {
		t.Fatalf("path = %s", lastPath)
	}
	if lastHeader.Get("X-API-Key") != "secret" {
		t.Fatalf("header = %v", lastHeader)
	}
	if lastQuery.Get("country") != "us" || lastQuery.Get("keyword") != "lamp" || lastQuery.Get("page") != "2" {
		t.Fatalf("query = %v", lastQuery)
	}
	if lastQuery.Get("sort") != "price:asc" || lastQuery.Has("sort_field") || lastQuery.Has("sort_direction") {
		t.Fatalf("sort = %v", lastQuery)
	}
	result := out.(map[string]any)
	if result["requestId"] != "req-1" || result["totalCount"] != float64(2) {
		t.Fatalf("output = %#v", out)
	}
	usage := result["usage"].(map[string]any)
	if usage["creditsBalance"] != float64(9) {
		t.Fatalf("usage = %#v", usage)
	}
}

func TestChuhaijiangExecutorGetProduct(t *testing.T) {
	t.Parallel()
	executor := chuhaijiangTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/open/v1/products/p1" || r.URL.Query().Get("include") != "core,channel" {
			t.Errorf("path = %s query = %v", r.URL.Path, r.URL.Query())
		}
		_, _ = io.WriteString(w, `{"data":{"items":[{"id":"p1"}]},"request_id":"req-2"}`)
	})

	out, err := chuhaijiangExecute(executor, "chuhaijiang.get_product", map[string]any{
		"product_id": "p1",
		"country":    "us",
		"include":    []any{"core", "channel"},
	}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	result := out.(map[string]any)
	product := result["product"].(map[string]any)
	if product["id"] != "p1" || result["requestId"] != "req-2" {
		t.Fatalf("output = %#v", out)
	}
	if _, ok := result["usage"]; ok {
		t.Fatalf("usage present without upstream usage: %#v", result)
	}
}

func TestChuhaijiangExecutorInputValidation(t *testing.T) {
	t.Parallel()
	executor := chuhaijiangTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	_, err := chuhaijiangExecute(executor, "chuhaijiang.get_product", map[string]any{}, `{"apiKey":"secret"}`)
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = chuhaijiangExecute(executor, "chuhaijiang.search_products", map[string]any{
		"country":        "us",
		"sort_direction": "asc",
	}, `{"apiKey":"secret"}`)
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = chuhaijiangExecute(executor, "chuhaijiang.unknown", map[string]any{}, `{"apiKey":"secret"}`)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestChuhaijiangExecutorUpstreamErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		status int
		body   string
		code   string
	}{
		{"server error", http.StatusInternalServerError, `{}`, "provider_error"},
		{"rate limited", http.StatusTooManyRequests, `{}`, "rate_limited"},
		{"invalid payload", http.StatusOK, `{"data":{}}`, "provider_error"},
		{"empty payload", http.StatusOK, ``, "provider_error"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := chuhaijiangTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})

			_, err := chuhaijiangExecute(executor, "chuhaijiang.list_product_creators", map[string]any{
				"product_id": "p1",
				"country":    "us",
			}, `{"apiKey":"secret"}`)
			providertest.AssertRuntimeCode(t, err, test.code)
		})
	}
}

func TestChuhaijiangExecutorCredentialValidation(t *testing.T) {
	t.Parallel()
	executor := chuhaijiangTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":"  "}`} {
		_, err := chuhaijiangExecute(executor, "chuhaijiang.search_products", map[string]any{"country": "us"}, credentials)
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestChuhaijiangProxyCredentialValidation(t *testing.T) {
	t.Parallel()

	_, err := NewChuhaijiangProxy().Proxy(context.Background(), contract.ProxyRequest{Path: "/open/v1/products/search", Credentials: ""})
	providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
}
