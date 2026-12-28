package marketing

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const google_analyticsTestCredentials = `{"accessToken":"test-secret","tokenType":"Bearer"}`

func newGoogleAnalyticsTestExecutor(t *testing.T, handler http.HandlerFunc) *GoogleAnalyticsExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewGoogleAnalyticsExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestGoogleAnalyticsActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action string
		input  map[string]any
	}{
		{action: "google_analytics.get_metadata", input: map[string]any{"propertyId": "sample"}},
		{action: "google_analytics.get_property_overview", input: map[string]any{"propertyId": "sample"}},
		{action: "google_analytics.archive_custom_dimension", input: map[string]any{"customDimensionName": "sample"}},
		{action: "google_analytics.archive_custom_metric", input: map[string]any{"customMetricName": "sample"}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			executor := newGoogleAnalyticsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("authorization") != "Bearer test-secret" {
					t.Errorf("missing bearer auth: %q", r.Header.Get("authorization"))
				}
				w.Header().Set("content-type", "application/json")
				_, _ = w.Write([]byte(`{"ok":true}`))
			})
			result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: google_analyticsTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute(%s) failed: %v", tc.action, err)
			}
			record, ok := result.(map[string]any)
			if !ok || record["ok"] != true {
				t.Fatalf("Execute(%s) = %#v", tc.action, result)
			}
		})
	}
}

func TestGoogleAnalyticsValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newGoogleAnalyticsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "google_analytics.get_metadata", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "google_analytics.archive_custom_dimension", Credentials: google_analyticsTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "google_analytics" + ".unknown", Credentials: google_analyticsTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newGoogleAnalyticsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"test-secret rate limited"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "google_analytics.get_metadata", Credentials: google_analyticsTestCredentials, Input: map[string]any{"propertyId": "sample"}})
	if err == nil || strings.Contains(err.Error(), "test-secret") {
		t.Fatalf("error = %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)

	upstream := newGoogleAnalyticsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"message":"upstream failed"}`))
	})
	_, err = upstream.Execute(context.Background(), contract.ExecuteRequest{ActionID: "google_analytics.get_metadata", Credentials: google_analyticsTestCredentials, Input: map[string]any{"propertyId": "sample"}})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}
