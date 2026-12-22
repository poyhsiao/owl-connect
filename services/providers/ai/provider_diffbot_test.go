package ai

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func diffbotTestExecutor(t *testing.T, handler http.HandlerFunc) *diffbotExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewDiffbotExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	executor.resolve = func(host string) ([]net.IP, error) {
		return []net.IP{net.ParseIP("93.184.216.34")}, nil
	}

	return executor
}

func diffbotExecute(executor *diffbotExecutor, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "diffbot.extract_article",
		Input:       input,
		Credentials: credentials,
	})
}

func TestDiffbotExecutorQueriesAndNormalizes(t *testing.T) {
	t.Parallel()
	var lastQuery url.Values
	executor := diffbotTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v3/article" {
			t.Errorf("path = %s", r.URL.Path)
		}
		lastQuery = r.URL.Query()
		_, _ = io.WriteString(w, `{
			"request": {"pageUrl":"https://example.com","api":"article","version":3,"extra":"kept"},
			"objects": [{
				"type": "article",
				"title": "Hello",
				"text": "Body",
				"sentiment": 0.5,
				"images": [{"url":"https://img"}, "bad"],
				"tags": "not-an-array",
				"meta": {"a": 1},
				"unknown": {"kept": true}
			}],
			"humanLanguage": "en",
			"title": "Top"
		}`)
	})

	out, err := diffbotExecute(executor, map[string]any{
		"url":             "https://example.com/article",
		"fields":          []any{"links", "meta"},
		"naturalLanguage": []any{"entities", "sentiment"},
		"timeout":         1000,
		"paging":          true,
		"scroll":          "fast",
	}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if lastQuery.Get("token") != "secret" || lastQuery.Get("url") != "https://example.com/article" {
		t.Fatalf("query = %v", lastQuery)
	}
	if lastQuery.Get("fields") != "links,meta" || lastQuery.Get("naturalLanguage") != "entities,sentiment" {
		t.Fatalf("array query = %v", lastQuery)
	}
	if lastQuery.Get("timeout") != "1000" || lastQuery.Get("paging") != "true" || lastQuery.Get("scroll") != "fast" {
		t.Fatalf("query = %v", lastQuery)
	}

	result, ok := out.(map[string]any)
	if !ok {
		t.Fatalf("output = %#v", out)
	}
	request, _ := result["request"].(map[string]any)
	if request["version"] != 3 || request["extra"] != "kept" {
		t.Fatalf("request = %#v", request)
	}
	article, _ := result["article"].(map[string]any)
	if article["title"] != "Hello" || article["sentiment"] != 0.5 {
		t.Fatalf("article = %#v", article)
	}
	images, _ := article["images"].([]any)
	if len(images) != 1 {
		t.Fatalf("images = %#v", article["images"])
	}
	if _, ok := article["tags"]; ok {
		t.Fatalf("tags should be dropped: %#v", article["tags"])
	}
	if article["unknown"] == nil {
		t.Fatalf("unknown field dropped: %#v", article)
	}
	if result["humanLanguage"] != "en" || result["title"] != "Top" {
		t.Fatalf("top-level = %#v", result)
	}
}

func TestDiffbotExecutorEmptyObjects(t *testing.T) {
	t.Parallel()
	executor := diffbotTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"objects":[]}`)
	})

	out, err := diffbotExecute(executor, map[string]any{"url": "https://example.com"}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	result, _ := out.(map[string]any)
	if result["article"] != nil || result["request"] != nil {
		t.Fatalf("output = %#v", result)
	}
}

func TestDiffbotExecutorInputValidation(t *testing.T) {
	t.Parallel()
	executor := diffbotTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, input := range []map[string]any{
		{},
		{"url": ""},
		{"url": 42},
		{"url": "http://example.com"},
		{"url": "https://user:pass@example.com"},
		{"url": "https://127.0.0.1"},
		{"url": "https://[::1]"},
		{"url": "https://example.com", "timeout": "fast"},
	} {
		_, err := diffbotExecute(executor, input, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	privateHost := diffbotTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	privateHost.resolve = func(host string) ([]net.IP, error) {
		return []net.IP{net.ParseIP("10.0.0.5")}, nil
	}
	_, err := diffbotExecute(privateHost, map[string]any{"url": "https://internal.example"}, `{"apiKey":"secret"}`)
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "diffbot.unknown"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestDiffbotExecutorUpstreamErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		status int
		body   string
		code   string
	}{
		{"rate limited", http.StatusTooManyRequests, `{"error":"slow down"}`, "rate_limited"},
		{"bad request", http.StatusBadRequest, `{"error":"bad url"}`, "invalid_input"},
		{"unauthorized", http.StatusUnauthorized, `{"message":"bad token"}`, "provider_error"},
		{"server error", http.StatusInternalServerError, ``, "provider_error"},
		{"non-json error", http.StatusBadGateway, `upstream failed`, "provider_error"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := diffbotTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})

			_, err := diffbotExecute(executor, map[string]any{"url": "https://example.com"}, `{"apiKey":"secret"}`)
			providertest.AssertRuntimeCode(t, err, test.code)
		})
	}
}

func TestDiffbotExecutorInvalidResponse(t *testing.T) {
	t.Parallel()
	executor := diffbotTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `[]`)
	})

	_, err := diffbotExecute(executor, map[string]any{"url": "https://example.com"}, `{"apiKey":"secret"}`)
	providertest.AssertRuntimeCode(t, err, "provider_error")
}

func TestDiffbotExecutorCredentialValidation(t *testing.T) {
	t.Parallel()
	executor := diffbotTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":"  "}`} {
		_, err := diffbotExecute(executor, map[string]any{"url": "https://example.com"}, credentials)
		var runtimeError *contract.RuntimeError
		if !errors.As(err, &runtimeError) || runtimeError.Code != "connection_credential_invalid" || runtimeError.Status != http.StatusUnprocessableEntity {
			t.Fatalf("credentials %q: error = %v, want connection_credential_invalid/422", credentials, err)
		}
	}
}
