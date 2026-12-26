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

const shopifyPartnerTestCredentials = `{"apiKey":"partner-secret","organizationId":"12345"}`

func newShopifyPartnerTestExecutor(t *testing.T, handler http.HandlerFunc) *shopifyPartnerExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewShopifyPartnerExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestShopifyPartnerActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action   string
		input    map[string]any
		response string
	}{
		{"shopify_partner.get_app", map[string]any{"id": "gid://app/1"}, `{"data":{"app":{"id":"gid://app/1","name":"Owl","apiKey":"k"}}}`},
		{"shopify_partner.list_app_events", map[string]any{"appId": "gid://app/1", "first": 5}, `{"data":{"app":{"id":"gid://app/1","name":"Owl","apiKey":"k","events":{"edges":[{"cursor":"c1","node":{"type":"APP_SUBSCRIPTION","occurredAt":"2026-01-01","app":{"id":"1","name":"Owl","apiKey":"k"},"shop":{"id":"s1","name":"Shop","myshopifyDomain":"s.myshopify.com"}}}],"pageInfo":{"hasNextPage":false}}}}}`},
		{"shopify_partner.list_partner_events", map[string]any{"first": 5}, `{"data":{"events":{"edges":[{"cursor":"c1","node":{"id":"e1","eventType":"APP_CREATED","occurredAt":"2026-01-01","subject":{"__typename":"AppReference","id":"1","name":"Owl"}}}],"pageInfo":{"hasNextPage":true,"startCursor":"c1","endCursor":"c1"}}}}`},
		{"shopify_partner.list_transactions", nil, `{"data":{"transactions":{"edges":[{"cursor":"c1","node":{"__typename":"AppPurchaseOneTime","id":"t1","createdAt":"2026-01-01"}}],"pageInfo":{"hasNextPage":false}}}}`},
		{"shopify_partner.execute_graphql", map[string]any{"query": "query { __typename }"}, `{"data":{"__typename":"QueryRoot"},"extensions":{"cost":{"requestedQueryCost":1}}}`},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newShopifyPartnerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != "/12345/api/"+shopifyPartnerAPIVersion+"/graphql.json" {
					t.Errorf("request = %s %s", r.Method, r.URL.Path)
				}
				if got := r.Header.Get("x-shopify-access-token"); got != "partner-secret" {
					t.Errorf("x-shopify-access-token = %q", got)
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
				ActionID: tc.action, Credentials: shopifyPartnerTestCredentials, Input: tc.input,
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

func TestShopifyPartnerValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newShopifyPartnerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"partner-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "shopify_partner.execute_graphql", Credentials: `bad`, Input: map[string]any{"query": "query { __typename }"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "shopify_partner.get_app", Credentials: `{"apiKey":"partner-secret"}`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "shopify_partner.get_app", Credentials: shopifyPartnerTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "shopify_partner.execute_graphql", Credentials: shopifyPartnerTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "shopify_partner.execute_graphql", Credentials: shopifyPartnerTestCredentials, Input: map[string]any{"query": "query { __typename }"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "partner-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "shopify_partner.unknown", Credentials: shopifyPartnerTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	gqlError := newShopifyPartnerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"errors":[{"message":"partner-secret invalid query"}]}`))
	})
	_, err = gqlError.Execute(context.Background(), contract.ExecuteRequest{ActionID: "shopify_partner.execute_graphql", Credentials: shopifyPartnerTestCredentials, Input: map[string]any{"query": "query { __typename }"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}
}
