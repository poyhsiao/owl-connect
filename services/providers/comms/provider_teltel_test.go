package comms

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const teltelTestCredentials = `{"apiKey":"teltel-secret"}`

func newTeltelTestExecutor(t *testing.T, handler http.HandlerFunc) *teltelExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewTeltelExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestTeltelActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantQuery  map[string]string
		wantBody   map[string]any
		response   string
		wantKey    string
	}{
		{
			action: "teltel.get_account_balance", wantPath: "/account/balance",
			response: `{"data":[{"credit":10,"credit_limit":100,"balance":90}]}`, wantKey: "creditLimit",
		},
		{
			action: "teltel.send_sms", input: map[string]any{"from": "A", "to": "B", "message": "hi"},
			wantMethod: http.MethodPost, wantPath: "/sms/text",
			wantBody: map[string]any{"from": "A", "to": "B", "message": "hi"},
			response: `{"data":{"id":42}}`, wantKey: "messageId",
		},
		{
			action: "teltel.list_sms_reports", input: map[string]any{"limit": float64(5)},
			wantPath: "/sms/reports", wantQuery: map[string]string{"limit": "5"},
			response: `{"data":[{"id":1,"state":"delivered","sum":0.5}]}`, wantKey: "reports",
		},
		{
			action: "teltel.get_sms_report", input: map[string]any{"messageId": "m1", "fields": "state"},
			wantPath: "/sms/reports/m1", wantQuery: map[string]string{"fields": "state"},
			response: `{"data":{"id":1,"state":"delivered"}}`, wantKey: "messageId",
		},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			method := tc.wantMethod
			if method == "" {
				method = http.MethodGet
			}
			executor := newTeltelTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != method || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, method, tc.wantPath)
				}
				if got := r.Header.Get("X-API-KEY"); got != "teltel-secret" {
					t.Errorf("X-API-KEY = %q", got)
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
					data, _ := body["data"].(map[string]any)
					for key, want := range tc.wantBody {
						if data[key] != want {
							t.Errorf("body.data[%s] = %v, want %v", key, data[key], want)
						}
					}
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: teltelTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			object, ok := out.(map[string]any)
			if !ok {
				t.Fatalf("output = %T, want object", out)
			}
			if _, ok := object[tc.wantKey]; !ok {
				t.Fatalf("output missing %q: %v", tc.wantKey, object)
			}
		})
	}
}

func TestTeltelValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newTeltelTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"errors":{"title":"teltel-secret rejected"}}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "teltel.send_sms", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "teltel.send_sms", Credentials: teltelTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "teltel.get_sms_report", Credentials: teltelTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "teltel.get_account_balance", Credentials: teltelTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "teltel-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "teltel.unknown", Credentials: teltelTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
