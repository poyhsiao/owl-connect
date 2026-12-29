package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const serphouseTestCredentials = `{"apiKey":"serphouse-secret"}`

func newSerphouseTestExecutor(t *testing.T, handler http.HandlerFunc) *serphouseExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSerphouseExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestSerphouseActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantBody   map[string]any
		response   string
	}{
		{
			action: "serphouse.account_info", wantPath: "/account/info",
			response: `{"status":"success","msg":"ok","results":{"email":"a@b.com","api_key":"serphouse-secret"}}`,
		},
		{
			action: "serphouse.list_domains", wantPath: "/domain/list",
			response: `{"status":"success","msg":"ok","results":["example.com"]}`,
		},
		{
			action: "serphouse.list_languages", input: map[string]any{"type": "region"},
			wantPath: "/language/list/region",
			response: `{"status":"success","msg":"ok","results":{"us":"United States"}}`,
		},
		{
			action: "serphouse.search_locations", input: map[string]any{"q": "Taipei", "type": "region"},
			wantPath: "/location/search",
			response: `{"status":"success","msg":"ok","results":[{"name":"Taipei"}]}`,
		},
		{
			action:     "serphouse.search_web",
			input:      map[string]any{"q": "owl", "domain": "google.com", "lang": "en", "device": "desktop", "page": 2},
			wantMethod: http.MethodPost, wantPath: "/serp/live",
			wantBody: map[string]any{"q": "owl", "serp_type": "web", "page": float64(2)},
			response: `{"status":"success","msg":"ok","results":{"search_metadata":{"id":"1"},"search_parameters":{"q":"owl"},"results":{"organic":[]}}}`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			method := tc.wantMethod
			if method == "" {
				method = http.MethodGet
			}
			executor := newSerphouseTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != method || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, method, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer serphouse-secret" {
					t.Errorf("authorization = %q", got)
				}
				if tc.action == "serphouse.search_locations" {
					if r.URL.Query().Get("q") != "Taipei" || r.URL.Query().Get("type") != "region" {
						t.Errorf("query = %v", r.URL.Query())
					}
				}
				if tc.wantBody != nil {
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("decode body: %v", err)
					}
					data, _ := body["data"].(map[string]any)
					for key, want := range tc.wantBody {
						if data[key] != want {
							t.Errorf("data[%s] = %v, want %v", key, data[key], want)
						}
					}
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: serphouseTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			record, ok := out.(map[string]any)
			if !ok {
				t.Fatalf("output = %T, want object", out)
			}
			if tc.action == "serphouse.account_info" {
				account, _ := record["account"].(map[string]any)
				if _, leaked := account["api_key"]; leaked {
					t.Fatalf("account must omit api_key")
				}
			}
		})
	}
}

func TestSerphouseValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newSerphouseTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"status":"error","msg":"serphouse-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "serphouse.account_info", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "serphouse.list_languages", Credentials: serphouseTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "serphouse.search_web", Credentials: serphouseTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "serphouse.account_info", Credentials: serphouseTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "serphouse-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "serphouse.unknown", Credentials: serphouseTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newSerphouseTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"status":"error","msg":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "serphouse.list_domains", Credentials: serphouseTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
