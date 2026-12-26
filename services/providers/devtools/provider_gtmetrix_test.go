package devtools

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const gtmetrixTestCredentials = `{"apiKey":"gtm_secret_key"}`

func newGtmetrixTestExecutor(t *testing.T, handler http.HandlerFunc) *gtmetrixExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewGtmetrixExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestGtmetrixAccountAndResources(t *testing.T) {
	t.Parallel()

	var paths []string
	executor := newGtmetrixTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.Method+" "+r.URL.RequestURI())
		if r.Header.Get("Authorization") != "Basic Z3RtX3NlY3JldF9rZXk6" ||
			r.Header.Get("Accept") != "application/vnd.api+json" {
			t.Errorf("headers = %#v", r.Header)
		}
		switch r.URL.Path {
		case "/status":
			_, _ = io.WriteString(w, `{"data":{"type":"status","attributes":{"account_type":"free"}}}`)
		case "/locations":
			_, _ = io.WriteString(w, `{"data":[{"id":"us-east"}]}`)
		case "/browsers/chrome":
			_, _ = io.WriteString(w, `{"data":{"id":"chrome"}}`)
		default:
			_, _ = io.WriteString(w, `{"data":[]}`)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "gtmetrix.get_account_status", Credentials: gtmetrixTestCredentials,
	})
	if err != nil || out.(map[string]any)["status"].(map[string]any)["account_type"] != "free" {
		t.Fatalf("get_account_status = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "gtmetrix.list_locations", Credentials: gtmetrixTestCredentials,
	})
	if err != nil || len(out.(map[string]any)["locations"].([]any)) != 1 {
		t.Fatalf("list_locations = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "gtmetrix.get_browser", Credentials: gtmetrixTestCredentials,
		Input: map[string]any{"browser_id": "chrome"},
	})
	if err != nil || out.(map[string]any)["browser"].(map[string]any)["id"] != "chrome" {
		t.Fatalf("get_browser = %#v, %v", out, err)
	}
	if len(paths) != 3 || paths[0] != "GET /status" || paths[1] != "GET /locations" || paths[2] != "GET /browsers/chrome" {
		t.Fatalf("paths = %#v", paths)
	}
}

func TestGtmetrixStartTestAndQueries(t *testing.T) {
	t.Parallel()

	var body map[string]any
	var query string
	executor := newGtmetrixTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/tests" && r.Method == http.MethodPost {
			_ = json.NewDecoder(r.Body).Decode(&body)
			_, _ = io.WriteString(w, `{"data":{"id":"test_1"},"meta":{"credits":5},"links":{"self":"/tests/test_1"}}`)
			return
		}
		query = r.URL.RawQuery
		_, _ = io.WriteString(w, `{"data":[{"id":"test_1"}],"links":{},"meta":{}}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "gtmetrix.start_test", Credentials: gtmetrixTestCredentials,
		Input: map[string]any{"url": "https://example.com", "adblock": true, "cookies": []any{"a=b"}},
	})
	if err != nil {
		t.Fatalf("start_test: %v", err)
	}
	data := body["data"].(map[string]any)
	attrs := data["attributes"].(map[string]any)
	if data["type"] != "test" || attrs["url"] != "https://example.com" || attrs["adblock"] != float64(1) {
		t.Fatalf("body = %#v", body)
	}
	if out.(map[string]any)["test"].(map[string]any)["id"] != "test_1" {
		t.Fatalf("output = %#v", out)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "gtmetrix.list_tests", Credentials: gtmetrixTestCredentials,
		Input: map[string]any{"page_size": 10, "sources": []any{"api", "web"}},
	})
	if err != nil {
		t.Fatalf("list_tests: %v", err)
	}
	if !strings.Contains(query, "page%5Bsize%5D=10") || !strings.Contains(query, "filter%5Bsource%5D=api%2Cweb") {
		t.Fatalf("query = %s", query)
	}
}

func TestGtmetrixTestRedirectAndErrors(t *testing.T) {
	t.Parallel()

	executor := newGtmetrixTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/tests/done" {
			w.Header().Set("Location", "https://gtmetrix.com/reports/example.com/abc")
			w.WriteHeader(http.StatusSeeOther)
			_, _ = io.WriteString(w, `{"data":{"id":"done","attributes":{"state":"completed"}}}`)
			return
		}
		w.WriteHeader(http.StatusPaymentRequired)
		_, _ = io.WriteString(w, `{"errors":[{"title":"Out of credits"}]}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "gtmetrix.get_test", Credentials: gtmetrixTestCredentials,
		Input: map[string]any{"test_id": "done"},
	})
	if err != nil {
		t.Fatalf("get_test: %v", err)
	}
	record := out.(map[string]any)
	if record["is_complete"] != true || record["report_url"] != "https://gtmetrix.com/reports/example.com/abc" {
		t.Fatalf("get_test output = %#v", record)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "gtmetrix.list_pages", Credentials: gtmetrixTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "gtmetrix.start_test", Credentials: gtmetrixTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	for _, credentials := range []string{"", "not-json", `{"apiKey":""}`} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "gtmetrix.get_account_status", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, contract.ErrCredentialInvalid.Code, http.StatusUnprocessableEntity)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "gtmetrix.unknown", Credentials: gtmetrixTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
	var runtimeError *contract.RuntimeError
	if !errors.As(err, &runtimeError) {
		t.Fatalf("unexpected error %v", err)
	}
}
