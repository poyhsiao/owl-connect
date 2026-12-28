package devtools

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const webscrapingAiTestCredentials = `{"apiKey":"wsai-secret"}`

func newWebscrapingAiTestExecutor(t *testing.T, handler http.HandlerFunc) *webscrapingAiExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewWebscrapingAiExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestWebscrapingAiActions(t *testing.T) {
	t.Parallel()
	var gotPath, gotQuery string
	executor := newWebscrapingAiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotQuery = r.URL.Path, r.URL.RawQuery
		w.Header().Set("Content-Type", "text/plain")
		switch gotPath {
		case "/account":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"email":"a@example.com","remaining_api_calls":100}`))
		case "/html":
			_, _ = w.Write([]byte(`<html>hello</html>`))
		case "/text":
			_, _ = w.Write([]byte(`hello`))
		case "/selected":
			_, _ = w.Write([]byte(`<p>hello</p>`))
		case "/selected-multiple":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`["<h1>A</h1>","<h2>B</h2>"]`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "webscraping_ai.get_account_info", Credentials: webscrapingAiTestCredentials,
	})
	if err != nil || !strings.Contains(gotQuery, "api_key=wsai-secret") ||
		out.(map[string]any)["account"].(map[string]any)["email"] != "a@example.com" {
		t.Fatalf("get_account_info: out=%#v err=%v query=%s", out, err, gotQuery)
	}

	scrapeInput := map[string]any{"url": "https://example.com", "js": true, "headers": map[string]any{"X-Test": "1"}}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "webscraping_ai.fetch_html", Input: scrapeInput, Credentials: webscrapingAiTestCredentials,
	})
	if err != nil || gotPath != "/html" || !strings.Contains(gotQuery, "js=true") ||
		!strings.Contains(gotQuery, "format=text") || out.(map[string]any)["content"] != "<html>hello</html>" ||
		out.(map[string]any)["statusCode"] != 200 {
		t.Fatalf("fetch_html: out=%#v err=%v query=%s", out, err, gotQuery)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "webscraping_ai.extract_text",
		Input:       map[string]any{"url": "https://example.com", "textFormat": "markdown", "returnLinks": true},
		Credentials: webscrapingAiTestCredentials,
	})
	if err != nil || gotPath != "/text" || !strings.Contains(gotQuery, "text_format=markdown") || out.(map[string]any)["content"] != "hello" {
		t.Fatalf("extract_text: out=%#v err=%v query=%s", out, err, gotQuery)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "webscraping_ai.select_html",
		Input:       map[string]any{"url": "https://example.com", "selector": "h1"},
		Credentials: webscrapingAiTestCredentials,
	})
	if err != nil || gotPath != "/selected" || !strings.Contains(gotQuery, "selector=h1") || out.(map[string]any)["content"] != "<p>hello</p>" {
		t.Fatalf("select_html: out=%#v err=%v query=%s", out, err, gotQuery)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "webscraping_ai.select_multiple_html",
		Input:       map[string]any{"url": "https://example.com", "selectors": []any{"h1", "h2"}},
		Credentials: webscrapingAiTestCredentials,
	})
	if err != nil || gotPath != "/selected-multiple" || !strings.Contains(gotQuery, "selectors=h1") ||
		len(out.(map[string]any)["areas"].([]any)) != 2 {
		t.Fatalf("select_multiple_html: out=%#v err=%v query=%s", out, err, gotQuery)
	}
}

func TestWebscrapingAiValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newWebscrapingAiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"message":"invalid wsai-secret"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "webscraping_ai.fetch_html", Input: map[string]any{"url": "https://user:pass@example.com"},
		Credentials: webscrapingAiTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "webscraping_ai.select_html", Input: map[string]any{"url": "https://example.com"},
		Credentials: webscrapingAiTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "webscraping_ai.get_account_info", Credentials: webscrapingAiTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "wsai-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}
	for _, credentials := range []string{"", "not-json", `{"apiKey":" "}`} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "webscraping_ai.get_account_info", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "webscraping_ai.unknown", Credentials: webscrapingAiTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
