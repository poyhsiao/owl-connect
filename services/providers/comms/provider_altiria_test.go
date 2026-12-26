package comms

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const altiriaCredentials = `{"username":"alt-user","apiPassword":"alt-secret","dashboardHost":"https://www.altiria.net"}`

func newAltiriaTestExecutor(t *testing.T, handler http.HandlerFunc) *altiriaExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewAltiriaExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestAltiriaActions(t *testing.T) {
	t.Parallel()
	executor := newAltiriaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/rest/") {
			t.Errorf("path = %s", r.URL.Path)
		}
		if !strings.HasPrefix(r.Header.Get("authorization"), "Basic ") {
			t.Errorf("authorization = %q", r.Header.Get("authorization"))
		}
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/rest/sms":
			_, _ = w.Write([]byte(`{"data":[{"id":"m1","to":"+34600000000","message":"hi"}]}`))
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/api/rest/sms/"):
			_, _ = w.Write([]byte(`{"data":[{"id":"m1","to":"+34600000000","message":"hi"}]}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/rest/contacts":
			_, _ = w.Write([]byte(`{"data":[{"id":7,"email":"a@example.com"}],"meta":{"total":1}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/rest/groups":
			_, _ = w.Write([]byte(`{"data":[{"id":3,"name":"VIP"}],"meta":{"total":1}}`))
		case r.Method == http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		default:
			_, _ = w.Write([]byte(`{"data":{"id":7,"email":"a@example.com"}}`))
		}
	})
	ctx := context.Background()
	if out, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "altiria.send_sms", Credentials: altiriaCredentials,
		Input: map[string]any{"to": []any{"+34600000000"}, "from": "brand", "message": "hi"}}); err != nil || out.(map[string]any)["accepted"] != true {
		t.Fatalf("send_sms = %#v, %v", out, err)
	}
	if out, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "altiria.get_sms", Credentials: altiriaCredentials,
		Input: map[string]any{"id": "m1"}}); err != nil || len(out.(map[string]any)["messages"].([]any)) != 1 {
		t.Fatalf("get_sms = %#v, %v", out, err)
	}
	if out, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "altiria.list_contacts", Credentials: altiriaCredentials}); err != nil || len(out.(map[string]any)["contacts"].([]any)) != 1 {
		t.Fatalf("list_contacts = %#v, %v", out, err)
	}
	if out, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "altiria.get_contact", Credentials: altiriaCredentials,
		Input: map[string]any{"id": 7.0}}); err != nil || out.(map[string]any)["contact"].(map[string]any)["id"].(int) != 7 {
		t.Fatalf("get_contact = %#v, %v", out, err)
	}
	contactInput := map[string]any{"email": "a@example.com", "groupsIds": []any{3.0}}
	if out, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "altiria.create_contact", Credentials: altiriaCredentials, Input: contactInput}); err != nil {
		t.Fatalf("create_contact: %v", err)
	} else if out.(map[string]any)["contact"].(map[string]any)["email"] != "a@example.com" {
		t.Fatalf("create_contact = %#v", out)
	}
	contactInput["id"] = 7.0
	if _, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "altiria.update_contact", Credentials: altiriaCredentials, Input: contactInput}); err != nil {
		t.Fatalf("update_contact: %v", err)
	}
	if out, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "altiria.delete_contact", Credentials: altiriaCredentials,
		Input: map[string]any{"id": 7.0}}); err != nil || out.(map[string]any)["deleted"] != true {
		t.Fatalf("delete_contact = %#v, %v", out, err)
	}
	if out, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "altiria.list_groups", Credentials: altiriaCredentials}); err != nil || len(out.(map[string]any)["groups"].([]any)) != 1 {
		t.Fatalf("list_groups = %#v, %v", out, err)
	}
}

func TestAltiriaErrors(t *testing.T) {
	t.Parallel()
	executor := newAltiriaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"message":"alt-secret invalid"}`))
	})
	ctx := context.Background()
	_, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "altiria.list_groups", Credentials: altiriaCredentials})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadRequest)
	if strings.Contains(err.Error(), "alt-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "altiria.list_groups"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "altiria.list_groups", Credentials: altiriaCredentials, Input: map[string]any{"limit": "bad"}})
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "altiria.send_sms", Credentials: altiriaCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "altiria.unknown", Credentials: altiriaCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
