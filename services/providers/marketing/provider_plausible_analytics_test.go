package marketing

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const plausibleAnalyticsTestCredentials = `{"apiKey":"plausible-secret","siteId":"example.com"}`

func newPlausibleAnalyticsTestExecutor(t *testing.T, handler http.HandlerFunc) *plausibleAnalyticsExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPlausibleAnalyticsExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestPlausibleAnalyticsActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		path   string
		auth   string
		check  func(t *testing.T, body map[string]any)
	}{
		{
			"plausible_analytics.query_stats",
			map[string]any{"date_range": "7d", "metrics": []any{"visitors"}, "dimensions": []any{"event:page"}},
			"/api/v2/query", "Bearer plausible-secret",
			func(t *testing.T, body map[string]any) {
				if body["site_id"] != "example.com" || body["date_range"] != "7d" {
					t.Fatalf("body = %#v", body)
				}
				if dims := body["dimensions"].([]any); len(dims) != 1 || dims[0] != "event:page" {
					t.Fatalf("dimensions = %#v", dims)
				}
			},
		},
		{
			"plausible_analytics.get_timeseries_stats",
			map[string]any{"date_range": "30d", "metrics": []any{"visitors"}, "interval": "date"},
			"/api/v2/query", "Bearer plausible-secret",
			func(t *testing.T, body map[string]any) {
				if dims := body["dimensions"].([]any); len(dims) != 1 || dims[0] != "date" {
					t.Fatalf("dimensions = %#v", dims)
				}
			},
		},
		{
			"plausible_analytics.get_breakdown_stats",
			map[string]any{"date_range": "7d", "metrics": []any{"visitors"}, "dimension": "visit:source"},
			"/api/v2/query", "Bearer plausible-secret",
			func(t *testing.T, body map[string]any) {
				if dims := body["dimensions"].([]any); len(dims) != 1 || dims[0] != "visit:source" {
					t.Fatalf("dimensions = %#v", dims)
				}
			},
		},
		{
			"plausible_analytics.record_event",
			map[string]any{"name": "signup", "url": "https://example.com/pricing", "props": map[string]any{"plan": "pro"}},
			"/api/event", "",
			func(t *testing.T, body map[string]any) {
				if body["domain"] != "example.com" || body["name"] != "signup" {
					t.Fatalf("body = %#v", body)
				}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var path, auth string
			var body map[string]any
			executor := newPlausibleAnalyticsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				path, auth = r.URL.Path, r.Header.Get("Authorization")
				if r.Method != http.MethodPost {
					t.Errorf("method = %s", r.Method)
				}
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Errorf("decode: %v", err)
				}
				_, _ = io.WriteString(w, `{"results":[{"visitors":12}]}`)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: plausibleAnalyticsTestCredentials,
			})
			if err != nil {
				t.Fatalf("execute: %v", err)
			}
			if path != tc.path || auth != tc.auth || out == nil {
				t.Fatalf("path=%q auth=%q out=%#v", path, auth, out)
			}
			tc.check(t, body)
		})
	}
}

func TestPlausibleAnalyticsValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newPlausibleAnalyticsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"message":"plausible-secret invalid"}`)
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"plausible_analytics.query_stats", map[string]any{"date_range": "7d"}},
		{"plausible_analytics.get_timeseries_stats", map[string]any{"date_range": "7d", "metrics": []any{"visitors"}, "interval": ""}},
		{"plausible_analytics.record_event", map[string]any{"name": "signup"}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: plausibleAnalyticsTestCredentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "plausible_analytics.unknown", Credentials: plausibleAnalyticsTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":"plausible-secret"}`} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "plausible_analytics.query_stats",
			Input:       map[string]any{"date_range": "7d", "metrics": []any{"visitors"}},
			Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "plausible_analytics.query_stats",
		Input:       map[string]any{"date_range": "7d", "metrics": []any{"visitors"}},
		Credentials: plausibleAnalyticsTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "plausible-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	limited := newPlausibleAnalyticsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"message":"slow down"}`)
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "plausible_analytics.record_event",
		Input:       map[string]any{"name": "signup", "url": "https://example.com"},
		Credentials: plausibleAnalyticsTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
