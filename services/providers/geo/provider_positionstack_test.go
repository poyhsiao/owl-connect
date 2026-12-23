package geo

import (
	"app/services/contract"
	"app/services/providers/providertest"
	"context"
	"io"
	"net/http"
	"net/url"
	"testing"
)

func positionstackTestExecutor(t *testing.T, handler http.HandlerFunc) *positionstackExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPositionstackExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestPositionstackExecutorForwardSendsQuery(t *testing.T) {
	t.Parallel()
	var lastPath string
	var lastQuery url.Values
	executor := positionstackTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		lastPath, lastQuery = r.URL.Path, r.URL.Query()
		_, _ = io.WriteString(w, `{"data":{"request":{"query":"Taipei","limit":2},"results":[{"label":"Taipei","latitude":25.03}]}}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "positionstack.forward_geocode",
		Input: map[string]any{
			"query":           "Taipei",
			"country":         "TW",
			"limit":           float64(2),
			"fields":          []any{"results.latitude"},
			"timezone_module": true,
		},
		Credentials: `{"apiKey":"secret"}`,
	})
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if lastPath != "/forward" {
		t.Fatalf("path = %q", lastPath)
	}
	for name, want := range map[string]string{
		"access_key":      "secret",
		"query":           "Taipei",
		"country":         "TW",
		"limit":           "2",
		"fields":          "results.latitude",
		"timezone_module": "1",
	} {
		if got := lastQuery.Get(name); got != want {
			t.Fatalf("%s = %q, want %q", name, got, want)
		}
	}
	data := out.(map[string]any)["data"].(map[string]any)
	if len(data["results"].([]any)) != 1 {
		t.Fatalf("output = %#v", out)
	}
}

func TestPositionstackExecutorReversePath(t *testing.T) {
	t.Parallel()
	var lastPath string
	executor := positionstackTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		lastPath = r.URL.Path
		_, _ = io.WriteString(w, `{"data":{"results":[]}}`)
	})

	if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "positionstack.reverse_geocode",
		Input:       map[string]any{"query": "25.03,121.56"},
		Credentials: `{"apiKey":"secret"}`,
	}); err != nil {
		t.Fatalf("execute: %v", err)
	}
	if lastPath != "/reverse" {
		t.Fatalf("path = %q", lastPath)
	}
}

func TestPositionstackExecutorInputValidation(t *testing.T) {
	t.Parallel()
	executor := positionstackTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, input := range []map[string]any{
		{},
		{"query": ""},
		{"query": "x", "limit": float64(0)},
		{"query": "x", "limit": float64(81)},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "positionstack.forward_geocode",
			Input:       input,
			Credentials: `{"apiKey":"secret"}`,
		})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "positionstack.unknown", Credentials: `{"apiKey":"secret"}`})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestPositionstackExecutorUpstreamErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		body string
		code string
	}{
		{"usage limit", `{"error":{"code":"usage_limit_reached","message":"quota"}}`, "rate_limited"},
		{"invalid key", `{"error":{"code":"invalid_access_key","message":"bad key"}}`, "provider_error"},
		{"validation", `{"error":{"code":"validation_error","message":"bad query"}}`, "provider_error"},
		{"unknown", `{"error":{"code":"other","message":"boom"}}`, "provider_error"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := positionstackTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, test.body)
			})

			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "positionstack.forward_geocode",
				Input:       map[string]any{"query": "x"},
				Credentials: `{"apiKey":"secret"}`,
			})
			providertest.AssertRuntimeCode(t, err, test.code)
		})
	}
}

func TestPositionstackExecutorCredentialValidation(t *testing.T) {
	t.Parallel()
	executor := positionstackTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "positionstack.forward_geocode",
			Input:       map[string]any{"query": "x"},
			Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}
