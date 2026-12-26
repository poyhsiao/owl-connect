package comms

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const smsAlertTestCredentials = `{"apiKey":"sms-secret"}`

func newSmsAlertTestExecutor(t *testing.T, handler http.HandlerFunc) *smsAlertExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSmsAlertExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestSmsAlertActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantKey    string
		response   string
	}{
		{action: "sms_alert.get_credit_balance", wantPath: "/creditstatus.json", wantKey: "routes",
			response: `{"status":"success","description":{"desc":"credits","routes":[{"route":"promotional","display_name":"Promo","credits":10}]}}`},
		{action: "sms_alert.list_sender_ids", wantPath: "/senderlist.json", wantKey: "senders",
			response: `{"status":"success","description":[{"Senderid":{"sender":"OTPSMS","approved":true,"open":true,"datetime":"2026-01-01"}}]}`},
		{action: "sms_alert.list_templates", input: map[string]any{"limit": 5}, wantPath: "/templatelist.json", wantKey: "templates",
			response: `{"status":"success","description":[{"Smstemplate":{"id":"1","title":"Verify","template":"[otp]","creationdate":"2026-01-01"}}]}`},
		{action: "sms_alert.send_sms", input: map[string]any{"senderId": "OTPSMS", "mobileNumbers": "886912345678", "message": "hi"},
			wantMethod: http.MethodPost, wantPath: "/push.json", wantKey: "batchId",
			response: `{"status":"success","description":{"desc":"submitted","batchid":"b1","batch_dtl":[{"mobileno":"886912345678","msgid":"m1","status":"queued"}]}}`},
		{action: "sms_alert.generate_otp", input: map[string]any{"senderId": "OTPSMS", "mobileNumber": "886912345678", "template": "Code [otp]"},
			wantMethod: http.MethodPost, wantPath: "/mverify.json", wantKey: "batchId",
			response: `{"status":"success","description":{"desc":"sent","batchid":"b2","batch_dtl":[]}}`},
		{action: "sms_alert.validate_otp", input: map[string]any{"mobileNumber": "886912345678", "code": "123456"},
			wantMethod: http.MethodPost, wantPath: "/mverify.json", wantKey: "matched",
			response: `{"status":"success","description":{"desc":"Code matched successfully."}}`},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			method := tc.wantMethod
			if method == "" {
				method = http.MethodGet
			}
			executor := newSmsAlertTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != method || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, method, tc.wantPath)
				}
				if got := r.URL.Query().Get("apikey"); got != "sms-secret" {
					t.Errorf("apikey = %q", got)
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: smsAlertTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			result, ok := out.(map[string]any)
			if !ok {
				t.Fatalf("output = %T, want object", out)
			}
			if _, ok := result[tc.wantKey]; !ok {
				t.Fatalf("missing %q in %#v", tc.wantKey, result)
			}
		})
	}
}

func TestSmsAlertValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newSmsAlertTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"status":"error","description":"invalid username/password sms-secret"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sms_alert.get_credit_balance", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sms_alert.generate_otp", Credentials: smsAlertTestCredentials,
		Input: map[string]any{"senderId": "S", "mobileNumber": "123", "template": "missing token"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sms_alert.send_sms", Credentials: smsAlertTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sms_alert.unknown", Credentials: smsAlertTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sms_alert.get_credit_balance", Credentials: smsAlertTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "sms-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}

	limited := newSmsAlertTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"description":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sms_alert.get_credit_balance", Credentials: smsAlertTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
