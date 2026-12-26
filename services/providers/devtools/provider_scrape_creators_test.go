package devtools

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const scrapeCreatorsTestCredentials = `{"apiKey":"sc-secret"}`

const scrapeCreatorsTestOpenAPI = `{"paths":{"/v1/account/credit-balance":{"get":{"tags":["Account"],"summary":"Credit balance"}},"/v1/tiktok/profile":{"get":{"tags":["TikTok"],"summary":"Profile","parameters":[{"name":"handle","in":"query","required":true}]}},"/v1/tiktok/search":{"post":{"tags":["TikTok"],"summary":"Search","requestBody":{"content":{"application/json":{"schema":{"type":"object"}}}}}}}}`

type scrapeCreatorsTestTransport struct {
	target *url.URL
	base   http.RoundTripper
}

func (t scrapeCreatorsTestTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	clone.URL.Scheme = t.target.Scheme
	clone.URL.Host = t.target.Host
	clone.Host = t.target.Host
	return t.base.RoundTrip(clone)
}

func newScrapeCreatorsTestExecutor(t *testing.T, handler http.HandlerFunc) *scrapeCreatorsExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	target, _ := url.Parse(server.URL)
	executor := NewScrapeCreatorsExecutor()
	executor.client = &http.Client{Transport: scrapeCreatorsTestTransport{target: target, base: server.Client().Transport}}
	return executor
}

func TestScrapeCreatorsActions(t *testing.T) {
	t.Parallel()

	executor := newScrapeCreatorsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/openapi.json" {
			_, _ = w.Write([]byte(scrapeCreatorsTestOpenAPI))
			return
		}
		if r.Header.Get("x-api-key") != "sc-secret" {
			t.Errorf("x-api-key = %s", r.Header.Get("x-api-key"))
		}
		switch r.URL.Path {
		case "/v1/account/credit-balance":
			_, _ = w.Write([]byte(`{"credits_remaining":12}`))
		case "/v1/tiktok/profile":
			if r.URL.Query().Get("handle") != "alice" {
				t.Errorf("query = %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{"user":{"nickname":"Alice"}}`))
		case "/v1/tiktok/search":
			_, _ = w.Write([]byte(`{"results":[]}`))
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "scrape_creators.get_credit_balance", Credentials: scrapeCreatorsTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_credit_balance: %v", err)
	}
	if out.(map[string]any)["balance"] != float64(12) {
		t.Fatalf("balance = %#v", out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "scrape_creators.discover_endpoints", Credentials: scrapeCreatorsTestCredentials,
		Input: map[string]any{"category": "TikTok", "limit": 1},
	})
	if err != nil {
		t.Fatalf("discover_endpoints: %v", err)
	}
	discovered := out.(map[string]any)
	if discovered["total"] != 2 || len(discovered["endpoints"].([]scrapeCreatorsEndpoint)) != 1 || discovered["nextOffset"] != 1 {
		t.Fatalf("discover = %#v", out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "scrape_creators.invoke_endpoint", Credentials: scrapeCreatorsTestCredentials,
		Input: map[string]any{"method": "GET", "path": "/v1/tiktok/profile", "request": map[string]any{"query": map[string]any{"handle": "alice"}}},
	})
	if err != nil {
		t.Fatalf("invoke_endpoint: %v", err)
	}
	if out.(map[string]any)["status"] != http.StatusOK {
		t.Fatalf("invoke = %#v", out)
	}
}

func TestScrapeCreatorsValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newScrapeCreatorsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/openapi.json" {
			_, _ = w.Write([]byte(scrapeCreatorsTestOpenAPI))
			return
		}
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"bad sc-secret"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "scrape_creators.get_credit_balance", Credentials: `bad`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "scrape_creators.invoke_endpoint", Credentials: scrapeCreatorsTestCredentials,
		Input: map[string]any{"method": "GET", "path": "/v1/unknown"},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "scrape_creators.invoke_endpoint", Credentials: scrapeCreatorsTestCredentials,
		Input: map[string]any{"method": "GET", "path": "/v1/tiktok/profile", "request": map[string]any{"query": map[string]any{"handle": map[string]any{"bad": 1}}}},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "scrape_creators.get_credit_balance", Credentials: scrapeCreatorsTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "sc-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "scrape_creators.unknown", Credentials: scrapeCreatorsTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
