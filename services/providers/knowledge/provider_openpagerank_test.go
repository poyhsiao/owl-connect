package knowledge

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const openPageRankTestCredentials = `{"apiKey":"test-key"}`

func newOpenPageRankTestExecutor(t *testing.T, handler http.HandlerFunc) *openPageRankExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewOpenPageRankExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestOpenPageRankGetPageRank(t *testing.T) {
	t.Parallel()

	var gotKey string
	var gotQuery url.Values
	executor := newOpenPageRankTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotKey, gotQuery = r.Header.Get("API-OPR"), r.URL.Query()
		if r.URL.Path != "/getPageRank" {
			t.Errorf("path = %q", r.URL.Path)
		}
		_, _ = io.WriteString(w, `{"status_code":200,"response":[
			{"domain":"example.com","status_code":200,"error":"","page_rank_integer":5,"page_rank_decimal":5.2,"rank":"1200"},
			{"domain":"other.com","status_code":200,"page_rank_integer":0,"page_rank_decimal":0.1,"rank":null}
		]}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "openpagerank.get_page_rank",
		Input:       map[string]any{"domains": []any{" example.com ", "other.com"}},
		Credentials: openPageRankTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_page_rank: %v", err)
	}
	if gotKey != "test-key" {
		t.Fatalf("API-OPR = %q", gotKey)
	}
	if gotQuery.Get("domains[0]") != "example.com" || gotQuery.Get("domains[1]") != "other.com" {
		t.Fatalf("query = %#v", gotQuery)
	}
	payload := out.(map[string]any)
	if payload["statusCode"] != 200 {
		t.Fatalf("statusCode = %#v", payload["statusCode"])
	}
	results := payload["results"].([]any)
	first := results[0].(map[string]any)
	if first["domain"] != "example.com" || first["pageRankDecimal"] != 5.2 || first["rank"] != "1200" {
		t.Fatalf("first = %#v", first)
	}
	second := results[1].(map[string]any)
	if second["rank"] != nil || second["error"] != "" {
		t.Fatalf("second = %#v", second)
	}
}

func TestOpenPageRankInputValidation(t *testing.T) {
	t.Parallel()

	executor := newOpenPageRankTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})

	for _, domains := range []any{"example.com", []any{"ok", " "}, []any{1}} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "openpagerank.get_page_rank",
			Input:       map[string]any{"domains": domains},
			Credentials: openPageRankTestCredentials,
		})
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}
}

func TestOpenPageRankMalformedResponses(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name string
		body string
	}{
		{"invalid json", `nope`},
		{"empty body", ``},
		{"not object", `[]`},
		{"no response array", `{"status_code":200}`},
		{"missing status code", `{"response":[]}`},
		{"result not object", `{"status_code":200,"response":[1]}`},
		{"missing domain", `{"status_code":200,"response":[{"status_code":200,"page_rank_integer":1,"page_rank_decimal":1.5,"rank":null}]}`},
		{"missing rank", `{"status_code":200,"response":[{"domain":"x","status_code":200,"page_rank_integer":1,"page_rank_decimal":1.5}]}`},
		{"non-integer page rank", `{"status_code":200,"response":[{"domain":"x","status_code":200,"page_rank_integer":1.5,"page_rank_decimal":1.5,"rank":null}]}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := newOpenPageRankTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, test.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "openpagerank.get_page_rank",
				Input:       map[string]any{"domains": []any{"x"}},
				Credentials: openPageRankTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
		})
	}
}

func TestOpenPageRankUpstreamErrors(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name   string
		status int
		body   string
		code   string
		want   int
	}{
		{"rate limited", http.StatusTooManyRequests, `{"error":"rate limit exceeded"}`, "rate_limited", 429},
		{"message rate limit", http.StatusOK, `{"status":false,"error":"rate limit reached"}`, "rate_limited", 429},
		{"unauthorized", http.StatusUnauthorized, `{"error":"bad key"}`, "provider_error", 502},
		{"api key message", http.StatusOK, `{"status":false,"error":"invalid api key"}`, "provider_error", 502},
		{"bad request", http.StatusBadRequest, `{"error":"bad domains"}`, "provider_error", 400},
		{"server error", http.StatusInternalServerError, ``, "provider_error", 502},
		{"payload status false", http.StatusOK, `{"status":false,"message":"nope"}`, "provider_error", 502},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := newOpenPageRankTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "openpagerank.get_page_rank",
				Input:       map[string]any{"domains": []any{"x"}},
				Credentials: openPageRankTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, test.code, test.want)
		})
	}
}

func TestOpenPageRankCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newOpenPageRankTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})

	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "openpagerank.get_page_rank",
			Input:       map[string]any{"domains": []any{"x"}},
			Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestOpenPageRankUnknownAction(t *testing.T) {
	t.Parallel()

	executor := NewOpenPageRankExecutor()
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "openpagerank.nope"})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}
