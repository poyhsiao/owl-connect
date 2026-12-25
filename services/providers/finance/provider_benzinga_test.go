package finance

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const benzingaTestCredentials = `{"apiKey":"secret"}`

func TestBenzingaExecutorActions(t *testing.T) {
	t.Parallel()

	var lastRequest *http.Request
	status := http.StatusOK
	body := "{}"
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		lastRequest = r
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})

	executor := NewBenzingaExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	execute := func(action string, input map[string]any) map[string]any {
		t.Helper()
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    action,
			Input:       input,
			Credentials: benzingaTestCredentials,
		})
		if err != nil {
			t.Fatalf("%s: %v", action, err)
		}
		result, ok := out.(map[string]any)
		if !ok {
			t.Fatalf("%s output = %#v", action, out)
		}
		if got := lastRequest.URL.Query().Get("token"); got != "secret" {
			t.Fatalf("%s token = %q", action, got)
		}

		return result
	}

	status, body = http.StatusOK, `[{"id":1,"name":"M&A"},{"id":2}]`
	result := execute("benzinga.list_news_channels", map[string]any{})
	if lastRequest.URL.Path != "/api/v2.1/news/channels" {
		t.Fatalf("list_news_channels path = %s", lastRequest.URL.Path)
	}
	channels, _ := result["channels"].([]any)
	if len(channels) != 2 {
		t.Fatalf("channels = %#v", result["channels"])
	}
	if first, _ := channels[0].(map[string]any); first["name"] != "M&A" {
		t.Fatalf("channel = %#v", channels[0])
	}

	status, body = http.StatusOK, `{"earnings":[{"ticker":"AAPL"}]}`
	result = execute("benzinga.list_earnings", map[string]any{
		"symbol":   "AAPL",
		"dateFrom": "2024-01-01",
		"dateTo":   "2024-01-31",
		"page":     2,
		"limit":    50,
	})
	wantQuery := url.Values{
		"parameters[tickers]":   {"AAPL"},
		"parameters[date_from]": {"2024-01-01"},
		"parameters[date_to]":   {"2024-01-31"},
		"page":                  {"2"},
		"pagesize":              {"50"},
		"token":                 {"secret"},
	}
	if lastRequest.URL.Path != "/api/v2.1/calendar/earnings" || lastRequest.URL.Query().Encode() != wantQuery.Encode() {
		t.Fatalf("list_earnings request = %s?%s", lastRequest.URL.Path, lastRequest.URL.Query().Encode())
	}
	if earnings, _ := result["earnings"].([]any); len(earnings) != 1 {
		t.Fatalf("earnings = %#v", result["earnings"])
	}

	status, body = http.StatusOK, `{"data":[{"ticker":"MSFT","rating":"buy"}]}`
	result = execute("benzinga.list_analyst_ratings", map[string]any{"symbol": "MSFT"})
	if lastRequest.URL.Path != "/api/v2.1/calendar/ratings" || lastRequest.URL.Query().Get("parameters[tickers]") != "MSFT" {
		t.Fatalf("list_analyst_ratings request = %s?%s", lastRequest.URL.Path, lastRequest.URL.Query().Encode())
	}
	ratings, _ := result["ratings"].([]any)
	if len(ratings) != 1 {
		t.Fatalf("ratings = %#v", result["ratings"])
	}
	if first, _ := ratings[0].(map[string]any); first["rating"] != "buy" {
		t.Fatalf("rating = %#v", ratings[0])
	}

	status, body = http.StatusOK, `{"consensus":1}`
	result = execute("benzinga.get_consensus_ratings", map[string]any{"symbol": "NVDA"})
	if lastRequest.URL.Path != "/api/v1/consensus-ratings" || lastRequest.URL.Query().Get("parameters[tickers]") != "NVDA" {
		t.Fatalf("get_consensus_ratings request = %s?%s", lastRequest.URL.Path, lastRequest.URL.Query().Encode())
	}
	consensus, _ := result["consensusRatings"].([]any)
	if len(consensus) != 1 {
		t.Fatalf("consensusRatings = %#v", result["consensusRatings"])
	}
}

func TestBenzingaExecutorInvalidInput(t *testing.T) {
	t.Parallel()

	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{}`)
	})
	executor := NewBenzingaExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "benzinga.get_consensus_ratings",
		Input:       map[string]any{},
		Credentials: benzingaTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
}

func TestBenzingaExecutorUpstreamErrors(t *testing.T) {
	t.Parallel()

	status := http.StatusOK
	body := "{}"
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})
	executor := NewBenzingaExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	for _, test := range []struct {
		status     int
		body       string
		code       string
		statusCode int
	}{
		{http.StatusInternalServerError, `{"message":"boom"}`, "provider_error", http.StatusBadGateway},
		{http.StatusTooManyRequests, `{"message":"slow down"}`, "rate_limited", http.StatusTooManyRequests},
		{http.StatusUnauthorized, `{"error":"bad key"}`, "provider_error", http.StatusBadGateway},
		{http.StatusBadRequest, `plain failure`, "provider_error", http.StatusBadRequest},
	} {
		status, body = test.status, test.body
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "benzinga.list_news_channels",
			Credentials: benzingaTestCredentials,
		})
		providertest.RequireRuntimeStatus(t, err, test.code, test.statusCode)
	}
}

func TestBenzingaExecutorCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := NewBenzingaExecutor()
	for _, credentials := range []string{"", "not-json", `{"apiKey":"  "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "benzinga.list_news_channels",
			Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}
