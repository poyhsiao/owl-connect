package marketing

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func freshsalesTestExecutor(t *testing.T, handler http.HandlerFunc) *freshsalesExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewFreshsalesExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	executor.overrideBaseURL = true

	return executor
}

func freshsalesExecute(executor *freshsalesExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestFreshsalesListContacts(t *testing.T) {
	t.Parallel()
	var path, authorization string
	var query map[string][]string
	executor := freshsalesTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		path, authorization, query = r.URL.Path, r.Header.Get("Authorization"), r.URL.Query()
		_, _ = io.WriteString(w, `{"contacts":[{"id":1}],"meta":{"total_pages":3}}`)
	})

	out, err := freshsalesExecute(executor, "freshsales.list_contacts", map[string]any{
		"viewId": float64(42), "page": float64(1),
	}, `{"apiKey":"secret","bundleAlias":"acme"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if path != "/api/contacts/view/42" || authorization != "Token token=secret" || query["page"][0] != "1" {
		t.Fatalf("request = %s %q query=%#v", path, authorization, query)
	}
	if out.(map[string]any)["hasMore"] != true || out.(map[string]any)["nextPage"] != 2 {
		t.Fatalf("output = %#v", out)
	}
}

func TestFreshsalesCreateAndDeleteContact(t *testing.T) {
	t.Parallel()
	var method, path string
	var body []byte
	executor := freshsalesTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.Path
		body, _ = io.ReadAll(r.Body)
		_, _ = io.WriteString(w, `{"contact":{"id":7,"email":"a@b.co"}}`)
	})

	out, err := freshsalesExecute(executor, "freshsales.create_contact", map[string]any{
		"contact": map[string]any{"email": "a@b.co"},
	}, `{"apiKey":"secret","bundleAlias":"acme"}`)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if method != http.MethodPost || path != "/api/contacts" || string(body) != `{"contact":{"email":"a@b.co"}}` {
		t.Fatalf("create request = %s %s body=%s", method, path, body)
	}
	if out.(map[string]any)["contact"].(map[string]any)["id"] != float64(7) {
		t.Fatalf("create output = %#v", out)
	}
	out, err = freshsalesExecute(executor, "freshsales.delete_contact", map[string]any{"contactId": float64(7)}, `{"apiKey":"secret","bundleAlias":"acme"}`)
	if err != nil || method != http.MethodDelete || path != "/api/contacts/7" || out.(map[string]any)["deleted"] != true {
		t.Fatalf("delete: method=%s path=%s out=%#v err=%v", method, path, out, err)
	}
}

func TestFreshsalesValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := freshsalesTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"freshsales.list_contacts", nil},
		{"freshsales.get_contact", map[string]any{"contactId": "abc"}},
		{"freshsales.create_contact", nil},
		{"freshsales.update_contact", map[string]any{"contactId": float64(1)}},
		{"freshsales.delete_contact", nil},
	} {
		_, err := freshsalesExecute(executor, test.action, test.input, `{"apiKey":"secret","bundleAlias":"acme"}`)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
	_, err := freshsalesExecute(executor, "freshsales.unknown", nil, `{"apiKey":"secret","bundleAlias":"acme"}`)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
	for _, credentials := range []string{`{}`, `{"apiKey":"secret","bundleAlias":"bad alias"}`} {
		_, err := freshsalesExecute(executor, "freshsales.list_contact_filters", nil, credentials)
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}

	for _, test := range []struct {
		status int
		body   string
		code   string
	}{
		{http.StatusTooManyRequests, `{"message":"slow down"}`, "rate_limited"},
		{http.StatusUnauthorized, `{"message":"bad secret"}`, "provider_error"},
		{http.StatusBadRequest, `{"message":"invalid contact"}`, "invalid_input"},
		{http.StatusOK, `not json`, "provider_error"},
	} {
		executor := freshsalesTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(test.status)
			_, _ = io.WriteString(w, test.body)
		})
		_, err := freshsalesExecute(executor, "freshsales.list_contact_filters", nil, `{"apiKey":"secret","bundleAlias":"acme"}`)
		providertest.AssertRuntimeCode(t, err, test.code)
		if err != nil && strings.Contains(err.Error(), "secret") {
			t.Fatalf("secret leaked: %v", err)
		}
	}
}
