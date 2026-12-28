package geo

import (
	"context"
	"encoding/base64"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const appleMapsCredentials = `{"teamId":"TEAM123","keyId":"KEY123","privateKey":"` + providertest.AppleTestPrivateKey + `"}`

func newAppleMapsTestExecutor(t *testing.T, handler http.HandlerFunc) *appleMapsExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewAppleMapsExecutor()
	executor.client, executor.origin = server.Client(), server.URL
	return executor
}

func TestAppleMapsActions(t *testing.T) {
	t.Parallel()
	var seen []string
	executor := newAppleMapsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/token" {
			auth := r.Header.Get("authorization")
			parts := strings.Split(strings.TrimPrefix(auth, "Bearer "), ".")
			if len(parts) != 3 {
				t.Errorf("invalid auth JWT: %q", auth)
			} else {
				header, err := base64.RawURLEncoding.DecodeString(parts[0])
				if err != nil || !strings.Contains(string(header), `"alg":"ES256"`) {
					t.Errorf("JWT header = %q, %v", header, err)
				}
			}
			_, _ = w.Write([]byte(`{"accessToken":"maps-access-token","expiresInSeconds":3600}`))
			return
		}
		if r.Header.Get("authorization") != "Bearer maps-access-token" {
			t.Errorf("authorization = %q", r.Header.Get("authorization"))
		}
		seen = append(seen, r.URL.Path+"?"+r.URL.RawQuery)
		_, _ = w.Write([]byte(`{"results":[{"placeId":"place-1"}],"etas":[{"eta":300}],"routes":[{"routeId":"r1"}],"displayMapRegion":null}`))
	})
	ctx := context.Background()
	cases := []struct {
		action string
		input  map[string]any
		want   string
	}{
		{"apple_maps.geocode_address", map[string]any{"query": "Taipei 101"}, "/v1/geocode?q=Taipei+101"},
		{"apple_maps.reverse_geocode", map[string]any{"location": "25.03,121.56"}, "/v1/reverseGeocode?loc=25.03%2C121.56"},
		{"apple_maps.search_places", map[string]any{"query": "coffee", "limitToCountries": []any{"TW"}, "resultTypeFilter": []any{"poi"}}, "/v1/search?"},
		{"apple_maps.autocomplete_search", map[string]any{"query": "cof"}, "/v1/searchAutocomplete?q=cof"},
		{"apple_maps.get_place", map[string]any{"placeId": "place-1"}, "/v1/place/place-1"},
		{"apple_maps.get_places", map[string]any{"placeIds": []any{"a", "b"}}, "/v1/place?ids=a%2Cb"},
		{"apple_maps.get_alternate_place_ids", map[string]any{"placeIds": []any{"a"}}, "/v1/place/alternateIds?ids=a"},
		{"apple_maps.get_directions", map[string]any{"origin": "a", "destination": "b", "transportType": "automobile"}, "/v1/directions?"},
		{"apple_maps.get_etas", map[string]any{"origin": "25,121", "destinations": []any{"25.1,121.1"}}, "/v1/etas?"},
	}
	for _, tc := range cases {
		out, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: tc.action, Credentials: appleMapsCredentials, Input: tc.input})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		body, ok := out.(map[string]any)
		if !ok || body["results"] == nil {
			t.Fatalf("%s output = %#v", tc.action, out)
		}
		if !strings.Contains(seen[len(seen)-1], tc.want) {
			t.Fatalf("%s request = %q, want %q", tc.action, seen[len(seen)-1], tc.want)
		}
	}
	if len(seen) != len(cases) {
		t.Fatalf("requests = %d, want %d", len(seen), len(cases))
	}
}

func TestAppleMapsErrors(t *testing.T) {
	t.Parallel()
	executor := newAppleMapsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/token" {
			_, _ = w.Write([]byte(`{"accessToken":"maps-access-secret-token"}`))
			return
		}
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"error":{"message":"rejected maps-access-secret-token"}}`))
	})
	ctx := context.Background()
	_, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "apple_maps.geocode_address", Credentials: appleMapsCredentials, Input: map[string]any{"query": "x"}})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "maps-access-secret-token") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}
	for _, tc := range []struct {
		credentials string
		action      string
		input       map[string]any
		code        string
	}{
		{"", "apple_maps.geocode_address", map[string]any{"query": "x"}, contract.ErrCredentialInvalid.Code},
		{`{"teamId":"T","keyId":"K","privateKey":"not-pem"}`, "apple_maps.geocode_address", map[string]any{"query": "x"}, contract.ErrCredentialInvalid.Code},
		{appleMapsCredentials, "apple_maps.geocode_address", map[string]any{}, contract.ErrInvalidInput.Code},
		{appleMapsCredentials, "apple_maps.get_place", map[string]any{"placeId": ".."}, contract.ErrInvalidInput.Code},
		{appleMapsCredentials, "apple_maps.get_directions", map[string]any{"origin": "a", "destination": "b", "arrivalDate": "x", "departureDate": "y"}, contract.ErrInvalidInput.Code},
		{appleMapsCredentials, "apple_maps.search_places", map[string]any{"query": "x", "includeAddressCategories": []any{"street"}, "resultTypeFilter": []any{"poi"}}, contract.ErrInvalidInput.Code},
		{appleMapsCredentials, "apple_maps.unknown", map[string]any{}, contract.ErrActionNotFound.Code},
	} {
		_, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: tc.action, Credentials: tc.credentials, Input: tc.input})
		providertest.AssertRuntimeCode(t, err, tc.code)
	}
}
