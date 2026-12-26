package marketing

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const vboutTestCredentials = `{"apiKey":"vbout-secret"}`

func newVboutTestExecutor(t *testing.T, handler http.HandlerFunc) *vboutExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewVboutExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestVboutActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action, method, path, wantParam, wantValue string
		input                                      map[string]any
	}{
		{action: "vbout.get_account", method: http.MethodGet, path: "/App/Me"},
		{action: "vbout.list_lists", method: http.MethodGet, path: "/EmailMarketing/GetLists"},
		{action: "vbout.get_list", method: http.MethodGet, path: "/EmailMarketing/GetList", wantParam: "id", wantValue: "l1",
			input: map[string]any{"listId": "l1"}},
		{action: "vbout.list_contacts", method: http.MethodGet, path: "/EmailMarketing/GetContacts", wantParam: "listid", wantValue: "l1",
			input: map[string]any{"listId": "l1"}},
		{action: "vbout.get_contact", method: http.MethodGet, path: "/EmailMarketing/GetContact", wantParam: "id", wantValue: "c1",
			input: map[string]any{"contactId": "c1"}},
		{action: "vbout.create_contact", method: http.MethodPost, path: "/EmailMarketing/AddContact", wantParam: "listid", wantValue: "l1",
			input: map[string]any{"listId": "l1", "email": "a@b.c"}},
		{action: "vbout.update_contact", method: http.MethodPost, path: "/EmailMarketing/EditContact", wantParam: "id", wantValue: "c1",
			input: map[string]any{"contactId": "c1", "email": "a@b.c"}},
		{action: "vbout.delete_contact", method: http.MethodDelete, path: "/EmailMarketing/DeleteContact", wantParam: "id", wantValue: "c1",
			input: map[string]any{"contactId": "c1", "listId": "l1"}},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newVboutTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.Path != tc.path {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, tc.method, tc.path)
				}
				if got := r.URL.Query().Get("key"); got != "vbout-secret" {
					t.Errorf("key = %q", got)
				}
				if tc.wantParam != "" && r.URL.Query().Get(tc.wantParam) != tc.wantValue {
					t.Errorf("%s = %q, want %q", tc.wantParam, r.URL.Query().Get(tc.wantParam), tc.wantValue)
				}
				_, _ = w.Write([]byte(`{"response":{"header":{"status":"OK"},"data":{"id":"x1"}},"rate-limit":{"remaining":10}}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: vboutTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			result, ok := out.(map[string]any)
			if !ok || result["status"] != "OK" {
				t.Fatalf("output = %#v", out)
			}
		})
	}
}

func TestVboutValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newVboutTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"response":{"header":{"status":"error","message":"invalid vbout-secret"}}}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "vbout.get_account", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "vbout.get_account", Credentials: vboutTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	if strings.Contains(err.Error(), "vbout-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "vbout.unknown", Credentials: vboutTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newVboutTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "vbout.get_account", Credentials: vboutTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
