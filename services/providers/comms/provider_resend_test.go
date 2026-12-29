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

const resendTestCredentials = `{"apiKey":"resend-secret"}`

func newResendTestExecutor(t *testing.T, handler http.HandlerFunc) *resendExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewResendExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestResendActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantQuery  map[string]string
		wantBody   map[string]any
	}{
		{action: "resend.send_email", input: map[string]any{"from": "a@example.com", "to": "b@example.com", "subject": "Hi", "html": "<p>Hi</p>"}, wantMethod: http.MethodPost, wantPath: "/emails", wantBody: map[string]any{"subject": "Hi"}},
		{action: "resend.send_batch_emails", input: map[string]any{"emails": []any{map[string]any{"from": "a@example.com", "to": []any{"b@example.com"}, "subject": "Hi", "text": "Hello"}}, "idempotencyKey": "idem-1"}, wantMethod: http.MethodPost, wantPath: "/emails/batch"},
		{action: "resend.list_sent_emails", input: map[string]any{"limit": float64(10)}, wantPath: "/emails", wantQuery: map[string]string{"limit": "10"}},
		{action: "resend.get_sent_email", input: map[string]any{"emailId": "e1"}, wantPath: "/emails/e1"},
		{action: "resend.update_scheduled_email", input: map[string]any{"emailId": "e1", "scheduledAt": "2026-12-27T00:00:00Z"}, wantMethod: http.MethodPatch, wantPath: "/emails/e1", wantBody: map[string]any{"scheduled_at": "2026-12-27T00:00:00Z"}},
		{action: "resend.cancel_scheduled_email", input: map[string]any{"emailId": "e1"}, wantMethod: http.MethodPost, wantPath: "/emails/e1/cancel"},
		{action: "resend.list_sent_email_attachments", input: map[string]any{"emailId": "e1"}, wantPath: "/emails/e1/attachments"},
		{action: "resend.get_sent_email_attachment", input: map[string]any{"emailId": "e1", "attachmentId": "a1"}, wantPath: "/emails/e1/attachments/a1"},
		{action: "resend.list_received_emails", input: map[string]any{"before": "e9"}, wantPath: "/emails/receiving", wantQuery: map[string]string{"before": "e9"}},
		{action: "resend.get_received_email", input: map[string]any{"emailId": "r1"}, wantPath: "/emails/receiving/r1"},
		{action: "resend.list_received_email_attachments", input: map[string]any{"emailId": "r1"}, wantPath: "/emails/receiving/r1/attachments"},
		{action: "resend.get_received_email_attachment", input: map[string]any{"emailId": "r1", "attachmentId": "a1"}, wantPath: "/emails/receiving/r1/attachments/a1"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			method := tc.wantMethod
			if method == "" {
				method = http.MethodGet
			}
			executor := newResendTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != method || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, method, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer resend-secret" {
					t.Errorf("authorization = %q", got)
				}
				if tc.action == "resend.send_batch_emails" && r.Header.Get("idempotency-key") != "idem-1" {
					t.Errorf("idempotency-key = %q", r.Header.Get("idempotency-key"))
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
					for key, want := range tc.wantBody {
						if body[key] != want {
							t.Errorf("body[%s] = %v, want %v", key, body[key], want)
						}
					}
				}
				if strings.Contains(tc.action, "list_") {
					_, _ = w.Write([]byte(`{"has_more":false,"data":[]}`))
					return
				}
				if tc.action == "resend.send_batch_emails" {
					_, _ = w.Write([]byte(`{"data":[{"id":"e1"}]}`))
					return
				}
				_, _ = w.Write([]byte(`{"id":"e1","from":"a@example.com","to":["b@example.com"],"created_at":"2026-01-01","subject":"Hi"}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: resendTestCredentials, Input: tc.input,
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

func TestResendValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newResendTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"name":"invalid_api_key","message":"resend-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "resend.list_sent_emails", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "resend.send_email", Credentials: resendTestCredentials, Input: map[string]any{"from": "a", "to": "b", "subject": "s"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "resend.send_batch_emails", Credentials: resendTestCredentials, Input: map[string]any{"emails": []any{map[string]any{"from": "a"}}}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "resend.list_sent_emails", Credentials: resendTestCredentials, Input: map[string]any{"limit": float64(200)}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "resend.list_sent_emails", Credentials: resendTestCredentials, Input: map[string]any{"after": "a", "before": "b"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "resend.list_sent_emails", Credentials: resendTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "resend-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "resend.unknown", Credentials: resendTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
