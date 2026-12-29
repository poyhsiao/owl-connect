package marketing

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const mktindexTestCredentials = `{"apiKey":"mktindex-secret"}`

func newMktindexTestExecutor(t *testing.T, handler http.HandlerFunc) *mktindexExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewMktindexExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func mktindexTestInput(action string) map[string]any {
	input := map[string]any{
		"platform": "tmall", "categoryId": "c1", "brandId": "b1", "province": "Zhejiang", "city": "Hangzhou",
		"month": "2025-01", "startMonth": "2025-01", "period": "month", "language": "zh",
		"dimension": "category", "ranges": []any{map[string]any{"start": "2025-01", "end": "2025-02"}},
		"attributes": map[string]any{"color": "red"}, "query": "nike",
		"spuId": "s1", "shopId": "s1", "itemId": "i1",
	}
	return input
}

func TestMktindexActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action, path, query string
	}{
		{"mktindex.list_categories", "/cats_tree", "plat=tmall"},
		{"mktindex.get_data_range", "/latesttime", "plat=tmall"},
		{"mktindex.list_subscriptions", "/marked", "isdashboard=false"},
		{"mktindex.get_jd_data_versions", "/platform/tmall/version", ""},
		{"mktindex.search_brands", "/search/nike", ""},
		{"mktindex.list_brand_categories", "/brandcat/platform/tmall/brand/b1/cats", ""},
		{"mktindex.get_market_summary", "/platform/tmall/cats/c1/brands/b1/summary", "lang=zh&start=2025-01"},
		{"mktindex.get_market_trend", "/platform/tmall/cats/c1/brands/b1/trend", "type=month"},
		{"mktindex.list_market_breakdown", "/platform/tmall/cats/c1/brands/b1/list", "page=1&page_size=10&start=2025-01&type=cat"},
		{"mktindex.list_hot_shops", "/platform/tmall/cats/c1/brands/b1/hot_shops", "start=2025-01"},
		{"mktindex.list_hot_items", "/platform/tmall/cats/c1/brands/b1/hot_items", "start=2025-01"},
		{"mktindex.compare_market_periods", "/platform/tmall/cats/c1/brands/b1/compare", "compare_range=2025-01%3A2025-02"},
		{"mktindex.get_comment_trend", "/platform/tmall/cats/c1/brands/b1/comment_trend", "type=month"},
		{"mktindex.get_price_distribution", "/platform/tmall/cats/c1/brands/b1/price_range", "start=2025-01"},
		{"mktindex.list_spus", "/platform/tmall/cats/c1/brands/b1/spu", "start=2025-01"},
		{"mktindex.get_region_market_summary", "/platform/tmall/province/Zhejiang/city/Hangzhou/cats/c1/brands/b1/summary", "lang=zh&start=2025-01"},
		{"mktindex.get_region_market_trend", "/platform/tmall/province/Zhejiang/city/Hangzhou/cats/c1/brands/b1/trend", "type=month"},
		{"mktindex.list_region_market_breakdown", "/platform/tmall/province/Zhejiang/city/Hangzhou/cats/c1/brands/b1/list", "start=2025-01&type=cat"},
		{"mktindex.list_region_hot_shops", "/platform/tmall/province/Zhejiang/city/Hangzhou/cats/c1/brands/b1/hot_shops", "start=2025-01"},
		{"mktindex.list_region_hot_items", "/platform/tmall/province/Zhejiang/city/Hangzhou/cats/c1/brands/b1/hot_items", "start=2025-01"},
		{"mktindex.compare_region_market_periods", "/platform/tmall/province/Zhejiang/city/Hangzhou/cats/c1/brands/b1/compare", "compare_range=2025-01%3A2025-02"},
		{"mktindex.get_platform_sales_trends", "/summary", "start=2025-01&type=month"},
		{"mktindex.get_spu", "/platform/tmall/spu/s1", "start=2025-01"},
		{"mktindex.list_category_attributes", "/platform/tmall/cats/c1/attrtable", "start=2025-01"},
		{"mktindex.list_attribute_performance", "/platform/tmall/cats/c1/attr_top", "start=2025-01&type=couple"},
		{"mktindex.get_attribute_summary", "/platform/tmall/cats/c1/attr_summary", "brandid=b1&start=2025-01"},
		{"mktindex.get_shop_sales_trend", "/shop/sale/trend", "brand_id=b1&cat_id=c1&plat=tmall&start=2025-01&uid=s1"},
		{"mktindex.get_item_sales_trend", "/item/sale/trend", "item_id=i1&plat=tmall&start=2025-01"},
		{"mktindex.get_shop_details", "/shopdetail", "plat=tmall&start=2025-01"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var gotPath, gotQuery, gotKey string
			executor := newMktindexTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				gotPath, gotQuery, gotKey = r.URL.Path, r.URL.RawQuery, r.Header.Get("MOOJING-APIKEY")
				_, _ = io.WriteString(w, `{"status":"ok","result":{"count":1}}`)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: mktindexTestInput(tc.action), Credentials: mktindexTestCredentials,
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if gotPath != tc.path || gotKey != "mktindex-secret" {
				t.Errorf("request = %s?%s key=%q, want path %s", gotPath, gotQuery, gotKey, tc.path)
			}
			for _, pair := range strings.Split(tc.query, "&") {
				if pair == "" {
					continue
				}
				key := strings.SplitN(pair, "=", 2)[0]
				if !strings.Contains(gotQuery, key+"=") {
					t.Errorf("query = %q, missing %s", gotQuery, key)
				}
			}
			payload, ok := out.(map[string]any)
			wantField := "result"
			if tc.action == "mktindex.get_shop_details" {
				wantField = "shops"
			}
			if !ok || payload[wantField] == nil {
				t.Fatalf("payload = %#v", out)
			}
		})
	}
}

func TestMktindexValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newMktindexTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"status":"error","code":-413,"msg":"rate limited mktindex-secret"}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mktindex.list_categories", Input: map[string]any{}, Credentials: mktindexTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mktindex.list_market_breakdown",
		Input:    map[string]any{"dimension": "bogus"}, Credentials: mktindexTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mktindex.list_categories", Credentials: `{}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mktindex.unknown", Credentials: mktindexTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mktindex.list_subscriptions", Credentials: mktindexTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "rate_limited")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "mktindex-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
}
