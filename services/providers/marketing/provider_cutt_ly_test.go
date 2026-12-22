package marketing

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func cuttlyTestExecutor(t *testing.T, handler http.HandlerFunc) *cuttlyExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewCuttlyExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func cuttlyExecute(executor *cuttlyExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestCuttlyExecutorShortenURL(t *testing.T) {
	t.Parallel()
	var lastQuery url.Values
	executor := cuttlyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/api.php" {
			t.Errorf("path = %s", r.URL.Path)
		}
		lastQuery = r.URL.Query()
		_, _ = io.WriteString(w, `{"url":{"status":7,"shortLink":"https://cutt.ly/abc","fullLink":"https://example.com","title":"Example","date":"2024-01-01"}}`)
	})

	out, err := cuttlyExecute(executor, "cutt_ly.shorten_url", map[string]any{
		"url":             "https://example.com",
		"alias":           "abc",
		"useCustomDomain": true,
		"disableTitle":    false,
		"publicStats":     true,
	}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if lastQuery.Get("key") != "secret" || lastQuery.Get("short") != "https://example.com" || lastQuery.Get("name") != "abc" {
		t.Fatalf("query = %v", lastQuery)
	}
	if lastQuery.Get("userDomain") != "1" || lastQuery.Has("noTitle") || lastQuery.Get("public") != "1" {
		t.Fatalf("flags = %v", lastQuery)
	}
	result, ok := out.(map[string]any)
	if !ok {
		t.Fatalf("output = %#v", out)
	}
	if result["shortUrl"] != "https://cutt.ly/abc" || result["url"] != "https://example.com" || result["title"] != "Example" || result["createdAt"] != "2024-01-01" {
		t.Fatalf("result = %#v", result)
	}
}

func TestCuttlyExecutorShortenStatuses(t *testing.T) {
	t.Parallel()
	tests := []struct {
		status int
		code   string
	}{
		{1, "invalid_input"},
		{2, "invalid_input"},
		{3, "invalid_input"},
		{4, "provider_error"},
		{5, "invalid_input"},
		{6, "invalid_input"},
		{8, "rate_limited"},
		{99, "provider_error"},
	}
	for _, test := range tests {
		executor := cuttlyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, `{"url":{"status":`+strconv.Itoa(test.status)+`,"shortLink":"s","fullLink":"f"}}`)
		})

		_, err := cuttlyExecute(executor, "cutt_ly.shorten_url", map[string]any{"url": "https://example.com"}, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, test.code)
	}
}

