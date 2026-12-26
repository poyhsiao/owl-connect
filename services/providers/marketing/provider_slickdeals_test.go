package marketing

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const slickdealsTestCredentials = `{"apiKey":"sd-secret"}`

func newSlickdealsTestExecutor(t *testing.T, handler http.HandlerFunc) *slickdealsExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSlickdealsExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestSlickdealsActions(t *testing.T) {
	t.Parallel()
	var gotPath, gotAuth, gotQuery string
	executor := newSlickdealsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotAuth, gotQuery = r.URL.Path, r.Header.Get("Authorization"), r.URL.RawQuery
		if gotPath == "/types" {
			_, _ = w.Write([]byte(`{"couponTypes":["code"],"dealTypes":["hot"]}`))
			return
		}
		if gotPath == "/categories" {
			_, _ = w.Write([]byte(`{"categories":[{"id":1}]}`))
			return
		}
		if gotPath == "/brands" {
			_, _ = w.Write([]byte(`{"brands":[{"id":5}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"deals":[{"id":1}],"coupons":[{"id":2}],"articles":[{"id":3}],"stores":[{"id":4}]}`))
	})

	for _, tc := range []struct {
		action, path string
		input        map[string]any
	}{
		{"slickdeals.list_articles", "/articles", map[string]any{"sortBy": "newest"}},
		{"slickdeals.list_brands", "/brands", nil},
		{"slickdeals.list_categories", "/categories", nil},
		{"slickdeals.list_coupons", "/coupons", map[string]any{"storeId": float64(3)}},
		{"slickdeals.list_deals", "/deals", map[string]any{"includeStoreIds": []any{float64(1), float64(2)}}},
		{"slickdeals.list_stores", "/stores", map[string]any{"country": "US"}},
		{"slickdeals.list_types", "/types", nil},
	} {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: slickdealsTestCredentials,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if gotPath != tc.path || gotAuth != "Bearer sd-secret" {
			t.Fatalf("%s got %s auth=%s", tc.action, gotPath, gotAuth)
		}
		if out == nil {
			t.Fatalf("%s out=nil", tc.action)
		}
		if tc.action == "slickdeals.list_deals" && (!strings.Contains(gotQuery, "includeStoreIds") || !strings.Contains(gotQuery, "=1")) {
			t.Fatalf("query=%s", gotQuery)
		}
	}
}

func TestSlickdealsValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newSlickdealsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"detail":"bad sd-secret"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "slickdeals.list_stores", Input: map[string]any{"storeName": "A", "monetizedOnly": true}, Credentials: slickdealsTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "slickdeals.list_deals", Credentials: slickdealsTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "sd-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}
	for _, credentials := range []string{"", "not-json", `{"apiKey":" "}`} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "slickdeals.list_deals", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "slickdeals.unknown", Credentials: slickdealsTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
