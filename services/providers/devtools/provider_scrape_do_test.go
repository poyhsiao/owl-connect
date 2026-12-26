package devtools

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const scrapeDoTestCredentials = `{"apiKey":"do-secret"}`

func newScrapeDoTestExecutor(t *testing.T, handler http.HandlerFunc) *scrapeDoExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewScrapeDoExecutor()
	executor.client, executor.baseURL, executor.infoURL = server.Client(), server.URL, server.URL+"/info"
	return executor
}

func TestScrapeDoActions(t *testing.T) {
	t.Parallel()

	executor := newScrapeDoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("token") != "do-secret" {
			t.Errorf("token = %s", r.URL.Query().Get("token"))
		}
		w.Header().Set("scrape.do-request-cost", "1")
		w.Header().Set("scrape.do-remaining-credits", "99")
		switch r.URL.Path {
		case "/info":
			_, _ = w.Write([]byte(`{"is_active":true,"remaining_monthly_request":50}`))
		case "/":
			switch {
			case r.URL.Query().Get("returnJSON") == "true":
				if r.URL.Query().Get("showFrames") != "true" {
					t.Errorf("query = %s", r.URL.RawQuery)
				}
				_, _ = w.Write([]byte(`{"data":{"title":"A"}}`))
			case r.URL.Query().Get("screenShot") == "true":
				w.Header().Set("content-type", "image/png")
				_, _ = w.Write([]byte{0x89, 0x50, 0x4e, 0x47})
			default:
				_, _ = w.Write([]byte(`<html>hello</html>`))
			}
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "scrape_do.get_account_info", Credentials: scrapeDoTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_account_info: %v", err)
	}
	if out.(map[string]any)["account"].(map[string]any)["is_active"] != true {
		t.Fatalf("account = %#v", out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "scrape_do.fetch_html", Credentials: scrapeDoTestCredentials,
		Input: map[string]any{"url": "https://example.com", "render": true},
	})
	if err != nil || out.(map[string]any)["content"] != "<html>hello</html>" {
		t.Fatalf("fetch_html = %#v, %v", out, err)
	}
	if out.(map[string]any)["metadata"].(map[string]any)["requestCost"] != 1 {
		t.Fatalf("metadata = %#v", out.(map[string]any)["metadata"])
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "scrape_do.fetch_json", Credentials: scrapeDoTestCredentials,
		Input: map[string]any{"url": "https://example.com", "showFrames": true},
	})
	if err != nil || out.(map[string]any)["data"] == nil {
		t.Fatalf("fetch_json = %#v, %v", out, err)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "scrape_do.take_screenshot", Credentials: scrapeDoTestCredentials,
		Input: map[string]any{"url": "https://example.com", "fullPage": false},
	})
	if err != nil || out.(map[string]any)["imageBase64"] != "iVBORw==" {
		t.Fatalf("take_screenshot = %#v, %v", out, err)
	}
}

func TestScrapeDoValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newScrapeDoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"message":"invalid do-secret"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "scrape_do.get_account_info", Credentials: `bad`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "scrape_do.fetch_html", Credentials: scrapeDoTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "scrape_do.get_account_info", Credentials: scrapeDoTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "do-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "scrape_do.unknown", Credentials: scrapeDoTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
