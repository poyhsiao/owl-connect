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

const justcallTestCredentials = `{"apiKey":"key","apiSecret":"secret"}`

func newJustcallTestExecutor(t *testing.T, handler http.HandlerFunc) *JustcallExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	return &JustcallExecutor{Client: server.Client(), BaseURL: server.URL}
}

func TestJustcallActions(t *testing.T) {
	t.Parallel()

	executor := newJustcallTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "key:secret" {
			t.Errorf("Authorization = %q", got)
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v2.1/contacts":
			_, _ = w.Write([]byte(`{"data":[{"id":1}],"pagination":{"page":1}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v2.1/contacts/1":
			_, _ = w.Write([]byte(`{"data":{"id":1,"first_name":"Ada"}}`))
		case r.Method == http.MethodPost && r.URL.Path == "/v2.1/contacts":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["contact_number"] != "+15551234" {
				t.Errorf("body = %#v", body)
			}
			_, _ = w.Write([]byte(`{"data":{"id":2}}`))
		case r.Method == http.MethodPut && (r.URL.Path == "/v2.1/contacts" || r.URL.Path == "/v2.1/contacts/status"):
			_, _ = w.Write([]byte(`{"data":{"id":1}}`))
		case r.Method == http.MethodDelete && r.URL.Path == "/v2.1/contacts":
			_, _ = w.Write([]byte(`{"data":{"deleted":true}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v2.1/users":
			_, _ = w.Write([]byte(`{"data":[{"id":3}]}`))
		case r.Method == http.MethodGet && (r.URL.Path == "/v2.1/users/3" || r.URL.Path == "/v2.1/users/1"):
			_, _ = w.Write([]byte(`{"data":{"id":3,"name":"Ada"}}`))
		default:
			t.Errorf("request = %s %s", r.Method, r.URL.String())
			w.WriteHeader(http.StatusNotFound)
		}
	})

	for _, action := range []string{"justcall.list_contacts", "justcall.list_users"} {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: action, Credentials: justcallTestCredentials,
		})
		if err != nil || len(out.(map[string]any)["records"].([]any)) != 1 {
			t.Fatalf("%s = %#v, %v", action, out, err)
		}
	}
	for _, action := range []string{"justcall.get_contact", "justcall.get_user"} {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: action, Credentials: justcallTestCredentials, Input: map[string]any{"id": 1},
		})
		if err != nil || out.(map[string]any)["record"] == nil {
			t.Fatalf("%s = %#v, %v", action, out, err)
		}
	}
	for _, action := range []string{"justcall.create_contact", "justcall.update_contact", "justcall.update_contact_status", "justcall.delete_contact"} {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: action, Credentials: justcallTestCredentials,
			Input: map[string]any{"id": 1, "firstName": "Ada", "contactNumber": "+15551234", "addTo": "hot"},
		})
		if err != nil || out.(map[string]any)["record"] == nil {
			t.Fatalf("%s = %#v, %v", action, out, err)
		}
	}
}

func TestJustcallValidationCredentialAndErrors(t *testing.T) {
	t.Parallel()

	executor := newJustcallTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"key:secret rejected"}`))
	})
	for _, req := range []contract.ExecuteRequest{
		{ActionID: "justcall.get_contact", Credentials: justcallTestCredentials},
		{ActionID: "justcall.get_user", Credentials: justcallTestCredentials, Input: map[string]any{"id": "abc"}},
		{ActionID: "justcall.create_contact", Credentials: justcallTestCredentials},
		{ActionID: "justcall.update_contact", Credentials: justcallTestCredentials},
		{ActionID: "justcall.update_contact_status", Credentials: justcallTestCredentials, Input: map[string]any{"id": 1}},
	} {
		_, err := executor.Execute(context.Background(), req)
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}
	for _, credentials := range []string{"", "not json", `{"apiKey":"key"}`, `{"apiKey":"","apiSecret":"secret"}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "justcall.list_contacts", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "justcall.list_contacts", Credentials: justcallTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "justcall.unknown", Credentials: justcallTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, contract.ErrActionNotFound.Code, http.StatusNotFound)
}
