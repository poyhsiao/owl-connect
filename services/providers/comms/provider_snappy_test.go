package comms

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const snappyTestCredentials = `{"apiKey":"snappy-secret"}`

func newSnappyTestExecutor(t *testing.T, handler http.HandlerFunc) *snappyExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSnappyExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestSnappyActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action   string
		input    map[string]any
		wantPath string
	}{
		{action: "snappy.list_accounts", wantPath: "/v3/accounts"},
		{action: "snappy.list_collections", wantPath: "/v3/collections"},
		{action: "snappy.get_collection", input: map[string]any{"collectionId": "c1"}, wantPath: "/v3/collections/c1"},
		{action: "snappy.list_collection_products", input: map[string]any{"collectionId": "c1"}, wantPath: "/v3/collections/c1/products"},
		{action: "snappy.list_products", wantPath: "/v3/products"},
		{action: "snappy.get_product", input: map[string]any{"productId": "p1"}, wantPath: "/v3/products/p1"},
		{action: "snappy.list_product_variants", input: map[string]any{"productId": "p1"}, wantPath: "/v3/products/p1/variants"},
		{action: "snappy.get_variant", input: map[string]any{"variantId": "v1"}, wantPath: "/v3/variants/v1"},
		{action: "snappy.get_variant_availability", input: map[string]any{"variantId": "v1"}, wantPath: "/v3/variants/v1/availability"},
		{action: "snappy.list_product_tags", wantPath: "/v3/product-tags"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newSnappyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != tc.wantPath {
					t.Errorf("path = %s, want %s", r.URL.Path, tc.wantPath)
				}
				if got := r.Header.Get("X-Api-Key"); got != "snappy-secret" {
					t.Errorf("X-Api-Key = %q", got)
				}
				if got := r.Header.Get("Snappy-Account-Id"); got != "a1" {
					t.Errorf("Snappy-Account-Id = %q", got)
				}
				_, _ = w.Write([]byte(`{"data":[{"id":"x1"}],"links":{"next":null}}`))
			})
			input := map[string]any{"accountId": "a1"}
			for k, v := range tc.input {
				input[k] = v
			}
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: snappyTestCredentials, Input: input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			result, ok := out.(map[string]any)
			if !ok {
				t.Fatalf("output = %T, want object", out)
			}
			if _, ok := result["data"]; !ok {
				t.Fatalf("missing data in %#v", result)
			}
		})
	}
}

func TestSnappyValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newSnappyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"errorCode":"BAD","message":"invalid snappy-secret"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "snappy.list_accounts", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "snappy.get_product", Credentials: snappyTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "snappy.unknown", Credentials: snappyTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "snappy.list_accounts", Credentials: snappyTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadRequest)
	if strings.Contains(err.Error(), "snappy-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}

	limited := newSnappyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "snappy.list_accounts", Credentials: snappyTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
