package devtools

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func zenscrapeTestExecutor(t *testing.T, handler http.HandlerFunc) *zenscrapeExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewZenscrapeExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func zenscrapeExecute(executor *zenscrapeExecutor, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "zenscrape.fetch_url",
		Input:       input,
		Credentials: credentials,
	})
}

func TestZenscrapeExecutorQueriesAndForwardsHeaders(t *testing.T) {
	t.Parallel()
	var lastQuery url.Values
	var lastHeaders http.Header
	executor := zenscrapeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/get" {
			t.Errorf("path = %s", r.URL.Path)
		}
		lastQuery, lastHeaders = r.URL.Query(), r.Header
		w.Header().Set("content-type", "text/html")
		_, _ = io.WriteString(w, `<html>hello</html>`)
	})

	out, err := zenscrapeExecute(executor, map[string]any{
		"url":            "https://example.com",
		"render":         true,
		"waitForCss":     "#ready",
		"blockResources": []any{"image", "script"},
		"customHeaders":  map[string]any{"X-Test": "yes"},
		"cookies":        "a=b",
	}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if lastQuery.Get("apikey") != "secret" || lastQuery.Get("url") != "https://example.com" {
		t.Fatalf("query = %v", lastQuery)
	}
	if lastQuery.Get("render") != "true" || lastQuery.Get("wait_for_css") != "#ready" || lastQuery.Get("block_resources") != "image,script" {
		t.Fatalf("query = %v", lastQuery)
	}
	if lastQuery.Get("keep_headers") != "true" {
		t.Fatalf("keep_headers = %v", lastQuery)
	}
	if lastHeaders.Get("X-Test") != "yes" || lastHeaders.Get("Cookie") != "a=b" {
		t.Fatalf("headers = %v", lastHeaders)
	}
	result, ok := out.(map[string]any)
	if !ok {
		t.Fatalf("output = %#v", out)
	}
	if result["body"] != `<html>hello</html>` {
		t.Fatalf("body = %#v", result["body"])
	}
	metadata, _ := result["metadata"].(map[string]any)
	if metadata["statusCode"] != 200 || metadata["contentType"] != "text/html" {
		t.Fatalf("metadata = %#v", metadata)
	}
	headers, _ := result["headers"].(map[string]string)
	if headers["Content-Type"] != "text/html" {
		t.Fatalf("headers = %#v", result["headers"])
	}
}

func TestZenscrapeExecutorInputValidation(t *testing.T) {
	t.Parallel()
	executor := zenscrapeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, input := range []map[string]any{
		{},
		{"url": ""},
		{"url": 42},
		{"url": "https://example.com", "waitForCss": "#x"},
		{"url": "https://example.com", "javascriptSnippet": "1+1"},
		{"url": "https://example.com", "customHeaders": "nope"},
		{"url": "https://example.com", "customHeaders": map[string]any{"a": "b"}, "keepHeaders": false},
		{"url": "https://example.com", "cookies": "a=b", "keepHeaders": false},
	} {
		_, err := zenscrapeExecute(executor, input, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "zenscrape.unknown"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestZenscrapeExecutorUpstreamErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		status int
		body   string
		code   string
	}{
		{"rate limited", http.StatusTooManyRequests, `{"message":"slow down"}`, "rate_limited"},
		{"unauthorized", http.StatusUnauthorized, `{"error":"bad key"}`, "provider_error"},
		{"bad request", http.StatusBadRequest, `{"message":"bad url"}`, "invalid_input"},
		{"server error", http.StatusInternalServerError, `boom`, "provider_error"},
		{"html error", http.StatusBadGateway, `<!doctype html><html></html>`, "provider_error"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := zenscrapeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})

			_, err := zenscrapeExecute(executor, map[string]any{"url": "https://example.com"}, `{"apiKey":"secret"}`)
			providertest.AssertRuntimeCode(t, err, test.code)
		})
	}
}

func TestZenscrapeExecutorNestedErrorMessage(t *testing.T) {
	t.Parallel()
	executor := zenscrapeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"error":{"message":"invalid api key"}}`)
	})

	_, err := zenscrapeExecute(executor, map[string]any{"url": "https://example.com"}, `{"apiKey":"secret"}`)
	var runtimeError *contract.RuntimeError
	if !errors.As(err, &runtimeError) || runtimeError.Message != "invalid api key" {
		t.Fatalf("error = %v", err)
	}
}

func TestZenscrapeExecutorCredentialValidation(t *testing.T) {
	t.Parallel()
	executor := zenscrapeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":"  "}`} {
		_, err := zenscrapeExecute(executor, map[string]any{"url": "https://example.com"}, credentials)
		var runtimeError *contract.RuntimeError
		if !errors.As(err, &runtimeError) || runtimeError.Code != "connection_credential_invalid" || runtimeError.Status != http.StatusUnprocessableEntity {
			t.Fatalf("credentials %q: error = %v, want connection_credential_invalid/422", credentials, err)
		}
	}
}
