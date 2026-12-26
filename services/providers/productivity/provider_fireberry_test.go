package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func fireberryTestExecutor(t *testing.T, handler http.HandlerFunc) *fireberryExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	return &fireberryExecutor{client: server.Client(), baseURL: server.URL}
}

func fireberryExecute(e *fireberryExecutor, action string, input map[string]any) (any, error) {
	return e.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: `{"apiKey":"fb-secret"}`,
	})
}

func TestFireberryExecutorActions(t *testing.T) {
	t.Parallel()
	var method, path, key string
	var body map[string]any
	e := fireberryTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		method, path, key = r.Method, r.URL.EscapedPath(), r.Header.Get("tokenid")
		if r.Method == http.MethodPost || r.Method == http.MethodPut {
			_ = json.NewDecoder(r.Body).Decode(&body)
		}
		switch {
		case path == "/api/v3/query":
			_, _ = w.Write([]byte(`{"data":{"Records":[{"id":1}]}}`))
		case r.Method == http.MethodGet && strings.HasPrefix(path, "/api/record/"):
			if strings.Count(path, "/") == 3 {
				_, _ = w.Write([]byte(`{"data":{"PrimaryKey":"id","PrimaryField":"name","Total_Records":1,"Page_Size":20,"Page_Number":1,"Records":[{"id":1}]}}`))
				return
			}
			_, _ = w.Write([]byte(`{"data":{"Record":{"id":"1"}}}`))
		case r.Method == http.MethodDelete:
			_, _ = w.Write([]byte(`{"success":true,"message":"deleted"}`))
		default:
			_, _ = w.Write([]byte(`{"success":true,"message":"ok","data":{"Record":{"id":"2"}}}`))
		}
	})

	out, err := fireberryExecute(e, "fireberry.query_records", map[string]any{"objectType": "account", "fields": []any{"id"}})
	if err != nil || method != http.MethodPost || path != "/api/v3/query" || key != "fb-secret" {
		t.Fatalf("query_records: %v %s %s %s", err, method, path, key)
	}
	if len(out.(map[string]any)["records"].([]any)) != 1 {
		t.Fatalf("out = %#v", out)
	}

	out, err = fireberryExecute(e, "fireberry.list_accounts", map[string]any{"pageSize": 20})
	if err != nil || path != "/api/record/account" || out.(map[string]any)["totalRecords"] != float64(1) {
		t.Fatalf("list_accounts: %v %s %#v", err, path, out)
	}

	out, err = fireberryExecute(e, "fireberry.get_contact", map[string]any{"id": "c/1"})
	if err != nil || path != "/api/record/contact/c%2F1" || out.(map[string]any)["record"].(map[string]any)["id"] != "1" {
		t.Fatalf("get_contact: %v %s %#v", err, path, out)
	}

	out, err = fireberryExecute(e, "fireberry.create_account", map[string]any{"fields": map[string]any{"name": "Acme"}})
	if err != nil || method != http.MethodPost || body["name"] != "Acme" || out.(map[string]any)["success"] != true {
		t.Fatalf("create_account: %v %s %#v %#v", err, method, body, out)
	}

	_, err = fireberryExecute(e, "fireberry.update_contact", map[string]any{"id": "c1", "fields": map[string]any{"name": "New"}})
	if err != nil || method != http.MethodPut || path != "/api/record/contact/c1" {
		t.Fatalf("update_contact: %v %s %s", err, method, path)
	}

	_, err = fireberryExecute(e, "fireberry.delete_account", map[string]any{"id": "a1"})
	if err != nil || method != http.MethodDelete || path != "/api/record/account/a1" {
		t.Fatalf("delete_account: %v %s %s", err, method, path)
	}
}

func TestFireberryExecutorValidation(t *testing.T) {
	t.Parallel()
	e := fireberryTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream request: %s", r.URL)
	})
	_, err := fireberryExecute(e, "fireberry.unknown", nil)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"fireberry.query_records", map[string]any{"fields": []any{"id"}}},
		{"fireberry.query_records", map[string]any{"objectType": "account", "fields": "id"}},
		{"fireberry.create_account", map[string]any{}},
		{"fireberry.update_contact", map[string]any{"fields": map[string]any{}}},
		{"fireberry.get_account", map[string]any{"id": ""}},
		{"fireberry.delete_contact", map[string]any{}},
	} {
		_, err = fireberryExecute(e, tc.action, tc.input)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
}

func TestFireberryExecutorErrorsAndRedaction(t *testing.T) {
	t.Parallel()
	e := fireberryTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"Message":"bad tokenid fb-secret"}`))
	})
	_, err := fireberryExecute(e, "fireberry.list_accounts", nil)
	providertest.RequireRuntimeStatus(t, err, "provider_error", 502)
	if strings.Contains(err.Error(), "fb-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	e429 := fireberryTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = fireberryExecute(e429, "fireberry.list_contacts", nil)
	providertest.RequireRuntimeStatus(t, err, "rate_limited", 429)

	bad := fireberryTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`["not-object"]`))
	})
	_, err = fireberryExecute(bad, "fireberry.list_accounts", nil)
	providertest.AssertRuntimeCode(t, err, "provider_error")
}

func TestFireberryExecutorCredentialErrors(t *testing.T) {
	t.Parallel()
	e := fireberryTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {})
	for _, credentials := range []string{"", "not-json", `{"apiKey":""}`} {
		_, err := e.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "fireberry.list_accounts", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}
