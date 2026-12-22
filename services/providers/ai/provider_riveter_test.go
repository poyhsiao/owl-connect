package ai

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestRiveterExecutor(t *testing.T) {
	t.Parallel()

	var authorization string
	var scrapeBody map[string]any
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		authorization = r.Header.Get("Authorization")
		switch r.URL.Path {
		case "/v1/account":
			_, _ = io.WriteString(w, `{"account":{"uuid":"acct-1","name":"Acme"}}`)
		case "/v1/scrape":
			_ = json.NewDecoder(r.Body).Decode(&scrapeBody)
			_, _ = io.WriteString(w, `{"request_status":"success","message":"ok","run_key":"run-1","data":{"url":"https://example.com","text":"hello","base_url_for_links":"https://example.com","status_code":200,"possibly_blocked":false,"credit_used":1,"riveter_app_link":"https://app.riveterhq.com/run-1"}}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"message":"missing"}`)
		}
	})

	executor := NewRiveterExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL+"/v1"

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "riveter.get_account",
		Credentials: `{"apiKey":"secret"}`,
	})
	if err != nil {
		t.Fatalf("get_account: %v", err)
	}
	if authorization != "Bearer secret" || out.(map[string]any)["account"].(map[string]any)["uuid"] != "acct-1" {
		t.Fatalf("authorization = %q, out = %#v", authorization, out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "riveter.scrape",
		Credentials: `{"apiKey":"secret"}`,
		Input:       map[string]any{"url": "https://example.com", "skip_cache": true},
	})
	if err != nil {
		t.Fatalf("scrape: %v", err)
	}
	if scrapeBody["url"] != "https://example.com" || scrapeBody["skip_cache"] != true {
		t.Fatalf("scrape body = %#v", scrapeBody)
	}
	data := out.(map[string]any)["data"].(map[string]any)
	if data["status_code"] != float64(200) || data["credit_used"] != float64(1) || data["url"] != "https://example.com" {
		t.Fatalf("scrape data = %#v", data)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "riveter.get_account"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "riveter.unknown", Credentials: `{"apiKey":"secret"}`})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	errorServer := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"message":"slow down"}`)
	})
	executor.client, executor.baseURL = errorServer.Client(), errorServer.URL
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "riveter.get_account",
		Credentials: `{"apiKey":"secret"}`,
	})
	providertest.AssertRuntimeCode(t, err, "rate_limited")

	invalidServer := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"data":{}}`)
	})
	executor.client, executor.baseURL = invalidServer.Client(), invalidServer.URL
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "riveter.scrape",
		Credentials: `{"apiKey":"secret"}`,
		Input:       map[string]any{"url": "https://example.com"},
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
}
