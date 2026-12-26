package marketing

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const rocketReachTestCredentials = `{"apiKey":"rr-secret"}`

func newRocketReachTestExecutor(t *testing.T, handler http.HandlerFunc) *rocketReachExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewRocketReachExecutor()
	executor.baseURL = server.URL
	return executor
}

func TestRocketReachActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		check      func(t *testing.T, r *http.Request)
		response   string
	}{
		{
			action: "rocket_reach.get_account", wantMethod: http.MethodGet, wantPath: "/account",
			check: func(t *testing.T, r *http.Request) {
				if r.Header.Get("Api-Key") != "rr-secret" {
					t.Errorf("Api-Key = %q", r.Header.Get("Api-Key"))
				}
			},
			response: `{"current_credits":100}`,
		},
		{
			action: "rocket_reach.search_people", input: map[string]any{"query": map[string]any{"name": "Ada"}, "limit": 5, "page": 2},
			wantMethod: http.MethodPost, wantPath: "/search",
			check: func(t *testing.T, r *http.Request) {
				if r.Header.Get("Api-Key") != "rr-secret" {
					t.Errorf("Api-Key = %q", r.Header.Get("Api-Key"))
				}
			},
			response: `{"profiles":[{"name":"Ada"}],"pagination":{"total":1}}`,
		},
		{
			action: "rocket_reach.lookup_company", input: map[string]any{"domain": "example.com"},
			wantMethod: http.MethodGet, wantPath: "/company/lookup",
			check: func(t *testing.T, r *http.Request) {
				if r.URL.Query().Get("domain") != "example.com" {
					t.Errorf("query = %v", r.URL.Query())
				}
			},
			response: `{"id":17,"name":"Example","domain":"example.com","num_employees":42}`,
		},
		{
			action: "rocket_reach.check_person_status", input: map[string]any{"ids": []any{"1", "2"}},
			wantMethod: http.MethodGet, wantPath: "/person/checkStatus",
			check: func(t *testing.T, r *http.Request) {
				if got := r.URL.Query()["ids"]; len(got) != 2 || got[0] != "1" || got[1] != "2" {
					t.Errorf("ids = %v", got)
				}
			},
			response: `[{"id":1,"status":"complete"}]`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newRocketReachTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.wantMethod || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, tc.wantMethod, tc.wantPath)
				}
				tc.check(t, r)
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: rocketReachTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			result := out.(map[string]any)
			switch tc.action {
			case "rocket_reach.lookup_company":
				company := result["company"].(map[string]any)
				if company["companyId"] != float64(17) || company["numEmployees"] != float64(42) {
					t.Fatalf("unexpected company: %v", company)
				}
			case "rocket_reach.search_people":
				if len(result["profiles"].([]map[string]any)) != 1 {
					t.Fatalf("unexpected profiles: %v", result)
				}
			default:
				if len(result) == 0 {
					t.Fatalf("empty result")
				}
			}
		})
	}
}

func TestRocketReachValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newRocketReachTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"rr-secret throttled"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "rocket_reach.get_account", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "rocket_reach.search_people", Credentials: rocketReachTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "rocket_reach.get_account", Credentials: rocketReachTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "rr-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "rocket_reach.unknown", Credentials: rocketReachTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
