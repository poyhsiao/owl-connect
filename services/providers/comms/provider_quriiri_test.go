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

const quriiriTestCredentials = `{"apiKey":"quriiri-secret","apiBaseUrl":"https://api.quriiri.fi"}`

func newQuriiriTestExecutor(t *testing.T, handler http.HandlerFunc) *quriiriExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewQuriiriExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestQuriiriActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantBody   map[string]any
	}{
		{action: "quriiri.send_sms", input: map[string]any{"sender": "Acme", "destination": "+358401234567", "text": "Hi", "senderType": "alpha", "flash": true}, wantMethod: http.MethodPost, wantPath: "/v1/", wantBody: map[string]any{"sender": "Acme", "destination": "+358401234567", "text": "Hi", "sendertype": "alpha", "flash": true}},
		{action: "quriiri.get_sms_status", input: map[string]any{"deliveryReportId": "dr/1"}, wantPath: "/v2/status/sms/dr%2F1"},
		{action: "quriiri.list_sms_statuses", input: map[string]any{"status": "DELIVERED"}, wantPath: "/v2/status/sms"},
		{action: "quriiri.list_sender_ids", wantPath: "/v2/senderlist/"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			method := tc.wantMethod
			if method == "" {
				method = http.MethodGet
			}
			executor := newQuriiriTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != method || r.URL.EscapedPath() != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.EscapedPath(), method, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer quriiri-secret" {
					t.Errorf("authorization = %q", got)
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
				_, _ = w.Write([]byte(`{"status":"ok","senders":[]}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: quriiriTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if out == nil {
				t.Fatalf("output is nil")
			}
		})
	}
}

func TestQuriiriValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newQuriiriTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"errors":[{"message":"quriiri-secret bad request"}]}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "quriiri.list_sender_ids", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "quriiri.list_sender_ids", Credentials: `{"apiKey":" quriiri-secret ","apiBaseUrl":"https://api.quriiri.fi"}`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "quriiri.get_sms_status", Credentials: quriiriTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "quriiri.list_sender_ids", Credentials: quriiriTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "quriiri-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "quriiri.unknown", Credentials: quriiriTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newQuriiriTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "quriiri.list_sender_ids", Credentials: quriiriTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
