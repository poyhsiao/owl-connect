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

const shopifyStorefrontTestCredentials = `{"apiKey":"storefront-secret","shopDomain":"acme.myshopify.com"}`

func newShopifyStorefrontTestExecutor(t *testing.T, handler http.HandlerFunc) *shopifyStorefrontExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewShopifyStorefrontExecutor()
	executor.client, executor.baseURL, executor.overrideBaseURL = server.Client(), server.URL, true
	return executor
}

const storefrontProduct = `{"id":"gid://p/1","title":"Owl","handle":"owl","priceRange":{"minVariantPrice":{"amount":"10","currencyCode":"USD"},"maxVariantPrice":{"amount":"10","currencyCode":"USD"}}}`
const storefrontCart = `{"id":"gid://c/1","checkoutUrl":"https://acme.myshopify.com/checkout","totalQuantity":1,"cost":{"subtotalAmount":{"amount":"10","currencyCode":"USD"},"totalAmount":{"amount":"10","currencyCode":"USD"}},"lines":{"edges":[{"cursor":"l1","node":{"id":"gid://l/1","quantity":1,"merchandise":{"id":"gid://v/1","title":"Default","sku":"SKU1"}}}],"pageInfo":{"hasNextPage":false,"hasPreviousPage":false}}}`
const storefrontPageInfo = `{"hasNextPage":false,"hasPreviousPage":false,"startCursor":"c1","endCursor":"c1"}`

func TestShopifyStorefrontActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action   string
		input    map[string]any
		response string
	}{
		{"shopify_storefront.get_shop", nil, `{"data":{"shop":{"id":"gid://s/1","name":"Acme","primaryDomain":{"url":"https://acme.com"}}}}`},
		{"shopify_storefront.list_products", map[string]any{"first": 5}, `{"data":{"products":{"edges":[{"cursor":"c1","node":` + storefrontProduct + `}],"pageInfo":` + storefrontPageInfo + `}}}`},
		{"shopify_storefront.get_product", map[string]any{"handle": "owl"}, `{"data":{"product":` + storefrontProduct + `}}`},
		{"shopify_storefront.list_collections", nil, `{"data":{"collections":{"edges":[{"cursor":"c1","node":{"id":"gid://col/1","title":"Sale","handle":"sale"}}],"pageInfo":` + storefrontPageInfo + `}}}`},
		{"shopify_storefront.get_collection", map[string]any{"id": "gid://col/1"}, `{"data":{"collection":{"id":"gid://col/1","title":"Sale","handle":"sale"}}}`},
		{"shopify_storefront.create_cart", map[string]any{"lines": []any{map[string]any{"merchandiseId": "gid://v/1", "quantity": 1}}}, `{"data":{"cartCreate":{"cart":` + storefrontCart + `,"userErrors":[]}}}`},
		{"shopify_storefront.get_cart", map[string]any{"cartId": "gid://c/1"}, `{"data":{"cart":` + storefrontCart + `}}`},
		{"shopify_storefront.add_cart_lines", map[string]any{"cartId": "gid://c/1", "lines": []any{map[string]any{"merchandiseId": "gid://v/1", "quantity": 1}}}, `{"data":{"cartLinesAdd":{"cart":` + storefrontCart + `,"userErrors":[]}}}`},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newShopifyStorefrontTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != "/graphql.json" {
					t.Errorf("request = %s %s", r.Method, r.URL.Path)
				}
				if got := r.Header.Get("x-shopify-storefront-access-token"); got != "storefront-secret" {
					t.Errorf("x-shopify-storefront-access-token = %q", got)
				}
				var body map[string]any
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Errorf("decode body: %v", err)
				}
				if _, ok := body["query"].(string); !ok {
					t.Errorf("missing query in body")
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: shopifyStorefrontTestCredentials, Input: tc.input,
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

func TestShopifyStorefrontValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newShopifyStorefrontTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"storefront-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "shopify_storefront.get_shop", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "shopify_storefront.get_shop", Credentials: `{"apiKey":"storefront-secret","shopDomain":"evil.example.com"}`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "shopify_storefront.get_product", Credentials: shopifyStorefrontTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "shopify_storefront.get_shop", Credentials: shopifyStorefrontTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "storefront-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "shopify_storefront.unknown", Credentials: shopifyStorefrontTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	gqlError := newShopifyStorefrontTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"errors":[{"message":"storefront-secret bad query"}]}`))
	})
	_, err = gqlError.Execute(context.Background(), contract.ExecuteRequest{ActionID: "shopify_storefront.get_shop", Credentials: shopifyStorefrontTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}
}
