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

func logoDevTestExecutor(t *testing.T, handler http.HandlerFunc) *logoDevExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewLogoDevExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestLogoDevExecutorActions(t *testing.T) {
	t.Parallel()
	var calls []string
	executor := logoDevTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.RequestURI())
		if r.Header.Get("Authorization") != "Bearer secret" {
			t.Errorf("authorization = %q", r.Header.Get("Authorization"))
		}
		switch r.URL.Path {
		case "/search":
			_, _ = io.WriteString(w, `[{"name":"OpenAI","domain":"openai.com","logo_url":"https://img.logo.dev/openai.com"}]`)
		case "/describe/openai.com":
			_, _ = io.WriteString(w, `{"name":"OpenAI","description":"AI research","colors":{"primary":"#000"}}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	lookups := []struct {
		action string
		input  map[string]any
		want   string
	}{
		{"logo_dev.get_logo_by_domain", map[string]any{"domain": "openai.com", "token": "pk_1", "size": 128}, "domain"},
		{"logo_dev.get_logo_by_name", map[string]any{"brandName": "OpenAI", "token": "pk_1"}, "name"},
		{"logo_dev.get_logo_by_ticker", map[string]any{"ticker": "AAPL", "token": "pk_1"}, "ticker"},
		{"logo_dev.get_logo_by_crypto", map[string]any{"symbol": "BTC", "token": "pk_1"}, "crypto"},
		{"logo_dev.get_logo_by_isin", map[string]any{"isin": "US0378331005", "token": "pk_1"}, "isin"},
	}
	for _, test := range lookups {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: `{"apiKey":"secret"}`,
		})
		if err != nil {
			t.Fatalf("%s: %v", test.action, err)
		}
		result := out.(map[string]any)
		if result["lookupType"] != test.want || !strings.Contains(result["logoUrl"].(string), "token=pk_1") {
			t.Fatalf("%s output = %#v", test.action, result)
		}
	}
	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "logo_dev.search_brands", Input: map[string]any{"query": "openai", "strategy": "match"},
		Credentials: `{"apiKey":"secret"}`,
	})
	if err != nil {
		t.Fatalf("search_brands: %v", err)
	}
	brands := out.(map[string]any)["brands"].([]any)
	if len(brands) != 1 || brands[0].(map[string]any)["name"] != "OpenAI" {
		t.Fatalf("brands = %#v", brands)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "logo_dev.describe_brand", Input: map[string]any{"domain": "openai.com"},
		Credentials: `{"apiKey":"secret"}`,
	})
	if err != nil {
		t.Fatalf("describe_brand: %v", err)
	}
	if out.(map[string]any)["domain"] != "openai.com" {
		t.Fatalf("describe = %#v", out)
	}
	want := "GET /search?q=openai&strategy=match,GET /describe/openai.com"
	if strings.Join(calls, ",") != want {
		t.Fatalf("calls = %v, want %s", calls, want)
	}
}

func TestLogoDevExecutorValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := logoDevTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	for _, credentials := range []string{"", "bad", `{}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "logo_dev.search_brands", Input: map[string]any{"query": "a"}, Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	for _, test := range []struct {
		action string
		input  map[string]any
		code   string
	}{
		{"logo_dev.get_logo_by_domain", map[string]any{"token": "pk_1"}, "invalid_input"},
		{"logo_dev.get_logo_by_domain", map[string]any{"domain": "a.com", "token": "pk_1", "format": "bmp"}, "invalid_input"},
		{"logo_dev.get_logo_by_name", map[string]any{"brandName": "A", "token": "pk_1", "theme": "blue"}, "invalid_input"},
		{"logo_dev.search_brands", nil, "invalid_input"},
		{"logo_dev.search_brands", map[string]any{"query": "a", "strategy": "bad"}, "invalid_input"},
		{"logo_dev.describe_brand", nil, "invalid_input"},
		{"logo_dev.unknown", nil, "action_not_found"},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: `{"apiKey":"secret"}`,
		})
		providertest.AssertRuntimeCode(t, err, test.code)
	}

	executor = logoDevTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"message":"limit hit for secret"}`)
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "logo_dev.search_brands", Input: map[string]any{"query": "a"}, Credentials: `{"apiKey":"secret"}`,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("credential leaked in error: %v", err)
	}
}