func TestCuttlyExecutorAnalytics(t *testing.T) {
	t.Parallel()
	executor := cuttlyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{
			"stats": {
				"status": 1,
				"shortLink": "https://cutt.ly/abc",
				"fullLink": "https://example.com",
				"title": "Example",
				"date": "2024-01-01",
				"clicks": "12",
				"facebook": 1,
				"twitter": 2,
				"linkedin": 3,
				"rest": 6,
				"bots": {"clicks": 4},
				"refs": {"ref": [{"link": "google.com", "clicks": "5"}, {"domain": "bing.com", "clicks": 2}]},
				"devices": {
					"geo": {"US": {"tag": "US", "clicks": 7}},
					"dev": [{"tag": "desktop", "clicks": 8}],
					"sys": {"tag": "mac", "clicks": 9},
					"bro": {"chrome": {"tag": "chrome", "clicks": 10}},
					"brand": [{"tag": "apple", "clicks": 11}],
					"lang": [{"tag": "en", "clicks": 12}]
				}
			}
		}`)
	})

	out, err := cuttlyExecute(executor, "cutt_ly.get_link_analytics", map[string]any{"shortUrl": "https://cutt.ly/abc", "dateFrom": "2024-01-01"}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	result, ok := out.(map[string]any)
	if !ok {
		t.Fatalf("output = %#v", out)
	}
	if result["totalClicks"] != 12 || result["facebookClicks"] != 1 || result["otherClicks"] != 6 || result["botClicks"] != 4 {
		t.Fatalf("counts = %#v", result)
	}
	referrers, _ := result["referrers"].([]any)
	if len(referrers) != 2 {
		t.Fatalf("referrers = %#v", result["referrers"])
	}
	first, _ := referrers[0].(map[string]any)
	if first["domain"] != "google.com" || first["clicks"] != 5 {
		t.Fatalf("referrer = %#v", first)
	}
	countries, _ := result["countries"].([]any)
	if len(countries) != 1 {
		t.Fatalf("countries = %#v", result["countries"])
	}
	country, _ := countries[0].(map[string]any)
	if country["tag"] != "US" || country["clicks"] != 7 {
		t.Fatalf("country = %#v", country)
	}
	if result["title"] != "Example" || result["createdAt"] != "2024-01-01" {
		t.Fatalf("meta = %#v", result)
	}
}

func TestCuttlyExecutorAnalyticsErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		body string
		code string
	}{
		{`{"stats":{"status":4,"shortLink":"s","fullLink":"f"}}`, "provider_error"},
		{`{"stats":{"status":2,"shortLink":"s","fullLink":"f"},"message":"invalid api key"}`, "provider_error"},
		{`{"stats":{"status":2,"shortLink":"s","fullLink":"f"},"message":"not a link"}`, "invalid_input"},
		{`{"stats":{"status":2,"shortLink":"s","fullLink":"f"},"message":"too many requests"}`, "rate_limited"},
		{`{"stats":{}}`, "provider_error"},
	}
	for _, test := range tests {
		executor := cuttlyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, test.body)
		})

		_, err := cuttlyExecute(executor, "cutt_ly.get_link_analytics", map[string]any{"shortUrl": "https://cutt.ly/abc"}, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, test.code)
	}
}

func TestCuttlyExecutorInputValidation(t *testing.T) {
	t.Parallel()
	executor := cuttlyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"cutt_ly.shorten_url", map[string]any{}},
		{"cutt_ly.shorten_url", map[string]any{"url": ""}},
		{"cutt_ly.shorten_url", map[string]any{"url": 42}},
		{"cutt_ly.get_link_analytics", map[string]any{}},
		{"cutt_ly.get_link_analytics", map[string]any{"shortUrl": ""}},
	} {
		_, err := cuttlyExecute(executor, test.action, test.input, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "cutt_ly.unknown"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestCuttlyExecutorTransportErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		status int
		body   string
		code   string
	}{
		{http.StatusTooManyRequests, `{"message":"slow down"}`, "rate_limited"},
		{http.StatusUnauthorized, `{}`, "provider_error"},
		{http.StatusForbidden, `{}`, "provider_error"},
		{http.StatusBadRequest, `{"message":"not a link"}`, "invalid_input"},
		{http.StatusInternalServerError, ``, "provider_error"},
		{http.StatusOK, `{"auth":false}`, "provider_error"},
	}
	for _, test := range tests {
		executor := cuttlyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(test.status)
			_, _ = io.WriteString(w, test.body)
		})

		_, err := cuttlyExecute(executor, "cutt_ly.shorten_url", map[string]any{"url": "https://example.com"}, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, test.code)
	}
}

func TestCuttlyExecutorCredentialValidation(t *testing.T) {
	t.Parallel()
	executor := cuttlyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":"  "}`} {
		_, err := cuttlyExecute(executor, "cutt_ly.shorten_url", map[string]any{"url": "https://example.com"}, credentials)
		var runtimeError *contract.RuntimeError
		if !errors.As(err, &runtimeError) || runtimeError.Code != "connection_credential_invalid" || runtimeError.Status != http.StatusUnprocessableEntity {
			t.Fatalf("credentials %q: error = %v, want connection_credential_invalid/422", credentials, err)
		}
	}
}
