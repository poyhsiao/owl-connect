package geo

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestHereGeocodeAndSpatialValidation(t *testing.T) {
	t.Parallel()
	const secret = "here-secret-key"
	var seen url.Values
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/geocode" {
			t.Errorf("path = %s", r.URL.Path)
		}
		seen = r.URL.Query()
		_, _ = w.Write([]byte(`{"items":[{"title":"Berlin"}]}`))
	})

	executor := NewHereExecutor()
	executor.baseURL = server.URL
	creds := `{"apiKey":"` + secret + `"}`

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "here.geocode",
		Credentials: creds,
		Input:       map[string]any{"q": "Berlin", "limit": 5, "lang": "en"},
	})
	if err != nil {
		t.Fatalf("geocode: %v", err)
	}
	if items, ok := out.(map[string]any)["items"].([]any); !ok || len(items) != 1 {
		t.Fatalf("out = %#v", out)
	}
	if seen.Get("apiKey") != secret || seen.Get("q") != "Berlin" || seen.Get("limit") != "5" {
		t.Fatalf("query = %v", seen)
	}

	for _, input := range []map[string]any{
		{},
		{"q": "Berlin", "limit": 0},
		{"q": "Berlin", "limit": 101},
		{"q": 42},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "here.geocode", Credentials: creds, Input: input,
		})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "here.discover", Credentials: creds, Input: map[string]any{"q": "cafe"},
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "here.discover", Credentials: creds,
		Input: map[string]any{"q": "cafe", "at": "52.5,13.4", "in": "circle:52.5,13.4;r=1000"},
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "here.geocode"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "here.unknown", Credentials: creds,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestHereUpstreamErrorAndSecretRedaction(t *testing.T) {
	t.Parallel()
	const secret = "here-secret-upstream"
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("apiKey") == secret && strings.HasPrefix(r.URL.Path, "/lookup") {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error_description":"Invalid apiKey ` + secret + `"}`))
			return
		}
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"Too many requests"}`))
	})

	executor := NewHereExecutor()
	executor.baseURL = server.URL
	creds := `{"apiKey":"` + secret + `"}`

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "here.lookup", Credentials: creds, Input: map[string]any{"id": "place-1"},
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), secret) {
		t.Fatalf("secret leaked in error: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "here.autocomplete", Credentials: creds, Input: map[string]any{"q": "Ber"},
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}

func TestHereAllActionsCallUpstream(t *testing.T) {
	t.Parallel()
	seen := map[string]bool{}
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		seen[r.URL.Path] = true
		_, _ = w.Write([]byte(`{"items":[],"queryTerms":[],"title":"Place","id":"id-1","address":{}}`))
	})
	executor := NewHereExecutor()
	executor.baseURL = server.URL
	creds := `{"apiKey":"key"}`
	cases := []struct {
		action string
		input  map[string]any
		path   string
	}{
		{"here.reverse_geocode", map[string]any{"at": "52.5,13.4"}, "/revgeocode"},
		{"here.discover", map[string]any{"q": "cafe", "in": "circle:52.5,13.4;r=1000"}, "/discover"},
		{"here.autosuggest", map[string]any{"q": "Ber", "at": "52.5,13.4"}, "/autosuggest"},
		{"here.autocomplete", map[string]any{"q": "Ber"}, "/autocomplete"},
		{"here.lookup", map[string]any{"id": "place-1"}, "/lookup"},
	}
	for _, tc := range cases {
		if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: creds, Input: tc.input,
		}); err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if !seen[tc.path] {
			t.Errorf("%s did not hit %s", tc.action, tc.path)
		}
	}
}
