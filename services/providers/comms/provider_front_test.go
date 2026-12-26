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

func frontTestExecutor(t *testing.T, handler http.HandlerFunc) *frontExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewFrontExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func frontExecute(executor *frontExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestFrontListContacts(t *testing.T) {
	t.Parallel()
	var path, authorization, query string
	executor := frontTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		path, authorization, query = r.URL.Path, r.Header.Get("Authorization"), r.URL.RawQuery
		_, _ = io.WriteString(w, `{"_results":[{"id":"c1","name":"Ada","is_private":false,"handles":[{"handle":"a@b.co","source":"email"}]}],"_pagination":{"next":"https://api2.frontapp.com/contacts?page_token=tok"}}`)
	})

	out, err := frontExecute(executor, "front.list_contacts", map[string]any{"query": "Ada", "limit": float64(10)}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if path != "/contacts" || authorization != "Bearer secret" {
		t.Fatalf("request = %s %q", path, authorization)
	}
	if !strings.Contains(query, "q=Ada") || !strings.Contains(query, "limit=10") {
		t.Fatalf("query = %s", query)
	}
	contact := out.(map[string]any)["contacts"].([]any)[0].(map[string]any)
	if contact["name"] != "Ada" || contact["isPrivate"] != false {
		t.Fatalf("contact = %#v", contact)
	}
	if out.(map[string]any)["pagination"].(map[string]any)["nextPageToken"] != "tok" {
		t.Fatalf("pagination = %#v", out.(map[string]any)["pagination"])
	}
}

func TestFrontCreateAndUpdateContact(t *testing.T) {
	t.Parallel()
	var method, path string
	var body []byte
	executor := frontTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.Path
		body, _ = io.ReadAll(r.Body)
		_, _ = io.WriteString(w, `{"id":"c1","name":"Ada","is_private":false}`)
	})

	out, err := frontExecute(executor, "front.create_contact", map[string]any{
		"contact": map[string]any{"name": "Ada", "listNames": []any{"VIP"}},
		"handles": []any{map[string]any{"handle": "a@b.co", "source": "email"}},
	}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if method != http.MethodPost || path != "/contacts" {
		t.Fatalf("request = %s %s", method, path)
	}
	if !strings.Contains(string(body), `"list_names":["VIP"]`) || !strings.Contains(string(body), `"a@b.co"`) {
		t.Fatalf("body = %s", body)
	}
	if out.(map[string]any)["contact"].(map[string]any)["id"] != "c1" {
		t.Fatalf("output = %#v", out)
	}

	out, err = frontExecute(executor, "front.update_contact", map[string]any{
		"contactId": "c/1",
		"contact":   map[string]any{"name": "Grace"},
	}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if method != http.MethodPatch || path != "/contacts/c/1" || out.(map[string]any)["success"] != true {
		t.Fatalf("request = %s %s out=%#v", method, path, out)
	}
}

func TestFrontValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := frontTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"front.create_contact", nil},
		{"front.get_contact", nil},
		{"front.update_contact", map[string]any{"contactId": "c1"}},
	} {
		_, err := frontExecute(executor, test.action, test.input, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
	_, err := frontExecute(executor, "front.unknown", nil, `{"apiKey":"secret"}`)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
	_, err = frontExecute(executor, "front.list_teammates", nil, `{}`)
	providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)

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
		executor := frontTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(test.status)
			_, _ = io.WriteString(w, test.body)
		})
		_, err := frontExecute(executor, "front.list_teammates", nil, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, test.code)
		if err != nil && strings.Contains(err.Error(), "secret") {
			t.Fatalf("secret leaked: %v", err)
		}
	}
}
