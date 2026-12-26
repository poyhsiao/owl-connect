package marketing

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const simpleAnalyticsTestCredentials = `{"apiKey":"sa-secret","userId":"sa-user"}`

func newSimpleAnalyticsTestExecutor(t *testing.T, handler http.HandlerFunc) *simpleAnalyticsExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSimpleAnalyticsExecutor()
	executor.client, executor.baseURL, executor.eventsURL = server.Client(), server.URL, server.URL+"/events"
	return executor
}

func TestSimpleAnalyticsActions(t *testing.T) {
	t.Parallel()
	var gotPath, gotQuery, gotKey, gotUser, gotBody, gotUA string
	executor := newSimpleAnalyticsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotQuery, gotKey, gotUser, gotUA = r.URL.Path, r.URL.RawQuery, r.Header.Get("Api-Key"), r.Header.Get("User-Id"), r.Header.Get("User-Agent")
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		raw, _ := json.Marshal(body)
		gotBody = string(raw)
		if gotPath == "/events" {
			_, _ = w.Write([]byte(`{"success":true}`))
			return
		}
		if gotPath == "/api/export/datapoints" && strings.Contains(gotQuery, "format=csv") {
			_, _ = w.Write([]byte("date,pageviews\n2026-01-01,3"))
			return
		}
		_, _ = w.Write([]byte(`{"success":true,"websites":[{"hostname":"example.com","pageviews":9}],"pageviews":9}`))
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "simple_analytics.list_websites", Credentials: simpleAnalyticsTestCredentials,
	})
	if err != nil {
		t.Fatalf("list_websites: %v", err)
	}
	if gotKey != "sa-secret" || gotUser != "sa-user" || out.(map[string]any)["websites"].([]any)[0].(map[string]any)["pageviews"] != float64(9) {
		t.Fatalf("list_websites out=%#v key=%s user=%s", out, gotKey, gotUser)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "simple_analytics.get_aggregated_stats", Input: map[string]any{"hostname": "example.com", "includeHistogram": true}, Credentials: simpleAnalyticsTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_aggregated_stats: %v", err)
	}
	if gotPath != "/example.com.json" || !strings.Contains(gotQuery, "histogram") || out.(map[string]any)["raw"] == nil {
		t.Fatalf("path=%s query=%s out=%#v", gotPath, gotQuery, out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "simple_analytics.export_data_points",
		Input:       map[string]any{"hostname": "example.com", "start": "2026-01-01", "end": "2026-01-31"},
		Credentials: simpleAnalyticsTestCredentials,
	})
	if err != nil {
		t.Fatalf("export_data_points: %v", err)
	}
	if out.(map[string]any)["csv"] != "date,pageviews\n2026-01-01,3" {
		t.Fatalf("out=%#v", out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "simple_analytics.send_event",
		Input:       map[string]any{"type": "custom", "hostname": "example.com", "event": "signup", "ua": "TestUA"},
		Credentials: simpleAnalyticsTestCredentials,
	})
	if err != nil {
		t.Fatalf("send_event: %v", err)
	}
	if gotPath != "/events" || gotUA != "TestUA" || !strings.Contains(gotBody, `"event":"signup"`) || out.(map[string]any)["success"] != true {
		t.Fatalf("path=%s ua=%s body=%s out=%#v", gotPath, gotUA, gotBody, out)
	}
}

func TestSimpleAnalyticsValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newSimpleAnalyticsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"invalid sa-secret"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "simple_analytics.get_aggregated_stats", Credentials: simpleAnalyticsTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "simple_analytics.list_websites", Credentials: simpleAnalyticsTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "sa-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}
	for _, credentials := range []string{"", "not-json", `{"apiKey":"k"}`} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "simple_analytics.list_websites", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "simple_analytics.unknown", Credentials: simpleAnalyticsTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
