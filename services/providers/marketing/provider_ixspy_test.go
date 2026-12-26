package marketing

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestIXSPYExecutorActions(t *testing.T) {
	t.Parallel()
	var calls []string
	var auth string
	var lastBody map[string]any
	executor := NewIXSPYExecutor()
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.Path+"?"+r.URL.RawQuery)
		auth = r.Header.Get("Authorization")
		if r.Method == http.MethodPost {
			lastBody = nil
			_ = json.NewDecoder(r.Body).Decode(&lastBody)
		}
		_, _ = io.WriteString(w, `{"error":{"code":0},"credits":100,"data":{"link":"https://cdn.ixspy.com/categories.json","parent_id":0,"count":1,"children":[],"list":[],"page":1,"pages":1,"total":0,"rank_type":"keyword","date_type_list":["daily"],"product_id":123,"store_merchant_id":456,"stat_data":[],"trend_data":[],"start_date":"2024-01-01","end_date":"2024-02-01"}}`)
	})
	executor.client = server.Client()
	executor.baseURL = server.URL

	creds := `{"apiKey":"secret"}`
	actions := []string{
		"get_category_resource", "list_category_children", "search_categories", "search_products",
		"get_product_details", "search_stores", "get_store_details", "get_product_sku_sales",
		"get_product_shipping_stats", "get_product_region_sales", "get_product_trends",
		"get_store_category_distribution", "get_store_region_sales", "get_store_trends",
		"get_product_rank", "get_region_product_rank", "get_store_rank", "get_keyword_rank",
		"list_rank_dates", "research_categories", "get_market_insights",
	}
	for _, action := range actions {
		input := map[string]any{}
		if action == "list_rank_dates" {
			input["rankType"] = "keywordRank"
		}
		if action == "search_categories" {
			input["keyword"] = "shoes"
		}
		if action == "get_product_trends" {
			input["productId"] = "123"
		}
		if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "ixspy." + action, Input: input, Credentials: creds,
		}); err != nil {
			t.Fatalf("%s: %v", action, err)
		}
	}
	if auth != "Bearer secret" || len(calls) != len(actions) || calls[18] != "GET /api/v1/aliexpress/rank-date-list?rank_type=keyword_rank" {
		t.Fatalf("calls=%#v auth=%q", calls, auth)
	}
	if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "ixspy.get_product_rank",
		Input:       map[string]any{"rankType": "normalRank", "priceMin": float64(10)},
		Credentials: creds,
	}); err != nil {
		t.Fatalf("rank mapping: %v", err)
	}
	if lastBody["rank_type"] != "normal_rank" || lastBody["product_price_min"] != float64(10) {
		t.Fatalf("lastBody = %#v", lastBody)
	}
}

func TestIXSPYExecutorValidationAndCredentialErrors(t *testing.T) {
	t.Parallel()
	executor := NewIXSPYExecutor()
	executor.client = providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	}).Client()

	for _, credentials := range []string{"", "not-json", `{}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "ixspy.search_categories", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "ixspy.unknown", Credentials: `{"apiKey":"secret"}`,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestIXSPYExecutorUpstreamErrorsRedactSecret(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name   string
		status int
		body   string
		code   string
	}{
		{"api error", http.StatusOK, `{"error":{"code":10429,"message":"rate limit secret"}}`, "rate_limited"},
		{"server error", http.StatusBadGateway, `{"error":{"code":5024,"message":"quota secret"}}`, "provider_error"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := NewIXSPYExecutor()
			server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})
			executor.client = server.Client()
			executor.baseURL = server.URL

			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "ixspy.search_categories", Input: map[string]any{"keyword": "shoes"},
				Credentials: `{"apiKey":"secret"}`,
			})
			providertest.AssertRuntimeCode(t, err, test.code)
			if strings.Contains(err.Error(), "secret") {
				t.Fatalf("secret leaked: %v", err)
			}
		})
	}
}
