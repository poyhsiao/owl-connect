package marketing

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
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
		wantField            string
	}{
		{"dealmachine.get_account", http.MethodGet, "/account", nil, nil, false, `{"data":{"organization":{"id":1,"name":"Acme"}}}`, "organization"},
		{"dealmachine.list_filters", http.MethodGet, "/filters", map[string]any{"page": float64(2)}, map[string]string{"page": "2"}, false, `{"filters":[]}`, "filters"},
		{"dealmachine.list_fields", http.MethodGet, "/fields", map[string]any{"search": "owner"}, map[string]string{"search": "owner"}, false, `{"fields":[]}`, "fields"},
		{"dealmachine.get_property", http.MethodGet, "/properties/p1", map[string]any{"id": "p1", "enrich": true, "fields": []any{"a", "b"}}, map[string]string{"enrich": "true", "fields": "a,b"}, false, `{"id":"p1"}`, "id"},
		{"dealmachine.count_properties", http.MethodPost, "/properties/search/count", map[string]any{"locations": []any{"NY"}}, nil, true, `{"count":3}`, "count"},
		{"dealmachine.search_properties", http.MethodPost, "/properties/search", map[string]any{"page": float64(1)}, nil, true, `{"properties":[]}`, "properties"},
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
			if !ok || payload[tc.wantField] == nil {
				t.Fatalf("payload = %#v", out)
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
