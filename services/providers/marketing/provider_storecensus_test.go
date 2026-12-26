package marketing

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const storecensusTestCredentials = `{"apiKey":"census-secret"}`

func newStorecensusTestExecutor(t *testing.T, handler http.HandlerFunc) *storecensusExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewStorecensusExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestStorecensusActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantQuery  string
		wantBody   map[string]any
		response   string
	}{
		{
			action: "storecensus.get_website", input: map[string]any{"domain": "example.com", "sections": []any{"overview", "apps"}},
			wantPath: "/website/example.com", wantQuery: "sections=overview%2Capps",
			response: `{"website":{"domain":"example.com"}}`,
		},
		{
			action: "storecensus.search_stores", input: map[string]any{"filters": map[string]any{"country": "US"}, "pageSize": 5},
			wantMethod: http.MethodPost, wantPath: "/stores", wantBody: map[string]any{"pageSize": float64(5)},
			response: `{"data":[{"id":"1"}],"pagination":{"total":1}}`,
		},
		{
			action: "storecensus.list_apps", input: map[string]any{"page": 2, "search": "chat"},
			wantPath: "/apps", wantQuery: "page=2&search=chat",
			response: `{"data":[{"id":"1"}],"pagination":{"total":1}}`,
		},
		{
			action:   "storecensus.list_app_categories",
			wantPath: "/app-categories",
			response: `{"data":[{"name":"Analytics"}],"total":1}`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newStorecensusTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				method := tc.wantMethod
				if method == "" {
					method = http.MethodGet
				}
				if r.Method != method || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, method, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer census-secret" {
					t.Errorf("authorization = %q", got)
				}
				if tc.wantQuery != "" && r.URL.RawQuery != tc.wantQuery {
					t.Errorf("query = %q, want %q", r.URL.RawQuery, tc.wantQuery)
				}
				if tc.wantBody != nil {
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("decode body: %v", err)
					}
					for key, want := range tc.wantBody {
						if body[key] != want {
							t.Errorf("body[%s] = %v, want %v", key, body[key], want)
						}
					}
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: storecensusTestCredentials, Input: tc.input,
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

func TestStorecensusValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newStorecensusTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"census-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "storecensus.list_app_categories", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "storecensus.get_website", Credentials: storecensusTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "storecensus.list_app_categories", Credentials: storecensusTestCredentials})
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "census-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "storecensus.unknown", Credentials: storecensusTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newStorecensusTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "storecensus.list_app_categories", Credentials: storecensusTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
