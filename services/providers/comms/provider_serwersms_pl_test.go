package comms

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const serwersmsPLTestCredentials = `{"apiKey":"serwersms-secret"}`

func newSerwersmsPLTestExecutor(t *testing.T, handler http.HandlerFunc) *serwersmsPLExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSerwersmsPLExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL+"/"
	return executor
}

func TestSerwersmsPLActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action   string
		input    map[string]any
		wantPath string
		wantForm map[string]string
	}{
		{"serwersms_pl.send_sms", map[string]any{"text": "hello", "phone": []any{"+48123456789"}}, "/messages/send_sms.json", map[string]string{"text": "hello", "details": "true", "phone[0]": "+48123456789"}},
		{"serwersms_pl.get_delivery_reports", map[string]any{"id": []any{"1", "2"}}, "/messages/reports.json", map[string]string{"id[0]": "1", "id[1]": "2"}},
		{"serwersms_pl.cancel_scheduled_sms", map[string]any{"id": "7"}, "/messages/delete.json", map[string]string{"id": "7"}},
		{"serwersms_pl.get_account_limits", nil, "/account/limits.json", map[string]string{"show_type": "true"}},
		{"serwersms_pl.list_senders", map[string]any{"type": "1"}, "/senders/index.json", map[string]string{"type": "1"}},
		{"serwersms_pl.add_sender", map[string]any{"name": "Owl"}, "/senders/add.json", map[string]string{"name": "Owl"}},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newSerwersmsPLTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want POST %s", r.Method, r.URL.Path, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer serwersms-secret" {
					t.Errorf("authorization = %q", got)
				}
				if err := r.ParseForm(); err != nil {
					t.Errorf("parse form: %v", err)
				}
				for key, want := range tc.wantForm {
					if got := r.PostForm.Get(key); got != want {
						t.Errorf("form[%s] = %q, want %q", key, got, want)
					}
				}
				_, _ = w.Write([]byte(`{"success":true,"data":[]}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: serwersmsPLTestCredentials, Input: tc.input,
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

func TestSerwersmsPLValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newSerwersmsPLTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"message":"serwersms-secret rejected"}}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "serwersms_pl.get_account_limits", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "serwersms_pl.send_sms", Credentials: serwersmsPLTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "serwersms_pl.add_sender", Credentials: serwersmsPLTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "serwersms_pl.get_account_limits", Credentials: serwersmsPLTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "serwersms-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "serwersms_pl.unknown", Credentials: serwersmsPLTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	bodyError := newSerwersmsPLTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"success":false,"error":{"code":42,"message":"serwersms-secret bad request"}}`))
	})
	_, err = bodyError.Execute(context.Background(), contract.ExecuteRequest{ActionID: "serwersms_pl.list_senders", Credentials: serwersmsPLTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}
}
