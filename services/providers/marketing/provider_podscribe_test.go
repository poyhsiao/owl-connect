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

const podscribeTestCredentials = `{"apiKey":"podscribe-secret"}`

func newPodscribeTestExecutor(t *testing.T, handler http.HandlerFunc) *podscribeExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPodscribeExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestPodscribeActions(t *testing.T) {
	t.Parallel()

	t.Run("get_integration_health", func(t *testing.T) {
		t.Parallel()
		var method, path, auth string
		var body map[string]any
		executor := newPodscribeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			method, path, auth = r.Method, r.URL.Path, r.Header.Get("Authorization")
			_ = json.NewDecoder(r.Body).Decode(&body)
			_, _ = io.WriteString(w, `{"status":"ok"}`)
		})
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "podscribe.get_integration_health",
			Input:       map[string]any{"advertiserName": "Acme", "withPixels": true},
			Credentials: podscribeTestCredentials,
		})
		if err != nil {
			t.Fatalf("execute: %v", err)
		}
		if method != http.MethodPost || path != "/api/public/integration-health" || auth != "Bearer podscribe-secret" {
			t.Fatalf("%s %s auth=%q", method, path, auth)
		}
		if body["advertiserName"] != "Acme" || body["withPixels"] != true || out == nil {
			t.Fatalf("body=%#v out=%#v", body, out)
		}
	})

	t.Run("search_episodes", func(t *testing.T) {
		t.Parallel()
		var query string
		executor := newPodscribeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/api/public/episode/search" || r.Method != http.MethodGet {
				t.Errorf("%s %s", r.Method, r.URL.Path)
			}
			query = r.URL.RawQuery
			_, _ = io.WriteString(w, `{"episodes":[]}`)
		})
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "podscribe.search_episodes",
			Input:       map[string]any{"search": "AI", "timeFrame": float64(30), "exact": true, "showFilterIds": []any{float64(1), float64(2)}, "mediaType": []any{"podcast"}},
			Credentials: podscribeTestCredentials,
		})
		if err != nil {
			t.Fatalf("execute: %v", err)
		}
		for _, want := range []string{"search=AI", "timeFrame=30", "exact=true", "showFilterIds=1", "showFilterIds=2", "mediaType=podcast"} {
			if !strings.Contains(query, want) {
				t.Fatalf("query %q missing %q", query, want)
			}
		}
	})

	t.Run("get_show_info", func(t *testing.T) {
		t.Parallel()
		executor := newPodscribeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/api/public/series/episodes/show-1" {
				t.Errorf("path = %s", r.URL.Path)
			}
			_, _ = io.WriteString(w, `{"id":"show-1"}`)
		})
		if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "podscribe.get_show_info", Input: map[string]any{"id": "show-1"}, Credentials: podscribeTestCredentials,
		}); err != nil {
			t.Fatalf("execute: %v", err)
		}
	})
}

func TestPodscribeValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newPodscribeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"message":"podscribe-secret rejected"}`)
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"podscribe.get_integration_health", map[string]any{"withPixels": true}},
		{"podscribe.search_episodes", map[string]any{}},
		{"podscribe.get_show_info", map[string]any{}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: podscribeTestCredentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "podscribe.unknown", Credentials: podscribeTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	for _, credentials := range []string{"", "bad", `{}`, `{"apiKey":" "}`} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "podscribe.get_integration_health", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "podscribe.get_integration_health", Credentials: podscribeTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "podscribe-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	limited := newPodscribeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"message":"slow down"}`)
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "podscribe.get_integration_health", Credentials: podscribeTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
