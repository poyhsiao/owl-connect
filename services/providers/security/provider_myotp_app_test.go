package security

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const myOtpAppTestCredentials = `{"apiKey":"myotp-secret"}`

func newMyOtpAppTestExecutor(t *testing.T, handler http.HandlerFunc) *myOtpAppExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewMyOtpAppExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestMyOtpAppActions(t *testing.T) {
	t.Parallel()

	var gotMethod, gotPath, gotKey string
	var gotBody map[string]any
	executor := newMyOtpAppTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath, gotKey = r.Method, r.URL.Path, r.Header.Get("X-API-Key")
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		_, _ = io.WriteString(w, `{"status":"ok","is_valid":true}`)
	})

	cases := []struct {
		action, path string
		input        map[string]any
	}{
		{"myotp_app.generate_otp", "/generate_otp", map[string]any{"phone_number": "15551234567", "channel": "sms", "otp_length": float64(6)}},
		{"myotp_app.verify_otp", "/verify_otp", map[string]any{"otp": "123456", "message_id": "msg-1"}},
		{"myotp_app.extend_otp", "/extend_otp", map[string]any{"message_id": "msg-1", "duration": float64(120)}},
		{"myotp_app.check_otp_status", "/check_otp_status", map[string]any{"message_id": "msg-1"}},
		{"myotp_app.get_transactions_report", "/report", map[string]any{"page": float64(1), "per_page": float64(20)}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			gotBody = nil
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: myOtpAppTestCredentials,
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if gotMethod != http.MethodPost || gotPath != tc.path || gotKey != "myotp-secret" || out == nil {
				t.Errorf("got %s %s key=%q out=%#v", gotMethod, gotPath, gotKey, out)
			}
			if len(gotBody) != len(tc.input) {
				t.Errorf("body=%#v want %#v", gotBody, tc.input)
			}
		})
	}
}

func TestMyOtpAppValidationErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	executor := newMyOtpAppTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"message":"invalid myotp-secret"}`)
	})

	invalid := []struct {
		action string
		input  map[string]any
	}{
		{"myotp_app.generate_otp", map[string]any{"phone_number": "abc"}},
		{"myotp_app.generate_otp", map[string]any{"phone_number": "15551234567", "channel": "fax"}},
		{"myotp_app.verify_otp", map[string]any{"otp": "123456"}},
		{"myotp_app.verify_otp", map[string]any{"otp": "123456", "message_id": "m", "phone_number": "15551234567"}},
		{"myotp_app.extend_otp", map[string]any{"duration": float64(10)}},
		{"myotp_app.get_transactions_report", map[string]any{"per_page": float64(1000)}},
	}
	for _, tc := range invalid {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: myOtpAppTestCredentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "myotp_app.generate_otp", Credentials: `bad-json`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "myotp_app.unknown", Credentials: myOtpAppTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "myotp_app.check_otp_status", Credentials: myOtpAppTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "myotp-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
}
