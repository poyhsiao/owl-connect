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

func TestKeepaExecutorActions(t *testing.T) {
	t.Parallel()
	const key = "keepa-secret-456"
	var requests []string
	status := http.StatusOK
	body := `{"tokensLeft":99,"timestamp":12345}`
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		requests = append(requests, r.Method+" "+r.URL.RequestURI()+" "+string(raw))
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})

	executor := NewKeepaExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	ctx := context.Background()
	credentials := `{"apiKey":"` + key + `"}`

	out, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "keepa.get_token_status", Credentials: credentials})
	if err != nil {
		t.Fatalf("get_token_status: %v", err)
	}
	if meta := out.(map[string]any)["meta"].(map[string]any); meta["tokensLeft"] != float64(99) {
		t.Fatalf("out = %#v", out)
	}
	if requests[0] != "GET /token?key="+key+" " {
		t.Fatalf("token request = %q", requests[0])
	}

	body = `{"products":[{"asin":"B001","title":"Widget"}],"tokensLeft":98}`
	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "keepa.get_product_snapshot", Credentials: credentials,
		Input: map[string]any{"marketplace": "US", "asins": []any{"B001"}},
	})
	if err != nil {
		t.Fatalf("get_product_snapshot: %v", err)
	}
	if record := out.(map[string]any); record["marketplace"] != "US" || len(record["products"].([]any)) != 1 {
		t.Fatalf("out = %#v", out)
	}
	if !strings.Contains(requests[1], "/product?asin=B001&domain=1") || !strings.Contains(requests[1], "history=0") {
		t.Fatalf("snapshot request = %q", requests[1])
	}

	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "keepa.get_product_history", Credentials: credentials,
		Input: map[string]any{"marketplace": "US", "asins": []any{"B001"}, "days": float64(30)},
	}); err != nil {
		t.Fatalf("get_product_history: %v", err)
	}
	if !strings.Contains(requests[2], "days=30") || !strings.Contains(requests[2], "history=1") {
		t.Fatalf("history request = %q", requests[2])
	}

	body = `{"asinList":["B001"],"totalResults":1}`
	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "keepa.find_products", Credentials: credentials,
		Input: map[string]any{"marketplace": "US", "filters": map[string]any{"title": "widget"}},
	})
	if err != nil {
		t.Fatalf("find_products: %v", err)
	}
	if record := out.(map[string]any); len(record["asins"].([]any)) != 1 {
		t.Fatalf("out = %#v", out)
	}
	if !strings.Contains(requests[3], "domain=1") || !strings.Contains(requests[3], "selection=") {
		t.Fatalf("find_products request = %q", requests[3])
	}

	body = `{"categories":{"123":"Electronics"},"categoryParents":{}}`
	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "keepa.search_categories", Credentials: credentials,
		Input: map[string]any{"marketplace": "US", "term": "phone"},
	})
	if err != nil {
		t.Fatalf("search_categories: %v", err)
	}
	if record := out.(map[string]any); record["categories"].(map[string]any)["123"] != "Electronics" {
		t.Fatalf("out = %#v", out)
	}

	body = `{"bestSellersList":{"categoryId":123,"asinList":["B001"]}}`
	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "keepa.get_best_sellers", Credentials: credentials,
		Input: map[string]any{"marketplace": "US", "category": float64(123)},
	})
	if err != nil {
		t.Fatalf("get_best_sellers: %v", err)
	}
	if record := out.(map[string]any); len(record["asins"].([]any)) != 1 {
		t.Fatalf("out = %#v", out)
	}

	body = `{"deals":{"dr":[{"asin":"B001"}],"categoryIds":[123],"categoryNames":["Tech"],"categoryCount":[2]}}`
	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "keepa.find_deals", Credentials: credentials,
		Input: map[string]any{"marketplace": "US", "priceType": "AMAZON"},
	})
	if err != nil {
		t.Fatalf("find_deals: %v", err)
	}
	if record := out.(map[string]any); len(record["deals"].([]any)) != 1 {
		t.Fatalf("out = %#v", out)
	}
	if !strings.Contains(requests[6], `POST /deal?key=`+key+` `) || !strings.Contains(requests[6], `"priceTypes":[0]`) {
		t.Fatalf("find_deals request = %q", requests[6])
	}

	body = `{"sellers":{"A1":{"sellerName":"Acme"}}}`
	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "keepa.get_seller_snapshot", Credentials: credentials,
		Input: map[string]any{"marketplace": "US", "sellerIds": []any{"A1"}},
	})
	if err != nil {
		t.Fatalf("get_seller_snapshot: %v", err)
	}
	if record := out.(map[string]any); len(record["sellers"].([]any)) != 1 {
		t.Fatalf("out = %#v", out)
	}

	body = `{"products":[{"asin":"B001"}],"asinList":["B001"]}`
	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "keepa.search_products", Credentials: credentials,
		Input: map[string]any{"marketplace": "US", "term": "widget", "asinsOnly": true},
	}); err != nil {
		t.Fatalf("search_products: %v", err)
	}

	body = `{"categories":{"0":"Root"},"categoryParents":{}}`
	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "keepa.lookup_categories", Credentials: credentials,
		Input: map[string]any{"marketplace": "US", "categoryIds": []any{float64(0)}},
	}); err != nil {
		t.Fatalf("lookup_categories: %v", err)
	}

	body = `{"sellerIdList":["A1"]}`
	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "keepa.find_sellers", Credentials: credentials,
		Input: map[string]any{"marketplace": "US", "filters": map[string]any{"sellerName": "Acme"}},
	}); err != nil {
		t.Fatalf("find_sellers: %v", err)
	}
	if !strings.Contains(requests[10], "POST /sellerquery?domain=1&key=") {
		t.Fatalf("find_sellers request = %q", requests[10])
	}

	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "keepa.get_most_rated_sellers", Credentials: credentials, Input: map[string]any{"marketplace": "US"},
	}); err != nil {
		t.Fatalf("get_most_rated_sellers: %v", err)
	}

	body = `{"sellers":{"A1":{"asinList":["B001"],"asinListLastSeen":[123]}}}`
	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "keepa.get_seller_storefront", Credentials: credentials,
		Input: map[string]any{"marketplace": "US", "sellerId": "A1"},
	}); err != nil {
		t.Fatalf("get_seller_storefront: %v", err)
	}

	body = `{"lightningDeals":[{"asin":"B001"}]}`
	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "keepa.get_lightning_deal", Credentials: credentials,
		Input: map[string]any{"marketplace": "US", "asin": "B001"},
	}); err != nil {
		t.Fatalf("get_lightning_deal: %v", err)
	}
	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "keepa.list_lightning_deals", Credentials: credentials, Input: map[string]any{"marketplace": "US"},
	}); err != nil {
		t.Fatalf("list_lightning_deals: %v", err)
	}

	_, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "keepa.get_product_snapshot", Credentials: credentials,
		Input: map[string]any{"marketplace": "US"},
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "keepa.get_token_status", Credentials: "{}"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "keepa.unknown", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	status, body = http.StatusTooManyRequests, `{"error":{"message":"tokens exhausted"}}`
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "keepa.get_token_status", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "rate_limited")

	status, body = http.StatusUnauthorized, `{"error":{"message":"bad `+key+`"}}`
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "keepa.get_token_status", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if err != nil && strings.Contains(err.Error(), key) {
		t.Fatalf("secret leaked: %v", err)
	}
}
