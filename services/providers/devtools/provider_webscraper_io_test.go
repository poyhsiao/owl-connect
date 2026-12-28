package devtools

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const webscraperIoTestCredentials = `{"apiKey":"wsio-secret"}`

func newWebscraperIoTestExecutor(t *testing.T, handler http.HandlerFunc) *webscraperIoExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewWebscraperIoExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestWebscraperIoActions(t *testing.T) {
	t.Parallel()
	var gotMethod, gotPath, gotQuery, gotBody string
	executor := newWebscraperIoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath, gotQuery = r.Method, r.URL.Path, r.URL.RawQuery
		body := make([]byte, r.ContentLength)
		if r.ContentLength > 0 {
			_, _ = r.Body.Read(body)
		}
		gotBody = string(body)
		switch {
		case gotPath == "/account":
			_, _ = w.Write([]byte(`{"success":true,"data":{"email":"a@example.com","firstname":"Ada","page_credits":"100"}}`))
		case gotPath == "/sitemap" && gotMethod == http.MethodPost:
			_, _ = w.Write([]byte(`{"success":true,"data":{"id":7}}`))
		case gotPath == "/sitemap/7" && gotMethod == http.MethodPut:
			_, _ = w.Write([]byte(`{"success":true,"data":"ok"}`))
		case gotPath == "/sitemap/7" && gotMethod == http.MethodDelete:
			_, _ = w.Write([]byte(`{"success":true,"data":"ok"}`))
		case gotPath == "/sitemap/7":
			_, _ = w.Write([]byte(`{"success":true,"data":{"id":7,"name":"Demo","sitemap":"{\"_id\":\"s1\"}"}}`))
		case gotPath == "/sitemaps":
			_, _ = w.Write([]byte(`{"success":true,"data":[{"id":7,"name":"Demo"}],"current_page":1,"last_page":1,"total":1,"per_page":10}`))
		case gotPath == "/scraping-job" && gotMethod == http.MethodPost:
			_, _ = w.Write([]byte(`{"success":true,"data":{"id":9,"custom_id":"c1"}}`))
		case gotPath == "/scraping-job/9/json":
			_, _ = w.Write([]byte("{\"title\":\"A\"}\n{\"title\":\"B\"}\n"))
		case gotPath == "/scraping-job/9" && gotMethod == http.MethodDelete:
			_, _ = w.Write([]byte(`{"success":true,"data":"ok"}`))
		case gotPath == "/scraping-job/9":
			_, _ = w.Write([]byte(`{"success":true,"data":{"id":9,"custom_id":"c1","status":"finished","jobs_executed":2}}`))
		case gotPath == "/scraping-jobs":
			_, _ = w.Write([]byte(`{"success":true,"data":[{"id":9,"status":"finished"}],"current_page":1,"last_page":1,"total":1,"per_page":10}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "webscraper_io.get_account_info", Credentials: webscraperIoTestCredentials,
	})
	if err != nil || !strings.Contains(gotQuery, "api_token=wsio-secret") || out.(map[string]any)["email"] != "a@example.com" {
		t.Fatalf("get_account_info: out=%#v err=%v query=%s", out, err, gotQuery)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "webscraper_io.create_sitemap",
		Input:       map[string]any{"_id": "s1", "startUrl": []any{"https://example.com"}, "selectors": []any{map[string]any{"id": "s"}}},
		Credentials: webscraperIoTestCredentials,
	})
	if err != nil || gotMethod != http.MethodPost || gotPath != "/sitemap" || out.(map[string]any)["id"] != 7 || !strings.Contains(gotBody, "startUrl") {
		t.Fatalf("create_sitemap: out=%#v err=%v body=%s", out, err, gotBody)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "webscraper_io.get_sitemap", Input: map[string]any{"sitemap_id": 7}, Credentials: webscraperIoTestCredentials,
	})
	if err != nil || gotPath != "/sitemap/7" || out.(map[string]any)["sitemap"].(map[string]any)["_id"] != "s1" {
		t.Fatalf("get_sitemap: out=%#v err=%v", out, err)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "webscraper_io.list_sitemaps", Input: map[string]any{"page": 1, "tag": "news"}, Credentials: webscraperIoTestCredentials,
	})
	if err != nil || !strings.Contains(gotQuery, "tag=news") || len(out.(map[string]any)["items"].([]any)) != 1 || out.(map[string]any)["total"] != 1 {
		t.Fatalf("list_sitemaps: out=%#v err=%v query=%s", out, err, gotQuery)
	}

	for _, action := range []string{"webscraper_io.update_sitemap", "webscraper_io.delete_sitemap"} {
		out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    action,
			Input:       map[string]any{"sitemap_id": 7, "_id": "s1", "startUrl": []any{"https://example.com"}, "selectors": []any{map[string]any{}}},
			Credentials: webscraperIoTestCredentials,
		})
		if err != nil || out.(map[string]any)["ok"] != true {
			t.Fatalf("%s: out=%#v err=%v", action, out, err)
		}
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "webscraper_io.create_scraping_job",
		Input:       map[string]any{"sitemap_id": 7, "custom_id": "c1", "start_urls": []any{"https://example.com"}},
		Credentials: webscraperIoTestCredentials,
	})
	if err != nil || gotMethod != http.MethodPost || gotPath != "/scraping-job" || out.(map[string]any)["id"] != 9 {
		t.Fatalf("create_scraping_job: out=%#v err=%v", out, err)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "webscraper_io.get_scraping_job", Input: map[string]any{"scraping_job_id": 9}, Credentials: webscraperIoTestCredentials,
	})
	if err != nil || out.(map[string]any)["status"] != "finished" {
		t.Fatalf("get_scraping_job: out=%#v err=%v", out, err)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "webscraper_io.list_scraping_jobs", Input: map[string]any{"sitemap_id": 7}, Credentials: webscraperIoTestCredentials,
	})
	if err != nil || !strings.Contains(gotQuery, "sitemap_id=7") || len(out.(map[string]any)["items"].([]any)) != 1 {
		t.Fatalf("list_scraping_jobs: out=%#v err=%v query=%s", out, err, gotQuery)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "webscraper_io.delete_scraping_job", Input: map[string]any{"scraping_job_id": 9}, Credentials: webscraperIoTestCredentials,
	})
	if err != nil || gotMethod != http.MethodDelete || out.(map[string]any)["ok"] != true {
		t.Fatalf("delete_scraping_job: out=%#v err=%v", out, err)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "webscraper_io.download_scraping_job_json", Input: map[string]any{"scraping_job_id": 9}, Credentials: webscraperIoTestCredentials,
	})
	if err != nil || gotPath != "/scraping-job/9/json" || out.(map[string]any)["row_count"] != 2 {
		t.Fatalf("download_scraping_job_json: out=%#v err=%v", out, err)
	}
}

func TestWebscraperIoValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newWebscraperIoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"bad wsio-secret"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "webscraper_io.get_sitemap", Input: map[string]any{"sitemap_id": 0}, Credentials: webscraperIoTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "webscraper_io.create_sitemap", Input: map[string]any{}, Credentials: webscraperIoTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "webscraper_io.get_account_info", Credentials: webscraperIoTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "wsio-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}
	for _, credentials := range []string{"", "not-json", `{"apiKey":" "}`} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "webscraper_io.get_account_info", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "webscraper_io.unknown", Credentials: webscraperIoTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
