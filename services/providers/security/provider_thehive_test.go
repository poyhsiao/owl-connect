package security

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func newTheHiveTestExecutor(t *testing.T, handler http.HandlerFunc) (*thehiveExecutor, string) {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	credentials := fmt.Sprintf(`{"apiKey":"hive-secret","baseUrl":"%s"}`, server.URL)
	return &thehiveExecutor{client: server.Client()}, credentials
}

func TestTheHiveActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		response   string
		wantKey    string
	}{
		{action: "thehive.create_alert", input: map[string]any{"type": "t", "source": "s", "sourceRef": "r", "title": "T", "description": "D"}, wantMethod: http.MethodPost, wantPath: "/api/alert", response: `{"_id":"a1"}`, wantKey: "alert"},
		{action: "thehive.get_alert", input: map[string]any{"alertId": "a1"}, wantPath: "/api/alert/a1", response: `{"_id":"a1"}`, wantKey: "alert"},
		{action: "thehive.list_alerts", wantMethod: http.MethodPost, wantPath: "/api/v1/query", response: `[{"_id":"a1"}]`, wantKey: "alerts"},
		{action: "thehive.create_case", input: map[string]any{"title": "T", "description": "D"}, wantMethod: http.MethodPost, wantPath: "/api/case", response: `{"_id":"c1"}`, wantKey: "case"},
		{action: "thehive.get_case", input: map[string]any{"caseId": "c1"}, wantPath: "/api/case/c1", response: `{"_id":"c1"}`, wantKey: "case"},
		{action: "thehive.list_cases", wantMethod: http.MethodPost, wantPath: "/api/v1/query", response: `[{"_id":"c1"}]`, wantKey: "cases"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			method := tc.wantMethod
			if method == "" {
				method = http.MethodGet
			}
			executor, credentials := newTheHiveTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != method || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, method, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer hive-secret" {
					t.Errorf("authorization = %q", got)
				}
				if r.URL.Path == "/api/v1/query" {
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("decode query: %v", err)
					}
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: credentials, Input: tc.input,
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

func TestTheHiveValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor, credentials := newTheHiveTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"hive-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "thehive.get_case", Credentials: `{"apiKey":"hive-secret"}`})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "thehive.get_case", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "thehive.get_case", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "thehive.list_cases", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "hive-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "thehive.unknown", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
