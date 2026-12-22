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

func opencageTestExecutor(t *testing.T, handler http.HandlerFunc) *opencageExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewOpencageExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestOpencageExecutorForwardAndGeojson(t *testing.T) {
	t.Parallel()
	paths := make(map[string]url.Values)
	executor := opencageTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		paths[r.URL.Path] = r.URL.Query()
		_, _ = io.WriteString(w, `{"results":[{"formatted":"Taipei"}],"status":{"code":200,"message":"OK"}}`)
	})

	if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "opencage.geocode_forward",
		Input:       map[string]any{"q": "Taipei", "limit": float64(5), "abbrv": true, "min_confidence": float64(3)},
		Credentials: `{"apiKey":"secret"}`,
	}); err != nil {
		t.Fatalf("forward: %v", err)
	}
	if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "opencage.geocode_geojson",
		Input:       map[string]any{"q": "Taipei", "roadinfo": false},
		Credentials: `{"apiKey":"secret"}`,
	}); err != nil {
		t.Fatalf("geojson: %v", err)
	}
	forward := paths["/geocode/v1/json"]
	for name, want := range map[string]string{"key": "secret", "q": "Taipei", "limit": "5", "abbrv": "1", "min_confidence": "3"} {
		if got := forward.Get(name); got != want {
			t.Fatalf("%s = %q, want %q", name, got, want)
		}
	}
	if got := paths["/geocode/v1/geojson"].Get("roadinfo"); got != "0" {
		t.Fatalf("roadinfo = %q", got)
	}
}

func TestOpencageExecutorReverse(t *testing.T) {
	t.Parallel()
	var lastQuery url.Values
	executor := opencageTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		lastQuery = r.URL.Query()
		_, _ = io.WriteString(w, `{"results":[],"status":{"code":200,"message":"OK"}}`)
	})

	if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "opencage.geocode_reverse",
		Input:       map[string]any{"q": "25.03,121.56", "normalizecity": true},
		Credentials: `{"apiKey":"secret"}`,
	}); err != nil {
		t.Fatalf("execute: %v", err)
	}
	if lastQuery.Get("q") != "25.03,121.56" || lastQuery.Get("normalizecity") != "1" {
		t.Fatalf("query = %#v", lastQuery)
	}
}

func TestOpencageExecutorInputValidation(t *testing.T) {
	t.Parallel()
	executor := opencageTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, input := range []map[string]any{
		{},
		{"q": ""},
		{"q": "x", "limit": float64(0)},
		{"q": "x", "limit": float64(101)},
		{"q": "x", "min_confidence": float64(11)},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "opencage.geocode_forward",
			Input:       input,
			Credentials: `{"apiKey":"secret"}`,
		})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "opencage.not_an_action", Credentials: `{"apiKey":"secret"}`})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestOpencageExecutorUpstreamErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		status int
		body   string
		code   string
	}{
		{"rate limited", http.StatusTooManyRequests, `{"status":{"message":"quota"}}`, "rate_limited"},
		{"bad request", http.StatusBadRequest, `{"status":{"message":"invalid q"}}`, "provider_error"},
		{"server error", http.StatusInternalServerError, `{"message":"boom"}`, "provider_error"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := opencageTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})

			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "opencage.geocode_forward",
				Input:       map[string]any{"q": "x"},
				Credentials: `{"apiKey":"secret"}`,
			})
			providertest.AssertRuntimeCode(t, err, test.code)
		})
	}
}

func TestOpencageExecutorCredentialValidation(t *testing.T) {
	t.Parallel()
	executor := opencageTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "opencage.geocode_forward",
			Input:       map[string]any{"q": "x"},
			Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}
