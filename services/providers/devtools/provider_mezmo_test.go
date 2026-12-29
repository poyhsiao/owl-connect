package devtools

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const mezmoTestCredentials = `{"apiKey":"mezmo-secret"}`

func TestMezmoExecutorActions(t *testing.T) {
	t.Parallel()

	var lastRequest *http.Request
	status := http.StatusOK
	body := `{}`
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		lastRequest = r
		_, _ = io.ReadAll(r.Body)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})

	executor := NewMezmoExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	execute := func(action string, creds string, input map[string]any) (any, error) {
		t.Helper()

		return executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    action,
			Input:       input,
			Credentials: creds,
		})
	}

	status, body = http.StatusOK, `{"isIngesting":true}`
	out, err := execute("mezmo.get_ingestion_status", mezmoTestCredentials, nil)
	if err != nil {
		t.Fatalf("get_ingestion_status: %v", err)
	}
	if lastRequest.URL.Path != "/v1/config/ingestion/status" || lastRequest.Header.Get("Authorization") != "Token mezmo-secret" {
		t.Fatalf("get_ingestion_status = %s %s", lastRequest.URL.Path, lastRequest.Header.Get("Authorization"))
	}
	if out.(map[string]any)["isIngesting"] != true {
		t.Fatalf("get_ingestion_status = %#v", out)
	}

	status, body = http.StatusOK, `{"data":{"totalBytes":123}}`
	out, err = execute("mezmo.get_usage_summary", mezmoTestCredentials, map[string]any{"from": "2026-01-01", "to": "2026-01-02"})
	if err != nil {
		t.Fatalf("get_usage_summary: %v", err)
	}
	if lastRequest.URL.Path != "/v2/usage" || lastRequest.URL.Query().Get("from") != "2026-01-01" {
		t.Fatalf("get_usage_summary = %s %s", lastRequest.URL.Path, lastRequest.URL.RawQuery)
	}
	if out.(map[string]any)["usage"].(map[string]any)["totalBytes"] != float64(123) {
		t.Fatalf("get_usage_summary = %#v", out)
	}

	for _, tc := range []struct{ action, path string }{
		{"mezmo.list_app_usages", "/v1/usage/apps"},
		{"mezmo.list_host_usages", "/v1/usage/hosts"},
		{"mezmo.list_tag_usages", "/v1/usage/tags"},
	} {
		status, body = http.StatusOK, `{"data":[{"name":"a","bytes":10}]}`
		out, err := execute(tc.action, mezmoTestCredentials, map[string]any{"from": "2026-01-01", "to": "2026-01-02", "limit": 5})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if lastRequest.URL.Path != tc.path || lastRequest.URL.Query().Get("limit") != "5" {
			t.Fatalf("%s = %s %s", tc.action, lastRequest.URL.Path, lastRequest.URL.RawQuery)
		}
		if len(out.(map[string]any)["usages"].([]any)) != 1 {
			t.Fatalf("%s = %#v", tc.action, out)
		}
	}

	status, body = http.StatusUnauthorized, `{"message":"bad token mezmo-secret"}`
	_, err = execute("mezmo.get_ingestion_status", mezmoTestCredentials, nil)
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "mezmo-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	status, body = http.StatusTooManyRequests, `{"message":"slow"}`
	_, err = execute("mezmo.get_ingestion_status", mezmoTestCredentials, nil)
	providertest.AssertRuntimeCode(t, err, "rate_limited")
	_, err = execute("mezmo.get_ingestion_status", `{}`, nil)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	_, err = execute("mezmo.get_usage_summary", mezmoTestCredentials, map[string]any{"from": "2026-01-01"})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
}
