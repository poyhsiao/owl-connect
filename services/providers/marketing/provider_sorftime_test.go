package marketing

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const sorftimeTestCredentials = `{"apiKey":"sorftime-secret"}`

func newSorftimeTestExecutor(t *testing.T, handler http.HandlerFunc) *sorftimeExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSorftimeExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL+"/api/"
	return executor
}

func TestSorftimeActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantPath   string
		wantDomain string
		wantBody   map[string]any
		response   string
	}{
		{action: "sorftime.get_product_details", input: map[string]any{"asin": " b0abc "},
			wantPath: "/api/ProductRequest", wantDomain: "1", wantBody: map[string]any{"ASIN": "B0ABC"},
			response: `{"Code":0,"Data":{"asin":"B0ABC"},"RequestLeft":100}`},
		{action: "sorftime.get_credit_balance", wantPath: "/api/CoinQuery", wantDomain: "1",
			response: `{"Code":0,"Data":{"coins":50}}`},
		{action: "sorftime.get_request_usage", wantPath: "/api/RequestStreamMonth", wantDomain: "1",
			response: `{"Code":0,"RequestLeft":42}`},
		{action: "sorftime.search_products", input: map[string]any{"keyword": "lamp", "price_min": 10, "price_max": 20},
			wantPath: "/api/ProductSearch", wantDomain: "1", wantBody: map[string]any{"Keyword": "lamp", "PriceRangeMin": float64(10)},
			response: `{"Code":0,"Data":[]}`},
		{action: "sorftime.get_walmart_product_details", input: map[string]any{"product_id": "W1"},
			wantPath: "/api/ProductRequest", wantDomain: "21", wantBody: map[string]any{"productId": "W1"},
			response: `{"Code":0,"Data":{"productId":"W1"}}`},
		{action: "sorftime.search_keywords", input: map[string]any{"keyword": "shoe"},
			wantPath: "/api/KeywordQuery", wantDomain: "1", response: `{"Code":0,"Data":[]}`},
		{action: "sorftime.list_credit_usage", input: map[string]any{"platform": "amazon",
			"query_start_date": "2026-01-01", "query_end_date": "2026-01-05"},
			wantPath: "/api/CoinStream", wantDomain: "1", response: `{"Code":0,"Data":[]}`},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newSorftimeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want POST %s", r.Method, r.URL.Path, tc.wantPath)
				}
				if got := r.URL.Query().Get("domain"); got != tc.wantDomain {
					t.Errorf("domain = %q, want %q", got, tc.wantDomain)
				}
				if got := r.Header.Get("authorization"); got != "BasicAuth sorftime-secret" {
					t.Errorf("authorization = %q", got)
				}
				if got := r.Header.Get("browser"); got != "Cli" {
					t.Errorf("browser = %q", got)
				}
				var body map[string]any
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Errorf("decode body: %v", err)
				}
				for key, want := range tc.wantBody {
					if body[key] != want {
						t.Errorf("body[%s] = %v, want %v", key, body[key], want)
					}
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: sorftimeTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			result, ok := out.(map[string]any)
			if !ok {
				t.Fatalf("output = %T, want object", out)
			}
			if code, ok := result["Code"].(int); !ok || code != 0 {
				t.Fatalf("Code = %v", result["Code"])
			}
		})
	}
}

func TestSorftimeCompressedResponse(t *testing.T) {
	t.Parallel()

	var compressed bytes.Buffer
	gz := gzip.NewWriter(&compressed)
	_, _ = gz.Write([]byte(`{"Code":0,"Data":{"ok":true}}`))
	_ = gz.Close()
	encoded := base64.StdEncoding.EncodeToString(compressed.Bytes())
	payload, _ := json.Marshal(encoded)

	executor := newSorftimeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(payload)
	})
	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "sorftime.get_credit_balance", Credentials: sorftimeTestCredentials,
	})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	result, ok := out.(map[string]any)
	if !ok {
		t.Fatalf("output = %T, want object", out)
	}
	data, ok := result["Data"].(map[string]any)
	if !ok || data["ok"] != true {
		t.Fatalf("compressed payload not decoded: %#v", result)
	}
}

func TestSorftimeValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newSorftimeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"Message":"invalid sorftime-secret"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sorftime.get_credit_balance", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sorftime.get_product_details",
		Credentials: sorftimeTestCredentials, Input: map[string]any{"query_trend_end_date": "2026-01-01"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sorftime.search_products",
		Credentials: sorftimeTestCredentials, Input: map[string]any{"price_min": 30, "price_max": 10}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sorftime.unknown", Credentials: sorftimeTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sorftime.get_credit_balance", Credentials: sorftimeTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "sorftime-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}

	business := newSorftimeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"Code":10,"Message":"invalid sorftime-secret parameter"}`))
	})
	_, err = business.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sorftime.get_credit_balance", Credentials: sorftimeTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	if strings.Contains(err.Error(), "sorftime-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked in business error: %v", err)
	}

	limited := newSorftimeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"Message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sorftime.get_credit_balance", Credentials: sorftimeTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
