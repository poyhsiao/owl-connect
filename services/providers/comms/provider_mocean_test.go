package comms

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const moceanTestCredentials = `{"apiKey":"mocean-secret"}`

func newMoceanTestExecutor(t *testing.T, handler http.HandlerFunc) *moceanExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewMoceanExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestMoceanActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action, method, path, form string
		input                      map[string]any
	}{
		{"mocean.get_balance", http.MethodGet, "/account/balance", "", map[string]any{}},
		{"mocean.list_pricing", http.MethodGet, "/account/pricing", "", map[string]any{"type": "sms", "mcc": "470", "mnc": "01"}},
		{"mocean.get_message_status", http.MethodGet, "/report/message", "", map[string]any{"messageId": "msg-1"}},
		{"mocean.lookup_number", http.MethodPost, "/nl", "mocean-to=%2B886912345678", map[string]any{"to": "+886912345678"}},
		{"mocean.send_sms", http.MethodPost, "/sms", "mocean-from=Sender&mocean-text=Hello&mocean-to=%2B886912345678", map[string]any{"from": "Sender", "to": "+886912345678", "text": "Hello"}},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var gotMethod, gotPath, gotQuery, gotForm, gotAuth string
			executor := newMoceanTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				gotMethod, gotPath, gotQuery, gotAuth = r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Get("Authorization")
				raw, _ := io.ReadAll(r.Body)
				gotForm = string(raw)
				_, _ = io.WriteString(w, `{"status":0,"value":12.5}`)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: moceanTestCredentials,
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if gotMethod != tc.method || gotPath != tc.path || gotAuth != "Bearer mocean-secret" {
				t.Errorf("request = %s %s auth=%q", gotMethod, gotPath, gotAuth)
			}
			if tc.action == "mocean.get_message_status" && !strings.Contains(gotQuery, "mocean-msgid=msg-1") {
				t.Errorf("query = %q", gotQuery)
			}
			if tc.action == "mocean.list_pricing" && !strings.Contains(gotQuery, "mocean-mcc=470") {
				t.Errorf("query = %q", gotQuery)
			}
			if tc.form != "" {
				for _, pair := range strings.Split(tc.form, "&") {
					if !strings.Contains(gotForm, pair) {
						t.Errorf("form = %q, missing %q", gotForm, pair)
					}
				}
				if !strings.Contains(gotForm, "mocean-resp-format=json") {
					t.Errorf("form = %q, missing response format", gotForm)
				}
			}
			payload, ok := out.(map[string]any)
			if !ok || payload["status"] != float64(0) {
				t.Fatalf("payload = %#v", out)
			}
		})
	}
}

func TestMoceanValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newMoceanTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"status":1,"err_msg":"denied mocean-secret"}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mocean.list_pricing", Input: map[string]any{"mcc": "470"}, Credentials: moceanTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mocean.send_sms", Input: map[string]any{}, Credentials: moceanTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mocean.get_balance", Credentials: `{}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mocean.unknown", Credentials: moceanTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mocean.get_balance", Credentials: moceanTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "mocean-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
}
