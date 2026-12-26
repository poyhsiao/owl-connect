package geo

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const tomtomTestCredentials = `{"apiKey":"tomtom-secret"}`

func newTomtomTestExecutor(t *testing.T, handler http.HandlerFunc) *tomtomExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewTomtomExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestTomtomActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action    string
		input     map[string]any
		wantPath  string
		wantQuery map[string]string
	}{
		{action: "tomtom.fuzzy_search", input: map[string]any{"query": "Amsterdam", "countrySet": []any{"NL", "BE"}}, wantPath: "/search/2/search/Amsterdam.json", wantQuery: map[string]string{"countrySet": "NL,BE"}},
		{action: "tomtom.autocomplete", input: map[string]any{"query": "Amst", "limit": 5}, wantPath: "/search/2/autocomplete/Amst.json", wantQuery: map[string]string{"limit": "5"}},
		{action: "tomtom.nearby_search", input: map[string]any{"lat": 52.37, "lon": 4.89, "radius": 500}, wantPath: "/search/2/nearbySearch/.json", wantQuery: map[string]string{"lat": "52.37", "lon": "4.89", "radius": "500"}},
		{action: "tomtom.geocode", input: map[string]any{"query": "Dam Square"}, wantPath: "/search/2/geocode/Dam%20Square.json"},
		{action: "tomtom.reverse_geocode", input: map[string]any{"lat": 52.37, "lon": 4.89}, wantPath: "/search/2/reverseGeocode/52.37,4.89.json"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newTomtomTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.EscapedPath() != tc.wantPath {
					t.Errorf("request = %s %s, want GET %s", r.Method, r.URL.EscapedPath(), tc.wantPath)
				}
				if got := r.URL.Query().Get("key"); got != "tomtom-secret" {
					t.Errorf("key = %q", got)
				}
				for key, want := range tc.wantQuery {
					if got := r.URL.Query().Get(key); got != want {
						t.Errorf("query %s = %q, want %q", key, got, want)
					}
				}
				_, _ = w.Write([]byte(`{"results":[]}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: tomtomTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if _, ok := out.(map[string]any); !ok {
				t.Fatalf("output = %T, want object", out)
			}
		})
	}
}

func TestTomtomValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newTomtomTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"detailedError":{"message":"tomtom-secret rejected"}}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tomtom.geocode", Credentials: "bad", Input: map[string]any{"query": "Amsterdam"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tomtom.geocode", Credentials: tomtomTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tomtom.fuzzy_search", Credentials: tomtomTestCredentials, Input: map[string]any{"query": "Amsterdam", "lat": 52.37}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tomtom.reverse_geocode", Credentials: tomtomTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tomtom.geocode", Credentials: tomtomTestCredentials, Input: map[string]any{"query": "Amsterdam"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "tomtom-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tomtom.unknown", Credentials: tomtomTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
