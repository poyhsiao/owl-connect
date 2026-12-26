package geo

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func geoapifyTestExecutor(t *testing.T, handler http.HandlerFunc) *geoapifyExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewGeoapifyExecutor()
	executor.baseURL = server.URL
	return executor
}

func TestGeoapifyActions(t *testing.T) {
	t.Parallel()
	credentials := `{"apiKey":"geoapify-secret"}`

	t.Run("forward geocode", func(t *testing.T) {
		t.Parallel()
		var gotPath, gotQuery string
		executor := geoapifyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			gotPath, gotQuery = r.URL.Path, r.URL.Query().Get("text")
			if r.URL.Query().Get("apiKey") != "geoapify-secret" {
				t.Errorf("apiKey query = %q", r.URL.Query().Get("apiKey"))
			}
			_, _ = w.Write([]byte(`{"results":[{"city":"Berlin"}]}`))
		})
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "geoapify.forward_geocode", Credentials: credentials,
			Input: map[string]any{"text": "Berlin", "limit": float64(1)},
		})
		if err != nil {
			t.Fatalf("forward_geocode: %v", err)
		}
		if gotPath != "/v1/geocode/search" || gotQuery != "Berlin" {
			t.Fatalf("upstream = %s text=%q", gotPath, gotQuery)
		}
		results := out.(map[string]any)["results"].([]any)
		if len(results) != 1 {
			t.Fatalf("results = %#v", results)
		}
	})

	t.Run("reverse geocode and autocomplete", func(t *testing.T) {
		t.Parallel()
		executor := geoapifyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/v1/geocode/reverse":
				if r.URL.Query().Get("lat") != "52.52" || r.URL.Query().Get("lon") != "13.405" {
					t.Errorf("query = %s", r.URL.RawQuery)
				}
				_, _ = w.Write([]byte(`{"results":[{"city":"Berlin"}]}`))
			case "/v1/geocode/autocomplete":
				_, _ = w.Write([]byte(`{"results":[{"formatted":"Berlin, Germany"}]}`))
			default:
				t.Errorf("unexpected path %s", r.URL.Path)
			}
		})
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "geoapify.reverse_geocode", Credentials: credentials,
			Input: map[string]any{"lat": 52.52, "lon": 13.405},
		})
		if err != nil {
			t.Fatalf("reverse_geocode: %v", err)
		}
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "geoapify.address_autocomplete", Credentials: credentials,
			Input: map[string]any{"text": "Ber"},
		})
		if err != nil {
			t.Fatalf("address_autocomplete: %v", err)
		}
	})

	t.Run("get route serializes waypoints", func(t *testing.T) {
		t.Parallel()
		var gotWaypoints string
		executor := geoapifyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			gotWaypoints = r.URL.Query().Get("waypoints")
			_, _ = w.Write([]byte(`{"paths":[]}`))
		})
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "geoapify.get_route", Credentials: credentials,
			Input: map[string]any{"waypoints": []any{[]any{13.405, 52.52}, []any{2.3522, 48.8566}}},
		})
		if err != nil {
			t.Fatalf("get_route: %v", err)
		}
		if gotWaypoints != "lonlat:13.405,52.52|lonlat:2.3522,48.8566" {
			t.Fatalf("waypoints = %q", gotWaypoints)
		}
	})

	t.Run("get route matrix", func(t *testing.T) {
		t.Parallel()
		var gotPath, gotBody string
		executor := geoapifyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			gotPath = r.URL.Path
			buf := make([]byte, r.ContentLength)
			_, _ = r.Body.Read(buf)
			gotBody = string(buf)
			_, _ = w.Write([]byte(`{"sources":[]}`))
		})
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "geoapify.get_route_matrix", Credentials: credentials,
			Input: map[string]any{"sources": []any{[]any{13.405, 52.52}}, "targets": []any{[]any{2.3522, 48.8566}}},
		})
		if err != nil {
			t.Fatalf("get_route_matrix: %v", err)
		}
		if gotPath != "/v1/routematrix" || strings.Contains(gotBody, `"mode"`) {
			t.Fatalf("upstream = %s %s", gotPath, gotBody)
		}
		if !strings.Contains(gotBody, `"sources":[[13.405,52.52]]`) {
			t.Fatalf("body = %s", gotBody)
		}
	})
}

func TestGeoapifyErrors(t *testing.T) {
	t.Parallel()
	credentials := `{"apiKey":"geoapify-secret"}`

	t.Run("input validation", func(t *testing.T) {
		t.Parallel()
		executor := NewGeoapifyExecutor()
		for _, tc := range []struct {
			action string
			input  map[string]any
		}{
			{"geoapify.get_route", map[string]any{"waypoints": "not-array"}},
			{"geoapify.get_route", map[string]any{"waypoints": []any{[]any{1}}}},
			{"geoapify.get_route", map[string]any{"waypoints": []any{[]any{"a", "b"}}}},
			{"geoapify.forward_geocode", map[string]any{"limit": "many"}},
			{"geoapify.unknown", map[string]any{}},
		} {
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: tc.action, Credentials: credentials, Input: tc.input})
			if tc.action == "geoapify.unknown" {
				providertest.AssertRuntimeCode(t, err, "action_not_found")
			} else {
				providertest.AssertRuntimeCode(t, err, "invalid_input")
			}
		}
	})

	t.Run("credential errors", func(t *testing.T) {
		t.Parallel()
		executor := NewGeoapifyExecutor()
		for _, cred := range []string{"", "not-json", `{"apiKey":""}`} {
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "geoapify.forward_geocode", Credentials: cred, Input: map[string]any{},
			})
			providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
		}
	})

	t.Run("upstream errors and secret redaction", func(t *testing.T) {
		t.Parallel()
		executor := geoapifyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"message":"rate limit geoapify-secret"}`))
		})
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "geoapify.forward_geocode", Credentials: credentials, Input: map[string]any{},
		})
		if err == nil || strings.Contains(err.Error(), "geoapify-secret") {
			t.Fatalf("expected redacted error, got %v", err)
		}
		providertest.AssertRuntimeCode(t, err, "rate_limited")

		upstream := geoapifyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"message":"bad key"}`))
		})
		_, err = upstream.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "geoapify.forward_geocode", Credentials: credentials, Input: map[string]any{},
		})
		providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	})
}
