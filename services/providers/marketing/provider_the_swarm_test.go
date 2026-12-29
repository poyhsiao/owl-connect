package marketing

import (
	"context"
	"encoding/json"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const theSwarmTestCredentials = `{"apiKey":"swarm-secret"}`

func newTheSwarmTestExecutor(t *testing.T, handler http.HandlerFunc) *theSwarmExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewTheSwarmExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestTheSwarmActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantBody   map[string]any
		response   string
		wantKey    string
	}{
		{action: "the_swarm.get_credit_usage", wantPath: "/credits/usage", response: `{"usage":5}`, wantKey: "usage"},
		{action: "the_swarm.search_profiles", input: map[string]any{"query": map[string]any{"title": "CEO"}, "limit": float64(1000), "paginationToken": "t1", "stablePagination": true, "inNetworkOnly": true}, wantMethod: http.MethodPost, wantPath: "/v3/profiles/search", wantBody: map[string]any{"pagination_token": "t1", "stable_pagination": true, "in_network_only": true}, response: `{"ids":["p1"],"total_count":1}`, wantKey: "ids"},
		{action: "the_swarm.fetch_profiles", input: map[string]any{"ids": []any{"p1"}, "linkedinNames": []any{"ada"}}, wantMethod: http.MethodPost, wantPath: "/v3/profiles/fetch", wantBody: map[string]any{"ids": []any{"p1"}, "linkedin_names": []any{"ada"}}, response: `{"results":[{"id":"p1"}]}`, wantKey: "profiles"},
		{action: "the_swarm.search_companies", input: map[string]any{"query": map[string]any{"name": "Acme"}}, wantMethod: http.MethodPost, wantPath: "/v3/companies/search", response: `{"ids":["c1"],"total_count":1}`, wantKey: "totalCount"},
		{action: "the_swarm.fetch_companies", input: map[string]any{"ids": []any{"c1"}}, wantMethod: http.MethodPost, wantPath: "/v3/companies/fetch", response: `{"results":[{"id":"c1"}]}`, wantKey: "companies"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			method := tc.wantMethod
			if method == "" {
				method = http.MethodGet
			}
			executor := newTheSwarmTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != method || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, method, tc.wantPath)
				}
				if got := r.Header.Get("x-api-key"); got != "swarm-secret" {
					t.Errorf("x-api-key = %q", got)
				}
				if tc.wantBody != nil {
					var body map[string]any
					_ = json.NewDecoder(r.Body).Decode(&body)
					for key, want := range tc.wantBody {
						if !reflect.DeepEqual(body[key], want) {
							t.Errorf("body[%s] = %v, want %v", key, body[key], want)
						}
					}
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: theSwarmTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if _, ok := out.(map[string]any)[tc.wantKey]; !ok {
				t.Fatalf("output missing %q: %v", tc.wantKey, out)
			}
		})
	}
}

func TestTheSwarmValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newTheSwarmTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"swarm-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "the_swarm.get_credit_usage", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "the_swarm.fetch_profiles", Credentials: theSwarmTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "the_swarm.search_profiles", Credentials: theSwarmTestCredentials, Input: map[string]any{"query": map[string]any{}, "limit": float64(10), "stablePagination": true}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "the_swarm.get_credit_usage", Credentials: theSwarmTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "swarm-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "the_swarm.unknown", Credentials: theSwarmTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
