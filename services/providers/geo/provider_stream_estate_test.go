package geo

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const streamEstateTestCredentials = `{"apiKey":"estate-secret"}`

func newStreamEstateTestExecutor(t *testing.T, handler http.HandlerFunc) *streamEstateExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewStreamEstateExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestStreamEstateActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantPath   string
		wantQuery  map[string][]string
		wantResult string
	}{
		{
			action: "stream_estate.list_properties",
			input: map[string]any{
				"propertyTypes": []any{float64(0), float64(1)}, "transactionType": float64(0),
				"includedCities": []any{"/cities/30953"}, "page": float64(2), "orderPrice": "asc",
				"additionalQuery": map[string]any{"withCoherentPrice": false},
			},
			wantPath: "/documents/properties",
			wantQuery: map[string][]string{
				"propertyTypes[]": {"0", "1"}, "transactionType": {"0"},
				"includedCities[]": {"/cities/30953"}, "page": {"2"},
				"order[price]": {"asc"}, "withCoherentPrice": {"false"},
			},
			wantResult: "items",
		},
		{
			action:     "stream_estate.get_property",
			input:      map[string]any{"propertyId": "prop-123"},
			wantPath:   "/documents/properties/prop-123",
			wantResult: "property",
		},
		{
			action:     "stream_estate.list_similar_properties",
			input:      map[string]any{"propertyId": "prop-123", "itemsPerPage": float64(5)},
			wantPath:   "/documents/properties/prop-123/similar-properties",
			wantQuery:  map[string][]string{"itemsPerPage": {"5"}},
			wantResult: "items",
		},
		{
			action:     "stream_estate.search_locations",
			input:      map[string]any{"query": "Paris", "excludedCityIds": []any{"/cities/1"}},
			wantPath:   "/public/location-autocomplete",
			wantQuery:  map[string][]string{"query": {"Paris"}, "excludedCitiesIds[]": {"/cities/1"}},
			wantResult: "items",
		},
		{
			action:     "stream_estate.list_cities",
			input:      map[string]any{"name": "Lyon", "insee": []any{"69123"}, "orderName": "desc"},
			wantPath:   "/cities",
			wantQuery:  map[string][]string{"name": {"Lyon"}, "insee[]": {"69123"}, "order[name]": {"desc"}},
			wantResult: "items",
		},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newStreamEstateTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want GET %s", r.Method, r.URL.Path, tc.wantPath)
				}
				if got := r.Header.Get("x-api-key"); got != "estate-secret" {
					t.Errorf("x-api-key = %q", got)
				}
				for key, want := range tc.wantQuery {
					if got := r.URL.Query()[key]; strings.Join(got, ",") != strings.Join(want, ",") {
						t.Errorf("query[%s] = %v, want %v", key, got, want)
					}
				}
				_, _ = w.Write([]byte(`{"@id":"/properties/1","hydra:member":[{"id":1}],"hydra:totalItems":1,"hydra:view":{"@id":"/cities?page=1"}}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: streamEstateTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			record, ok := out.(map[string]any)
			if !ok {
				t.Fatalf("output = %T, want object", out)
			}
			if _, ok := record[tc.wantResult]; !ok {
				t.Fatalf("output missing %s: %v", tc.wantResult, record)
			}
			if tc.wantResult == "items" {
				if total, ok := streamEstateInteger(record["totalItems"]); !ok || total != 1 {
					t.Errorf("totalItems = %v", record["totalItems"])
				}
				if view, ok := record["pagination"].(map[string]any); !ok || view["@id"] == nil {
					t.Errorf("pagination = %v", record["pagination"])
				}
			}
		})
	}
}

func TestStreamEstateValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newStreamEstateTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"detail":"estate-secret rejected"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "stream_estate.list_cities", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "stream_estate.get_property", Credentials: streamEstateTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "stream_estate.search_locations", Credentials: streamEstateTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "stream_estate.list_cities", Credentials: streamEstateTestCredentials})
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "estate-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "stream_estate.unknown", Credentials: streamEstateTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newStreamEstateTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "stream_estate.list_cities", Credentials: streamEstateTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
