package finance

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func cryptoApisTestExecutor(t *testing.T, handler http.HandlerFunc) *cryptoApisExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewCryptoApisExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func cryptoApisExecute(executor *cryptoApisExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestCryptoApisExecutorListSupportedAssets(t *testing.T) {
	t.Parallel()
	var path, query, apiKey, version string
	executor := cryptoApisTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		path, query = r.URL.Path, r.URL.RawQuery
		apiKey, version = r.Header.Get("X-API-Key"), r.Header.Get("X-API-Version")
		_, _ = io.WriteString(w, `{"apiVersion":"2024-12-12","requestId":"req-1","data":{"limit":1,"offset":0,"total":1,"items":[{"name":"Bitcoin","originalSymbol":"BTC","referenceId":"btc","symbol":"BTC","type":"crypto","specificData":{}}]}}`)
	})

	out, err := cryptoApisExecute(executor, "crypto_apis.list_supported_assets", map[string]any{
		"type": "crypto", "limit": float64(1),
	}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if path != "/market-data/metadata/assets" || query != "limit=1&type=crypto" {
		t.Fatalf("url = %s?%s", path, query)
	}
	if apiKey != "secret" || version != "2024-12-12" {
		t.Fatalf("apiKey=%q version=%q", apiKey, version)
	}
	if out.(map[string]any)["requestId"] != "req-1" || out.(map[string]any)["limit"] != float64(1) {
		t.Fatalf("output = %#v", out)
	}
}

func TestCryptoApisExecutorItemEndpoints(t *testing.T) {
	t.Parallel()
	var requests []string
	executor := cryptoApisTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.Method+" "+r.URL.RequestURI())
		if strings.Contains(r.URL.Path, "/exchange-rates/") {
			_, _ = io.WriteString(w, `{"apiVersion":"2024-12-12","requestId":"r","data":{"item":{"calculationTimestamp":1,"fromAssetId":"btc","fromAssetSymbol":"BTC","rate":"2","toAssetId":"usd","toAssetSymbol":"USD"}}}`)
			return
		}
		_, _ = io.WriteString(w, `{"apiVersion":"2024-12-12","requestId":"r","data":{"item":{"name":"Bitcoin","originalSymbol":"BTC","referenceId":"btc","symbol":"BTC","type":"crypto","specificData":{}}}}`)
	})
	credentials := `{"apiKey":"secret"}`

	for _, c := range []struct {
		action string
		input  map[string]any
	}{
		{"crypto_apis.get_exchange_rate_by_symbols", map[string]any{"fromAssetSymbol": "BTC", "toAssetSymbol": "USD", "context": "prod"}},
		{"crypto_apis.get_exchange_rate_by_asset_ids", map[string]any{"fromAssetId": "btc", "toAssetId": "usd"}},
		{"crypto_apis.get_asset_details_by_symbol", map[string]any{"assetSymbol": "BTC"}},
		{"crypto_apis.get_asset_details_by_id", map[string]any{"assetId": "btc"}},
	} {
		out, err := cryptoApisExecute(executor, c.action, c.input, credentials)
		if err != nil {
			t.Fatalf("%s: %v", c.action, err)
		}
		item := out.(map[string]any)["item"].(map[string]any)
		if item["symbol"] != "BTC" && item["rate"] != "2" {
			t.Fatalf("%s output = %#v", c.action, out)
		}
	}
	want := "GET /market-data/exchange-rates/by-symbol/BTC/USD?context=prod," +
		"GET /market-data/exchange-rates/by-id/btc/usd," +
		"GET /market-data/assets/by-symbol/BTC," +
		"GET /market-data/assets/by-id/btc"
	if strings.Join(requests, ",") != want {
		t.Fatalf("requests = %q", strings.Join(requests, ","))
	}
}

func TestCryptoApisExecutorInputValidation(t *testing.T) {
	t.Parallel()
	executor := cryptoApisTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	credentials := `{"apiKey":"secret"}`
	for _, c := range []struct {
		action string
		input  map[string]any
	}{
		{"crypto_apis.get_exchange_rate_by_symbols", map[string]any{"fromAssetSymbol": "BTC"}},
		{"crypto_apis.get_exchange_rate_by_symbols", map[string]any{"fromAssetSymbol": "..", "toAssetSymbol": "USD"}},
		{"crypto_apis.get_asset_details_by_id", map[string]any{}},
		{"crypto_apis.list_supported_assets", map[string]any{"type": "stocks"}},
		{"crypto_apis.unknown", nil},
	} {
		_, err := cryptoApisExecute(executor, c.action, c.input, credentials)
		code := "invalid_input"
		if c.action == "crypto_apis.unknown" {
			code = "action_not_found"
		}
		providertest.AssertRuntimeCode(t, err, code)
	}
}

func TestCryptoApisExecutorCredentialValidation(t *testing.T) {
	t.Parallel()
	executor := cryptoApisTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":" "}`} {
		_, err := cryptoApisExecute(executor, "crypto_apis.list_supported_assets", nil, credentials)
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestCryptoApisExecutorUpstreamErrorsAndRedaction(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		status int
		body   string
		code   string
	}{
		{http.StatusTooManyRequests, `{"error":{"message":"slow secret"}}`, "rate_limited"},
		{http.StatusUnauthorized, `{"error":{"code":"invalid_api_key","message":"bad secret"}}`, "provider_error"},
		{http.StatusBadRequest, `{"error":{"message":"invalid"}}`, "provider_error"},
		{http.StatusInternalServerError, `{}`, "provider_error"},
		{http.StatusOK, `not json`, "provider_error"},
	} {
		executor := cryptoApisTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(test.status)
			_, _ = io.WriteString(w, test.body)
		})
		_, err := cryptoApisExecute(executor, "crypto_apis.list_supported_assets", nil, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, test.code)
		if strings.Contains(err.Error(), "secret") {
			t.Fatalf("secret leaked in error: %v", err)
		}
	}
}
