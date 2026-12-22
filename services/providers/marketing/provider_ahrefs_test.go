package marketing

import (
	"context"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const ahrefsTestCredentials = `{"apiKey":"secret"}`

func newAhrefsTestExecutor(t *testing.T, handler http.HandlerFunc) *AhrefsExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)

	return &AhrefsExecutor{Client: server.Client(), BaseURL: server.URL}
}

func TestAhrefsGetLimitsAndUsage(t *testing.T) {
	t.Parallel()

	executor := newAhrefsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/subscription-info/limits-and-usage" {
			t.Fatalf("request = %s %s", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer secret" {
			t.Fatalf("Authorization = %q", got)
		}
		if got := r.URL.Query().Get("output"); got != "json" {
			t.Fatalf("output = %q", got)
		}
		_, _ = w.Write([]byte(`{"data":{"limits_and_usage":{"units_usage_api_key":12}}}`))
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "ahrefs.get_limits_and_usage",
		Credentials: ahrefsTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_limits_and_usage: %v", err)
	}
	data := out.(map[string]any)["data"].(map[string]any)
	usage := data["limits_and_usage"].(map[string]any)
	if usage["units_usage_api_key"] != float64(12) {
		t.Fatalf("usage = %#v", usage)
	}
}

func TestAhrefsSiteExplorerMetricsQuery(t *testing.T) {
	t.Parallel()

	executor := newAhrefsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/site-explorer/metrics" {
			t.Fatalf("path = %s", r.URL.Path)
		}
		query := r.URL.Query()
		if query.Get("target") != "example.com" || query.Get("date") != "2026-01-01" {
			t.Fatalf("query = %#v", query)
		}
		if query.Get("volume_mode") != "average" || query.Get("protocol") != "https" {
			t.Fatalf("query = %#v", query)
		}
		if _, ok := query["mode"]; ok {
			t.Fatalf("empty mode sent = %#v", query)
		}
		_, _ = w.Write([]byte(`{"metrics":{"organic_traffic":10}}`))
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "ahrefs.get_site_explorer_metrics",
		Credentials: ahrefsTestCredentials,
		Input: map[string]any{
			"target":     "example.com",
			"date":       "2026-01-01",
			"volumeMode": "average",
			"protocol":   "https",
		},
	})
	if err != nil {
		t.Fatalf("get_site_explorer_metrics: %v", err)
	}
	if out.(map[string]any)["data"].(map[string]any)["metrics"].(map[string]any)["organic_traffic"] != float64(10) {
		t.Fatalf("output = %#v", out)
	}
}

func TestAhrefsInputValidation(t *testing.T) {
	t.Parallel()

	executor := newAhrefsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Fatalf("unexpected request")
	})

	cases := []struct {
		name     string
		actionID string
		input    map[string]any
	}{
		{name: "missing target", actionID: "ahrefs.get_site_explorer_metrics", input: map[string]any{"date": "2026-01-01"}},
		{name: "missing date", actionID: "ahrefs.get_site_explorer_metrics", input: map[string]any{"target": "example.com"}},
		{name: "missing country", actionID: "ahrefs.get_keywords_overview", input: map[string]any{"select": "keyword"}},
		{name: "missing select", actionID: "ahrefs.get_keywords_overview", input: map[string]any{"country": "US"}},
		{name: "zero limit", actionID: "ahrefs.get_keywords_overview", input: map[string]any{"country": "US", "select": "keyword", "limit": 0}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    tc.actionID,
				Credentials: ahrefsTestCredentials,
				Input:       tc.input,
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestAhrefsCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newAhrefsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Fatalf("unexpected request")
	})

	for _, credentials := range []string{"", "not json", `{"apiKey":"  "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "ahrefs.get_limits_and_usage",
			Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestAhrefsUpstreamErrors(t *testing.T) {
	t.Parallel()

	cases := []struct {
		status int
		body   string
		code   string
		want   int
	}{
		{status: http.StatusTooManyRequests, body: `{"message":"slow down"}`, code: "rate_limited", want: http.StatusTooManyRequests},
		{status: http.StatusUnauthorized, body: `{"message":"bad key"}`, code: "provider_error", want: http.StatusBadGateway},
		{status: http.StatusBadRequest, body: `{"errors":["bad target"]}`, code: "invalid_input", want: http.StatusUnprocessableEntity},
		{status: http.StatusNotFound, body: `{}`, code: "invalid_input", want: http.StatusUnprocessableEntity},
		{status: http.StatusInternalServerError, body: `oops`, code: "provider_error", want: http.StatusBadGateway},
	}
	for _, tc := range cases {
		t.Run(http.StatusText(tc.status), func(t *testing.T) {
			t.Parallel()

			executor := newAhrefsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			})

			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "ahrefs.get_limits_and_usage",
				Credentials: ahrefsTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, tc.code, tc.want)
		})
	}
}

func TestAhrefsInvalidJSON(t *testing.T) {
	t.Parallel()

	executor := newAhrefsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`not json`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "ahrefs.get_limits_and_usage",
		Credentials: ahrefsTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}
