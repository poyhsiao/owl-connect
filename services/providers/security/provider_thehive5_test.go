package security

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func newTheHive5TestExecutor(t *testing.T, handler http.HandlerFunc) (*thehive5Executor, string) {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewTheHive5Executor()
	executor.client = server.Client()
	return executor, `{"apiKey":"thehive-secret","baseUrl":"` + server.URL + `"}`
}

func thehive5TestContext() context.Context {
	return contract.WithNetworkPolicy(context.Background(), contract.NetworkPolicy{AllowPrivateNetwork: true})
}

func TestTheHive5Actions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantBody   map[string]any
	}{
		{action: "thehive5.create_alert", input: map[string]any{"title": "Alert", "severity": float64(3)}, wantMethod: http.MethodPost, wantPath: "/api/v1/alert", wantBody: map[string]any{"title": "Alert"}},
		{action: "thehive5.get_alert", input: map[string]any{"alertId": "a1"}, wantPath: "/api/v1/alert/a1"},
		{action: "thehive5.create_case", input: map[string]any{"title": "Case"}, wantMethod: http.MethodPost, wantPath: "/api/v1/case", wantBody: map[string]any{"title": "Case"}},
		{action: "thehive5.get_case", input: map[string]any{"caseId": "c1"}, wantPath: "/api/v1/case/c1"},
		{action: "thehive5.list_alerts", input: map[string]any{"limit": float64(10), "offset": float64(5)}, wantMethod: http.MethodPost, wantPath: "/api/v1/query", wantBody: map[string]any{"query": []any{map[string]any{"_name": "listAlert"}, map[string]any{"_name": "page", "from": 5, "to": 15}}}},
		{action: "thehive5.list_cases", wantMethod: http.MethodPost, wantPath: "/api/v1/query", wantBody: map[string]any{"query": []any{map[string]any{"_name": "listCase"}, map[string]any{"_name": "page", "from": 0, "to": 100}}}},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			method := tc.wantMethod
			if method == "" {
				method = http.MethodGet
			}
			executor, credentials := newTheHive5TestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != method || r.URL.EscapedPath() != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.EscapedPath(), method, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer thehive-secret" {
					t.Errorf("authorization = %q", got)
				}
				if tc.wantBody != nil {
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("decode body: %v", err)
					}
					if tc.action == "thehive5.list_alerts" || tc.action == "thehive5.list_cases" {
						query, _ := body["query"].([]any)
						if len(query) != 2 {
							t.Errorf("query = %v", body)
						}
					} else {
						for key, want := range tc.wantBody {
							if body[key] != want {
								t.Errorf("body[%s] = %v, want %v", key, body[key], want)
							}
						}
					}
				}
				if tc.action == "thehive5.list_alerts" || tc.action == "thehive5.list_cases" {
					_, _ = w.Write([]byte(`[{"_id":"e1"}]`))
					return
				}
				_, _ = w.Write([]byte(`{"_id":"e1","title":"Example"}`))
			})
			out, err := executor.Execute(thehive5TestContext(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: credentials, Input: tc.input,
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

func TestTheHive5ValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor, credentials := newTheHive5TestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"thehive-secret rejected"}`))
	})

	_, err := executor.Execute(thehive5TestContext(), contract.ExecuteRequest{ActionID: "thehive5.get_alert", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(thehive5TestContext(), contract.ExecuteRequest{ActionID: "thehive5.get_alert", Credentials: `{"apiKey":"thehive-secret","baseUrl":"http://evil.test/path"}`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(thehive5TestContext(), contract.ExecuteRequest{ActionID: "thehive5.get_alert", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(thehive5TestContext(), contract.ExecuteRequest{ActionID: "thehive5.create_case", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "thehive-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(thehive5TestContext(), contract.ExecuteRequest{ActionID: "thehive5.unknown", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
