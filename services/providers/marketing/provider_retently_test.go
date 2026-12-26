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

const retentlyTestCredentials = `{"apiKey":"retently-secret"}`

func newRetentlyTestExecutor(t *testing.T, handler http.HandlerFunc) *retentlyExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewRetentlyExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestRetentlyActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantQuery  map[string]string
		wantBody   map[string]any
	}{
		{action: "retently.get_account_status", wantPath: "/api/v2/ping"},
		{action: "retently.list_customers", input: map[string]any{"email": "ada@example.com", "page": float64(2)}, wantPath: "/api/v2/customers", wantQuery: map[string]string{"email": "ada@example.com", "page": "2"}},
		{action: "retently.get_customer", input: map[string]any{"customerId": "c1"}, wantPath: "/api/v2/customers/c1"},
		{action: "retently.list_feedback", input: map[string]any{"attributes": []any{map[string]any{"name": "score", "op": "eq", "value": "10"}}}, wantPath: "/api/v2/feedback", wantQuery: map[string]string{"attributes[0][name]": "score", "attributes[0][op]": "eq", "attributes[0][value]": "10"}},
		{action: "retently.get_feedback", input: map[string]any{"feedbackId": "f1"}, wantPath: "/api/v2/feedback/f1"},
		{action: "retently.list_templates", wantPath: "/api/v2/templates"},
		{action: "retently.get_template", input: map[string]any{"templateId": "t1"}, wantPath: "/api/v2/templates/t1"},
		{action: "retently.list_campaigns", wantPath: "/api/v2/campaigns"},
		{action: "retently.upsert_customers", input: map[string]any{"subscribers": []any{map[string]any{"email": "ada@example.com"}}}, wantMethod: http.MethodPost, wantPath: "/api/v2/customers", wantBody: map[string]any{"subscribers": []any{map[string]any{"email": "ada@example.com"}}}},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			method := tc.wantMethod
			if method == "" {
				method = http.MethodGet
			}
			executor := newRetentlyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != method || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, method, tc.wantPath)
				}
				if got := r.Header.Get("x-api-key"); got != "retently-secret" {
					t.Errorf("x-api-key = %q", got)
				}
				for key, want := range tc.wantQuery {
					if got := r.URL.Query().Get(key); got != want {
						t.Errorf("query[%s] = %q, want %q", key, got, want)
					}
				}
				if tc.wantBody != nil {
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("decode body: %v", err)
					}
					if jsonString(body["subscribers"]) != jsonString(tc.wantBody["subscribers"]) {
						t.Errorf("body = %v, want %v", body, tc.wantBody)
					}
				}
				_, _ = w.Write([]byte(`{"data":{"account":{"name":"Acme"},"subscribers":[],"responses":[],"templates":[],"campaigns":[]}}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: retentlyTestCredentials, Input: tc.input,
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

func jsonString(value any) string {
	raw, _ := json.Marshal(value)
	return string(raw)
}

func TestRetentlyValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newRetentlyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"retently-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "retently.get_account_status", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "retently.get_customer", Credentials: retentlyTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "retently.upsert_customers", Credentials: retentlyTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "retently.get_account_status", Credentials: retentlyTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "retently-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "retently.unknown", Credentials: retentlyTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
