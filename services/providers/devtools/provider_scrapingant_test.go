package devtools

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const scrapingantTestCredentials = `{"apiKey":"ant-secret"}`

func newScrapingantTestExecutor(t *testing.T, handler http.HandlerFunc) *scrapingantExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewScrapingantExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL+"/v2"
	return executor
}

func TestScrapingantActions(t *testing.T) {
	t.Parallel()

	executor := newScrapingantTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("x-api-key"); got != "ant-secret" {
			t.Errorf("x-api-key = %s", got)
		}
		switch r.URL.Path {
		case "/v2/usage":
			_, _ = w.Write([]byte(`{"plan_name":"Pro","remained_credits":42}`))
		case "/v2/extended":
			if got := r.URL.Query().Get("url"); got != "https://example.com" {
				t.Errorf("url = %s", got)
			}
			if got := r.URL.Query().Get("block_resource"); got != "image" {
				t.Errorf("block_resource = %s", got)
			}
			if got := r.Header.Get("ant-X-Test"); got != "yes" {
				t.Errorf("ant-X-Test = %s", got)
			}
			_, _ = w.Write([]byte(`{"html":"<p>hi</p>","status_code":200}`))
		case "/v2/markdown":
			if got := r.URL.Query().Get("js_snippet"); got != "Y29uc29sZS5sb2coMSk=" {
				t.Errorf("js_snippet = %s", got)
			}
			_, _ = w.Write([]byte(`{"url":"https://example.com","markdown":"# hi"}`))
		case "/v2/extract":
			if got := r.URL.Query().Get("extract_properties"); got != "title" {
				t.Errorf("extract_properties = %s", got)
			}
			if r.Method != http.MethodPost || r.Header.Get("ant-Content-Type") != "application/json" {
				t.Errorf("method = %s, content-type = %s", r.Method, r.Header.Get("ant-Content-Type"))
			}
			_, _ = w.Write([]byte(`{"title":"Example"}`))
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "scrapingant.get_api_credits_usage", Credentials: scrapingantTestCredentials,
	})
	if err != nil || out.(map[string]any)["remained_credits"] != float64(42) {
		t.Fatalf("get_api_credits_usage = %#v, %v", out, err)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "scrapingant.scrape_with_extended_json_output",
		Credentials: scrapingantTestCredentials,
		Input: map[string]any{
			"url": "https://example.com", "blockResource": []any{"image"},
			"customHeaders": map[string]any{"X-Test": "yes"},
		},
	})
	if err != nil || out.(map[string]any)["html"] != "<p>hi</p>" {
		t.Fatalf("scrape_with_extended_json_output = %#v, %v", out, err)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "scrapingant.extract_content_as_markdown",
		Credentials: scrapingantTestCredentials,
		Input:       map[string]any{"url": "https://example.com", "jsSnippet": "console.log(1)"},
	})
	if err != nil || out.(map[string]any)["markdown"] != "# hi" {
		t.Fatalf("extract_content_as_markdown = %#v, %v", out, err)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "scrapingant.extract_data_with_ai",
		Credentials: scrapingantTestCredentials,
		Input: map[string]any{"url": "https://example.com", "extractProperties": "title",
			"method": "POST", "bodyJson": map[string]any{"a": 1}},
	})
	if err != nil || out.(map[string]any)["title"] != "Example" {
		t.Fatalf("extract_data_with_ai = %#v, %v", out, err)
	}
}

func TestScrapingantValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newScrapingantTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusConflict)
		_, _ = w.Write([]byte(`{"detail":"limit ant-secret exceeded"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "scrapingant.get_api_credits_usage", Credentials: `bad`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "scrapingant.extract_data_with_ai", Credentials: scrapingantTestCredentials,
		Input: map[string]any{"url": "https://example.com"},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "scrapingant.extract_content_as_markdown", Credentials: scrapingantTestCredentials,
		Input: map[string]any{"url": "https://example.com", "browser": false, "jsSnippet": "1"},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "scrapingant.extract_content_as_markdown", Credentials: scrapingantTestCredentials,
		Input: map[string]any{"url": "https://example.com", "bodyText": "x", "bodyJson": map[string]any{}},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "scrapingant.get_api_credits_usage", Credentials: scrapingantTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "rate_limited")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "ant-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "scrapingant.unknown", Credentials: scrapingantTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
