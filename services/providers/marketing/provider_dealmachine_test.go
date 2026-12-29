package marketing

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const dealmachineTestCredentials = `{"apiKey":"dm-secret"}`

func newDealmachineTestExecutor(t *testing.T, handler http.HandlerFunc) *dealmachineExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewDealmachineExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestDealmachineActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action, method, path string
		input                map[string]any
		wantQuery            map[string]string
		wantBody             bool
		response             string
		want                 map[string]any
	}{
		{
			"dealmachine.get_account", http.MethodGet, "/account", nil, nil, false,
			`{"data":{"organization":{"id":1,"name":"Acme","createdAt":"2026-01-01"}}}`,
			map[string]any{"organization": map[string]any{"id": float64(1), "name": "Acme", "createdAt": "2026-01-01"}},
		},
		{
			"dealmachine.list_filters", http.MethodGet, "/filters", map[string]any{"page": float64(2)}, map[string]string{"page": "2"}, false,
			`{"data":[{"id":"f1","name":"Owner"}],"pagination":{"page":2,"per_page":20,"total_results":1,"total_pages":1,"has_next_page":false,"has_previous_page":false}}`,
			map[string]any{"data": []any{map[string]any{"id": "f1", "name": "Owner"}}},
		},
		{
			"dealmachine.list_fields", http.MethodGet, "/fields", map[string]any{"search": "owner"}, map[string]string{"search": "owner"}, false,
			`{"data":[{"id":"fld1","name":"owner"}],"pagination":{"page":1,"per_page":20,"total_results":1,"total_pages":1,"has_next_page":false,"has_previous_page":false}}`,
			map[string]any{"data": []any{map[string]any{"id": "fld1", "name": "owner"}}},
		},
		{
			"dealmachine.get_property", http.MethodGet, "/properties/p1", map[string]any{"id": "p1", "enrich": true, "fields": []any{"a", "b"}}, map[string]string{"enrich": "true", "fields": "a,b"}, false,
			`{"data":{"dm_property_id":"p1","full_address":"1 Main St"},"credits":{"used":1}}`,
			map[string]any{"data": map[string]any{"dm_property_id": "p1", "full_address": "1 Main St"}},
		},
		{
			"dealmachine.count_properties", http.MethodPost, "/properties/search/count", map[string]any{"locations": []any{"NY"}}, nil, true,
			`{"total_properties":3,"total_people":0,"total_results":3}`,
			map[string]any{"total_properties": float64(3), "total_results": float64(3)},
		},
		{
			"dealmachine.search_properties", http.MethodPost, "/properties/search", map[string]any{"locations": []any{"NY"}}, nil, true,
			`{"data":[],"totals":{"total":0},"pagination":{"page":1,"per_page":20,"total_results":0,"total_pages":0,"has_next_page":false,"has_previous_page":false}}`,
			map[string]any{"totals": map[string]any{"total": float64(0)},
				"pagination": map[string]any{"page": float64(1), "per_page": float64(20), "total_results": float64(0), "total_pages": float64(0), "has_next_page": false, "has_previous_page": false}},
		},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var gotMethod, gotPath, gotAuth string
			var gotQuery url.Values
			var gotBody map[string]any
			executor := newDealmachineTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				gotMethod, gotPath, gotAuth, gotQuery = r.Method, r.URL.Path, r.Header.Get("Authorization"), r.URL.Query()
				_ = json.NewDecoder(r.Body).Decode(&gotBody)
				_, _ = io.WriteString(w, tc.response)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: dealmachineTestCredentials,
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if gotMethod != tc.method || gotPath != tc.path || gotAuth != "Bearer dm-secret" {
				t.Errorf("request = %s %s auth=%q", gotMethod, gotPath, gotAuth)
			}
			for key, value := range tc.wantQuery {
				if gotQuery.Get(key) != value {
					t.Errorf("query[%q] = %q, want %q", key, gotQuery.Get(key), value)
				}
			}
			if tc.wantBody && len(gotBody) == 0 {
				t.Error("expected JSON body")
			}
			payload, ok := out.(map[string]any)
			if !ok {
				t.Fatalf("payload = %#v", out)
			}
			for key, want := range tc.want {
				if !reflect.DeepEqual(payload[key], want) {
					t.Errorf("%s[%q] = %#v, want %#v", tc.action, key, payload[key], want)
				}
			}
		})
	}
}

func TestDealmachineErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	executor := newDealmachineTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"error":{"message":"bad dm-secret"}}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "dealmachine.get_property", Credentials: dealmachineTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "dealmachine.get_account", Credentials: `{}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "dealmachine.unknown", Credentials: dealmachineTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "dealmachine.get_account", Credentials: dealmachineTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "dm-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
}
