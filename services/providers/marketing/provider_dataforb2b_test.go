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

const dataForB2BTestCredentials = `{"apiKey":"dataforb2b-secret"}`

func newDataForB2BTestExecutor(t *testing.T, handler http.HandlerFunc) *dataForB2BExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewDataForB2BExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestDataForB2BActions(t *testing.T) {
	t.Parallel()

	countFilters := map[string]any{"op": "and", "conditions": []any{map[string]any{"column": "title", "type": "=", "value": "CEO"}}}
	cases := []struct {
		action, method, path string
		input                map[string]any
		response             string
		wantQuery            map[string]string
		wantBody             map[string]any
	}{
		{"dataforb2b.get_account", http.MethodGet, "/account", nil, `{"valid":true,"credits":42}`, nil, nil},
		{"dataforb2b.search_people", http.MethodPost, "/search/people", map[string]any{"count": float64(5)}, `{"results":[]}`, nil, nil},
		{"dataforb2b.search_companies", http.MethodPost, "/search/companies", map[string]any{"count": float64(5)}, `{"results":[]}`, nil, nil},
		{
			"dataforb2b.count_results", http.MethodPost, "/search/count",
			map[string]any{"category": "people", "filters": countFilters}, `{"count":3}`,
			nil, map[string]any{"category": "people", "filters": countFilters},
		},
		{"dataforb2b.enrich_profile", http.MethodPost, "/enrich/profile", map[string]any{"profile_identifier": "ada", "enrich_work_email": true}, `{"profile":{}}`, nil, nil},
		{"dataforb2b.enrich_company", http.MethodPost, "/enrich/company", map[string]any{"company_identifier": "acme"}, `{"company":{}}`, nil, nil},
		{
			"dataforb2b.typeahead", http.MethodGet, "/typeahead",
			map[string]any{"type": "company", "q": "ada"}, `{"suggestions":[]}`,
			map[string]string{"type": "company", "q": "ada"}, nil,
		},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var gotMethod, gotPath, gotAuth string
			var gotQuery url.Values
			var gotBody map[string]any
			executor := newDataForB2BTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				gotMethod, gotPath, gotAuth, gotQuery = r.Method, r.URL.Path, r.Header.Get("api_key"), r.URL.Query()
				_ = json.NewDecoder(r.Body).Decode(&gotBody)
				_, _ = io.WriteString(w, tc.response)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: dataForB2BTestCredentials,
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if gotMethod != tc.method || gotPath != tc.path || gotAuth != "dataforb2b-secret" {
				t.Errorf("request = %s %s auth=%q", gotMethod, gotPath, gotAuth)
			}
			for key, value := range tc.wantQuery {
				if gotQuery.Get(key) != value {
					t.Errorf("query[%q] = %q, want %q", key, gotQuery.Get(key), value)
				}
			}
			if tc.wantBody != nil && !reflect.DeepEqual(gotBody, tc.wantBody) {
				t.Errorf("body = %#v, want %#v", gotBody, tc.wantBody)
			}
			if _, ok := out.(map[string]any); !ok {
				t.Fatalf("payload = %#v", out)
			}
		})
	}
}

func TestDataForB2BValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newDataForB2BTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"detail":"invalid dataforb2b-secret"}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "dataforb2b.enrich_profile", Input: map[string]any{"profile_identifier": "ada"}, Credentials: dataForB2BTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "dataforb2b.typeahead", Input: map[string]any{"type": "people"}, Credentials: dataForB2BTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "dataforb2b.get_account", Credentials: `{}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "dataforb2b.unknown", Credentials: dataForB2BTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "dataforb2b.get_account", Credentials: dataForB2BTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "dataforb2b-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	var gotBody map[string]any
	okExecutor := newDataForB2BTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		_, _ = io.WriteString(w, `{"ok":true}`)
	})
	_, err = okExecutor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "dataforb2b.search_people", Input: map[string]any{
			"filters": map[string]any{"op": "and", "conditions": []any{map[string]any{"column": "x", "type": "bad", "value": "1"}}},
		}, Credentials: dataForB2BTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	if gotBody != nil {
		t.Errorf("invalid filter should not reach upstream: %#v", gotBody)
	}
}
