package marketing

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const skioTestCredentials = `{"apiKey":"skio-secret"}`

func newSkioTestExecutor(t *testing.T, handler http.HandlerFunc) *skioExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSkioExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestSkioActions(t *testing.T) {
	t.Parallel()
	var gotPath, gotAuth, gotQuery string
	executor := newSkioTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotAuth, gotQuery = r.URL.Path, r.Header.Get("Authorization"), r.URL.RawQuery
		_, _ = w.Write([]byte(`{"data":[{"id":"1"}],"pageInfo":{"hasNextPage":true,"startCursor":"a","endCursor":"b"}}`))
	})
	for action, path := range map[string]string{
		"skio.list_orders":           "/orders",
		"skio.list_products":         "/products",
		"skio.list_storefront_users": "/storefront-users",
		"skio.list_subscriptions":    "/subscriptions",
	} {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: action, Input: map[string]any{"first": float64(10), "ignored": "no"}, Credentials: skioTestCredentials,
		})
		if err != nil {
			t.Fatalf("%s: %v", action, err)
		}
		if gotPath != path || gotAuth != "API skio-secret" || !strings.Contains(gotQuery, "first=10") || strings.Contains(gotQuery, "ignored") {
			t.Fatalf("%s path=%s auth=%s query=%s", action, gotPath, gotAuth, gotQuery)
		}
		if out.(map[string]any)["pageInfo"].(map[string]any)["endCursor"] != "b" {
			t.Fatalf("out=%#v", out)
		}
	}
}

func TestSkioValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newSkioTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"bad skio-secret"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "skio.list_orders", Credentials: skioTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "skio-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}
	for _, credentials := range []string{"", "not-json", `{"apiKey":" "}`} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "skio.list_orders", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "skio.unknown", Credentials: skioTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
