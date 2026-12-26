package comms

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const msg91TestCredentials = `{"apiKey":"msg91-secret"}`

func newMsg91TestExecutor(t *testing.T, handler http.HandlerFunc) *msg91Executor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewMsg91Executor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestMsg91Actions(t *testing.T) {
	t.Parallel()

	var gotMethod, gotPath string
	var gotQuery url.Values
	var gotHeader string
	var gotBody map[string]any
	executor := newMsg91TestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath, gotQuery, gotHeader = r.Method, r.URL.Path, r.URL.Query(), r.Header.Get("authkey")
		if r.Body != nil {
			_ = json.NewDecoder(r.Body).Decode(&gotBody)
		}
		_, _ = io.WriteString(w, `{"type":"success","message":"Sent","request_id":"r1"}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "msg91.send_flow_sms",
		Input: map[string]any{
			"templateId": "t1", "recipients": []any{map[string]any{"mobile": "919999999999", "variables": map[string]any{"name": "Ann"}}},
		},
		Credentials: msg91TestCredentials,
	})
	if err != nil {
		t.Fatalf("send_flow_sms: %v", err)
	}
	if gotMethod != http.MethodPost || gotPath != "/api/v5/flow" || gotHeader != "msg91-secret" {
		t.Errorf("got %s %s authkey=%q", gotMethod, gotPath, gotHeader)
	}
	if out.(map[string]any)["accepted"] != true || gotBody["template_id"] != "t1" {
		t.Errorf("out=%#v body=%#v", out, gotBody)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "msg91.send_otp",
		Input:       map[string]any{"mobile": "919999999999", "templateId": "t1", "otpLength": float64(6)},
		Credentials: msg91TestCredentials,
	})
	if err != nil {
		t.Fatalf("send_otp: %v", err)
	}
	if gotPath != "/api/v5/otp" || gotQuery.Get("authkey") != "msg91-secret" || gotQuery.Get("otp_length") != "6" {
		t.Errorf("path=%s query=%v", gotPath, gotQuery)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "msg91.verify_otp",
		Input:       map[string]any{"mobile": "919999999999", "otp": "123456"},
		Credentials: msg91TestCredentials,
	})
	if err != nil {
		t.Fatalf("verify_otp: %v", err)
	}
	if gotMethod != http.MethodGet || gotPath != "/api/v5/otp/verify" || gotQuery.Get("otp") != "123456" || gotHeader != "msg91-secret" {
		t.Errorf("got %s %s query=%v header=%q", gotMethod, gotPath, gotQuery, gotHeader)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "msg91.resend_otp",
		Input:       map[string]any{"mobile": "919999999999", "retryType": "text"},
		Credentials: msg91TestCredentials,
	})
	if err != nil {
		t.Fatalf("resend_otp: %v", err)
	}
	if gotPath != "/api/v5/otp/retry" || gotQuery.Get("retrytype") != "text" || gotQuery.Get("authkey") != "msg91-secret" {
		t.Errorf("path=%s query=%v", gotPath, gotQuery)
	}
}

func TestMsg91ErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	executor := newMsg91TestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"type":"error","message":"Invalid authkey msg91-secret"}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "msg91.resend_otp", Input: map[string]any{"retryType": "voice"}, Credentials: msg91TestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "msg91.send_otp", Credentials: `not-json`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "msg91.unknown", Credentials: msg91TestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "msg91.send_otp", Input: map[string]any{"mobile": "919999999999", "templateId": "t1"}, Credentials: msg91TestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "msg91-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
}
