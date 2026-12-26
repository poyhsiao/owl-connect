package ai

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const aisaTestCredentials = `{"apiKey":"test-key"}`

func newAisaTestExecutor(t *testing.T, handler http.HandlerFunc) *aisaExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewAisaExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestAisaQueryAction(t *testing.T) {
	t.Parallel()

	var authorization, accept, query string
	executor := newAisaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		authorization, accept, query = r.Header.Get("Authorization"), r.Header.Get("accept"), r.URL.RawQuery
		if r.Method != http.MethodGet || r.URL.Path != "/apis/v1/kalshi/markets" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		_, _ = io.WriteString(w, `{"cursor":"next","markets":[{"ticker":"KX-1"}]}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "aisa.get_kalshi_markets",
		Input:       map[string]any{"limit": 10, "status": "open"},
		Credentials: aisaTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_kalshi_markets: %v", err)
	}
	if authorization != "Bearer test-key" || accept != "application/json" {
		t.Fatalf("headers = authorization %q, accept %q", authorization, accept)
	}
	if query != "limit=10&status=open" {
		t.Fatalf("query = %q", query)
	}
	payload := out.(map[string]any)
	if payload["cursor"] != "next" || len(payload["markets"].([]any)) != 1 {
		t.Fatalf("payload = %#v", payload)
	}
}

func TestAisaBodyArraySnakeCase(t *testing.T) {
	t.Parallel()

	var body any
	executor := newAisaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/apis/v1/dataforseo/dataforseo_labs/google/bulk_keyword_difficulty/live" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode body: %v", err)
		}
		_, _ = io.WriteString(w, `{"tasks":[{"status_code":20000}]}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "aisa.get_dataforseo_labs_bulk_keyword_difficulty",
		Input: map[string]any{
			"keywords":     []any{"alpha", "beta"},
			"languageCode": "en",
		},
		Credentials: aisaTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_dataforseo_labs_bulk_keyword_difficulty: %v", err)
	}
	array, ok := body.([]any)
	if !ok || len(array) != 1 {
		t.Fatalf("body = %#v", body)
	}
	record := array[0].(map[string]any)
	if record["language_code"] != "en" || len(record["keywords"].([]any)) != 2 {
		t.Fatalf("record = %#v", record)
	}
}

func TestAisaAsyncJob(t *testing.T) {
	t.Parallel()

	var idempotencyKey, maxPrice string
	executor := newAisaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/apis/v1/firecrawl/crawl":
			idempotencyKey, maxPrice = r.Header.Get("Idempotency-Key"), r.Header.Get("X-AISA-Max-Price-USD")
			_, _ = io.WriteString(w, `{"id":"task-1","status":"queued"}`)
		case "/apis/v1/firecrawl/crawl/task-1":
			_, _ = io.WriteString(w, `{"id":"task-1","object":"crawl","status":"completed","output":{"pages":2}}`)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "aisa.submit_firecrawl_crawl",
		Input: map[string]any{
			"url":         "https://example.com",
			"limit":       5,
			"maxPriceUsd": "0.25",
		},
		Credentials: aisaTestCredentials,
	})
	if err != nil {
		t.Fatalf("submit_firecrawl_crawl: %v", err)
	}
	if idempotencyKey == "" || maxPrice != "0.25" {
		t.Fatalf("headers = idempotency %q, max price %q", idempotencyKey, maxPrice)
	}
	if out.(map[string]any)["taskId"] != "task-1" {
		t.Fatalf("submit output = %#v", out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "aisa.get_firecrawl_crawl",
		Input:       map[string]any{"taskId": "task-1"},
		Credentials: aisaTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_firecrawl_crawl: %v", err)
	}
	job := out.(map[string]any)
	if job["taskId"] != "task-1" || job["status"] != "completed" {
		t.Fatalf("job = %#v", job)
	}
	if _, ok := job["id"]; ok {
		t.Fatalf("job should not keep id: %#v", job)
	}
	if _, ok := job["object"]; ok {
		t.Fatalf("job should not keep object: %#v", job)
	}
}

func TestAisaSemicolonResponse(t *testing.T) {
	t.Parallel()

	executor := newAisaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if accept := r.Header.Get("accept"); accept != "text/plain, application/json;q=0.9" {
			t.Errorf("accept = %q", accept)
		}
		_, _ = io.WriteString(w, "Database;Domain;Rank;OrganicKeywords;OrganicTraffic;OrganicCost;AdwordsKeywords\nus;example.com;1;2;3;4;5\n")
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "aisa.get_semrush_domain_overview",
		Input:       map[string]any{"domain": "example.com"},
		Credentials: aisaTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_semrush_domain_overview: %v", err)
	}
	report := out.(map[string]any)
	if len(report["columns"].([]string)) != 7 {
		t.Fatalf("columns = %#v", report["columns"])
	}
	rows := report["rows"].([][]string)
	if len(rows) != 1 || rows[0][1] != "example.com" {
		t.Fatalf("rows = %#v", rows)
	}
}

func TestAisaSemicolonEmptyReport(t *testing.T) {
	t.Parallel()

	executor := newAisaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "ERROR 50 :: Nothing found")
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "aisa.get_semrush_domain_overview",
		Input:       map[string]any{"domain": "example.com"},
		Credentials: aisaTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_semrush_domain_overview: %v", err)
	}
	if rows := out.(map[string]any)["rows"].([][]string); len(rows) != 0 {
		t.Fatalf("rows = %#v", rows)
	}
}

func TestAisaInvalidInput(t *testing.T) {
	t.Parallel()

	executor := newAisaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("invalid input should not reach the upstream: %s %s", r.Method, r.URL.Path)
	})
	cases := []struct {
		name   string
		action string
		input  map[string]any
	}{
		{"missing required", "aisa.get_crypto_coin", map[string]any{}},
		{"insecure firecrawl url", "aisa.submit_firecrawl_crawl", map[string]any{"url": "http://example.com", "limit": 1}},
		{"stream must be false", "aisa.search_exa", map[string]any{"query": "x", "stream": true}},
		{"akta query and filters", "aisa.search_akta_company_list", map[string]any{"query": "x", "filters": map[string]any{}}},
		{"unknown reference", "aisa.get_dataforseo_reference_data", map[string]any{"resource": "nope"}},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    testCase.action,
				Input:       testCase.input,
				Credentials: aisaTestCredentials,
			})
			providertest.AssertRuntimeCode(t, err, "invalid_input")
		})
	}
}

func TestAisaUpstreamError(t *testing.T) {
	t.Parallel()

	executor := newAisaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"error":{"message":"bad ticker"}}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "aisa.get_kalshi_markets",
		Credentials: aisaTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusBadRequest)

	rateLimited := newAisaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"error":{"message":"slow down"}}`)
	})
	_, err = rateLimited.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "aisa.get_kalshi_markets",
		Credentials: aisaTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}

func TestAisaCredentialError(t *testing.T) {
	t.Parallel()

	executor := newAisaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("a missing credential should not reach the upstream")
	})
	for _, credentials := range []string{"", `{"apiKey":""}`, "not json"} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "aisa.get_kalshi_markets",
			Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	}
}
