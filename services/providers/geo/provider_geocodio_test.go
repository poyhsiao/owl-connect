package geo

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func geocodioTestExecutor(t *testing.T, handler http.HandlerFunc) *geocodioExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewGeocodioExecutor()
	executor.baseURL = server.URL
	return executor
}

func TestGeocodioActions(t *testing.T) {
	t.Parallel()
	credentials := `{"apiKey":"geocodio-secret"}`

	t.Run("single geocode", func(t *testing.T) {
		t.Parallel()
		var gotPath, gotQ, gotKey string
		executor := geocodioTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			gotPath, gotQ, gotKey = r.URL.Path, r.URL.Query().Get("q"), r.URL.Query().Get("api_key")
			_, _ = w.Write([]byte(`{"results":[{"formatted_address":"1109 N Highland St, Arlington VA"}]}`))
		})
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "geocodio.single_geocode", Credentials: credentials,
			Input: map[string]any{"q": "1109 N Highland St, Arlington VA", "limit": float64(1)},
		})
		if err != nil {
			t.Fatalf("single_geocode: %v", err)
		}
		if gotPath != "/v1.12/geocode" || gotQ != "1109 N Highland St, Arlington VA" || gotKey != "geocodio-secret" {
			t.Fatalf("upstream = %s q=%q key=%q", gotPath, gotQ, gotKey)
		}
		results := out.(map[string]any)["results"].([]any)
		if len(results) != 1 {
			t.Fatalf("results = %#v", results)
		}
	})

	t.Run("geocode batch", func(t *testing.T) {
		t.Parallel()
		var gotMethod, gotPath, gotBody string
		executor := geocodioTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			gotMethod, gotPath = r.Method, r.URL.Path
			buf := make([]byte, r.ContentLength)
			_, _ = r.Body.Read(buf)
			gotBody = string(buf)
			_, _ = w.Write([]byte(`{"results":[[{"formatted_address":"A"}],[]]}`))
		})
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "geocodio.geocode_batch", Credentials: credentials,
			Input: map[string]any{"addresses": []any{"1109 N Highland St", "Berlin"}},
		})
		if err != nil {
			t.Fatalf("geocode_batch: %v", err)
		}
		if gotMethod != http.MethodPost || gotPath != "/v1.12/geocode" || !strings.Contains(gotBody, `"Berlin"`) {
			t.Fatalf("upstream = %s %s %s", gotMethod, gotPath, gotBody)
		}
	})

	t.Run("reverse geocode", func(t *testing.T) {
		t.Parallel()
		var gotPath, gotQ string
		executor := geocodioTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			gotPath, gotQ = r.URL.Path, r.URL.Query().Get("q")
			_, _ = w.Write([]byte(`{"results":[{"formatted_address":"X"}]}`))
		})
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "geocodio.single_reverse_geocode", Credentials: credentials,
			Input: map[string]any{"lat": 38.88, "lng": -77.11},
		})
		if err != nil {
			t.Fatalf("single_reverse_geocode: %v", err)
		}
		if gotPath != "/v1.12/reverse" || gotQ != "38.88,-77.11" {
			t.Fatalf("upstream = %s q=%q", gotPath, gotQ)
		}
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "geocodio.batch_reverse_geocode", Credentials: credentials,
			Input: map[string]any{"coordinates": []any{"38.88,-77.11"}},
		})
		if err != nil {
			t.Fatalf("batch_reverse_geocode: %v", err)
		}
	})
}

func TestGeocodioErrors(t *testing.T) {
	t.Parallel()
	credentials := `{"apiKey":"geocodio-secret"}`

	t.Run("input validation", func(t *testing.T) {
		t.Parallel()
		executor := NewGeocodioExecutor()
		for _, tc := range []struct {
			action string
			input  map[string]any
		}{
			{"geocodio.single_geocode", map[string]any{}},
			{"geocodio.geocode_batch", map[string]any{}},
			{"geocodio.batch_reverse_geocode", map[string]any{}},
			{"geocodio.single_reverse_geocode", map[string]any{"lat": "bad", "lng": 1}},
			{"geocodio.unknown", map[string]any{}},
		} {
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: tc.action, Credentials: credentials, Input: tc.input})
			if tc.action == "geocodio.unknown" {
				providertest.AssertRuntimeCode(t, err, "action_not_found")
			} else {
				providertest.AssertRuntimeCode(t, err, "invalid_input")
			}
		}
	})

	t.Run("credential errors", func(t *testing.T) {
		t.Parallel()
		executor := NewGeocodioExecutor()
		for _, cred := range []string{"", "not-json", `{"apiKey":""}`} {
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "geocodio.single_geocode", Credentials: cred, Input: map[string]any{"q": "Berlin"},
			})
			providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
		}
	})

	t.Run("upstream errors and secret redaction", func(t *testing.T) {
		t.Parallel()
		executor := geocodioTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":"slow down geocodio-secret"}`))
		})
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "geocodio.single_geocode", Credentials: credentials, Input: map[string]any{"q": "Berlin"},
		})
		if err == nil || strings.Contains(err.Error(), "geocodio-secret") {
			t.Fatalf("expected redacted error, got %v", err)
		}
		providertest.AssertRuntimeCode(t, err, "rate_limited")

		upstream := geocodioTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"bad key"}`))
		})
		_, err = upstream.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "geocodio.single_geocode", Credentials: credentials, Input: map[string]any{"q": "Berlin"},
		})
		providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	})
}
