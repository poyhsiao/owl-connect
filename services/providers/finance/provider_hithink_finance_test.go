package finance

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"

	"app/models"
	"app/services/contract"
	"app/services/providers/providertest"
)

func TestHithinkFinanceCatalogActionsAreSupported(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("../../../services/catalog/hithink_finance.json")
	if err != nil {
		t.Fatal(err)
	}
	var catalog struct {
		Actions []struct{ Name string } `json:"actions"`
	}
	if err := json.Unmarshal(raw, &catalog); err != nil {
		t.Fatal(err)
	}
	if len(catalog.Actions) != 59 {
		t.Fatalf("catalog actions = %d, want 59", len(catalog.Actions))
	}
	for _, action := range catalog.Actions {
		if _, ok := hithinkFinanceActionSpecs[action.Name]; !ok {
			if _, isDump := hithinkFinanceDumpActions[action.Name]; !isDump {
				t.Errorf("action %s has no Go handler", action.Name)
			}
		}
	}
	for name := range hithinkFinanceActionSpecs {
		found := false
		for _, action := range catalog.Actions {
			if action.Name == name {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("handler %s is not in the catalog", name)
		}
	}
}

func TestHithinkFinanceActionsAndValidation(t *testing.T) {
	t.Parallel()
	const secret = "ths-secret"
	seen := map[string]url.Values{}
	var dumpHits int
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("X-API-KEY"); got != secret {
			t.Errorf("x-api-key = %q", got)
		}
		seen[r.URL.Path] = r.URL.Query()
		if strings.Contains(r.URL.Path, "/api/dump/") {
			dumpHits++
			_, _ = w.Write([]byte(`{"code":0,"data":{"presigned_url":"` + r.Host + `/dump.parquet","presigned_url_expires_at":"2027-01-01T00:00:00Z"}}`))
			return
		}
		if r.URL.Path == "/api/meta/tickers/search" && r.URL.Query().Get("q") == "bad" {
			_, _ = w.Write([]byte(`{"code":4001,"message":"Global request rate limit exceeded","request_id":"rid-1"}`))
			return
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"items":[{"symbol":"600519.SH"}]}}`))
	})
	executor := NewHithinkFinanceExecutor(nil)
	executor.baseURL = server.URL
	creds := `{"apiKey":"` + secret + `"}`

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "hithink_finance.search_tickers", Credentials: creds,
		Input: map[string]any{"query": "600519", "assetTypes": []any{"stock", "index"}, "limit": 5},
	})
	if err != nil {
		t.Fatalf("search_tickers: %v", err)
	}
	if items, ok := out.(map[string]any)["items"].([]any); !ok || len(items) != 1 {
		t.Fatalf("out = %#v", out)
	}
	if seen["/api/meta/tickers/search"].Get("asset_type") != "stock,index" || seen["/api/meta/tickers/search"].Get("limit") != "5" {
		t.Fatalf("query = %v", seen["/api/meta/tickers/search"])
	}

	for _, tc := range []struct {
		action string
		input  map[string]any
		path   string
	}{
		{"hithink_finance.get_stock_history", map[string]any{"thscode": "600519.SH", "startTimeMs": 1, "endTimeMs": 2}, "/api/a-share/prices/historical"},
		{"hithink_finance.get_fund_nav", map[string]any{"fundType": "open", "thscode": "000001", "navTypes": []any{"unit", "adj"}}, "/api/fund/performance/nav"},
		{"hithink_finance.get_fund_manager_performance", map[string]any{"managerId": "m1", "range": "1y"}, "/api/fund/managers/performance"},
		{"hithink_finance.list_limit_up_stocks", map[string]any{"page": 1, "size": 20}, "/api/a-share/special-data/limit-up-pool"},
		{"hithink_finance.list_trading_days", map[string]any{}, "/api/a-share/calendar/trading-days"},
	} {
		if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: creds, Input: tc.input,
		}); err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if _, ok := seen[tc.path]; !ok {
			t.Errorf("%s did not hit %s", tc.action, tc.path)
		}
	}
	if seen["/api/fund/performance/nav"].Get("nav_type") != "unit,adj" {
		t.Fatalf("nav query = %v", seen["/api/fund/performance/nav"])
	}
	if seen["/api/a-share/prices/historical"].Get("interval") != "1d" {
		t.Fatalf("history query = %v", seen["/api/a-share/prices/historical"])
	}

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"hithink_finance.get_stock_history", map[string]any{"thscode": "600519.SH"}},
		{"hithink_finance.get_fund_profile", map[string]any{"fundType": "open"}},
		{"hithink_finance.get_valuation_snapshot", map[string]any{"thscodes": []any{}}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: creds, Input: tc.input,
		})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "hithink_finance.list_trading_days"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "hithink_finance.unknown", Credentials: creds})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "hithink_finance.search_tickers", Credentials: creds, Input: map[string]any{"query": "bad"},
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
	if !strings.Contains(err.Error(), "request_id: rid-1") {
		t.Fatalf("missing request id: %v", err)
	}
	if dumpHits != 0 {
		t.Fatalf("unexpected dump calls")
	}
}

func TestHithinkFinanceErrorCodesAndSecretRedaction(t *testing.T) {
	t.Parallel()
	const secret = "ths-echo-secret"
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"code":2001,"message":"Invalid ` + secret + `"}`))
	})
	executor := NewHithinkFinanceExecutor(nil)
	executor.baseURL = server.URL
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "hithink_finance.list_trading_days", Credentials: `{"apiKey":"` + secret + `"}`,
	})
	providertest.RequireRuntimeStatus(t, err, "credential_expired", http.StatusUnauthorized)
	if strings.Contains(err.Error(), secret) {
		t.Fatalf("secret leaked: %v", err)
	}

	server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"code":0,"data":null}`))
	})
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "hithink_finance.list_trading_days", Credentials: `{"apiKey":"` + secret + `"}`,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
}

func TestHithinkFinanceMarketDumpExport(t *testing.T) {
	t.Setenv("OOMOL_CONNECT_ALLOW_PRIVATE_NETWORK", "true")
	var uploadName string
	upload := func(_ context.Context, _ *models.RuntimeToken, filename string, body []byte, mimeType string) (*models.FileRecord, error) {
		uploadName = filename
		if mimeType != hithinkFinanceParquetMime || string(body[:4]) != "PAR1" {
			t.Fatalf("upload body = %q mime = %q", body[:4], mimeType)
		}
		return &models.FileRecord{ID: 42, Filename: filename}, nil
	}
	parquetServer := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		// PAR1 + body + 4-byte little-endian metadata length (8) + PAR1.
		_, _ = w.Write([]byte("PAR1abcdefgh\x08\x00\x00\x00PAR1"))
	}))
	t.Cleanup(parquetServer.Close)
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"code":0,"data":{"presigned_url":"` + parquetServer.URL + `/parquet","presigned_url_expires_at":"2027-01-01T00:00:00Z"}}`))
	})
	executor := NewHithinkFinanceExecutor(upload)
	executor.client = parquetServer.Client()
	executor.baseURL = server.URL
	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "hithink_finance.export_recent_market_daily_history",
		Credentials: `{"apiKey":"key"}`,
	})
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	if uploadName != "tonghuashun-a-share-daily-k-10d.parquet" {
		t.Fatalf("uploadName = %q", uploadName)
	}
	file := out.(map[string]any)["file"].(map[string]any)
	if file["downloadUrl"] != "/v1/files/42" {
		t.Fatalf("file = %#v", file)
	}
}
