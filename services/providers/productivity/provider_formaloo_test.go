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

const formalooTestCredentials = `{"apiKey":"fo-key","apiSecret":"fo-secret"}`

func formalooTestExecutor(t *testing.T, handler http.HandlerFunc) *formalooExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v3.0/oauth2/authorization-token/" {
			if r.Header.Get("Authorization") != "Basic fo-secret" || r.Header.Get("x-api-key") != "fo-key" {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"message":"invalid fo-secret"}`))
				return
			}
			_, _ = w.Write([]byte(`{"authorization_token":"jwt-token-123"}`))
			return
		}
		handler(w, r)
	})
	return &formalooExecutor{client: server.Client(), baseURL: server.URL + "/v3.0"}
}

func formalooExecute(e *formalooExecutor, action string, input map[string]any) (any, error) {
	return e.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: action, Input: input, Credentials: formalooTestCredentials,
	})
}

func TestFormalooExecutorActions(t *testing.T) {
	t.Parallel()
	var method, path, query, auth string
	var body map[string]any
	e := formalooTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		method, path, query, auth = r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Get("Authorization")
		if r.Method == http.MethodPost || r.Method == http.MethodPatch {
			_ = json.NewDecoder(r.Body).Decode(&body)
		}
		switch {
		case path == "/v3.0/forms/" && r.Method == http.MethodGet:
			_, _ = w.Write([]byte(`{"count":1,"page_size":10,"page_count":1,"current_page":1,"forms":[{"slug":"f1"}]}`))
		case strings.HasSuffix(path, "/rows/") && r.Method == http.MethodGet:
			_, _ = w.Write([]byte(`{"count":1,"rows":[{"slug":"r1"}]}`))
		case r.Method == http.MethodDelete:
			_, _ = w.Write([]byte(`{"deleted":true}`))
		default:
			_, _ = w.Write([]byte(`{"slug":"r1"}`))
		}
	})

	out, err := formalooExecute(e, "formaloo.list_forms", map[string]any{"page": 1, "pageSize": 10})
	if err != nil || path != "/v3.0/forms/" || auth != "JWT jwt-token-123" || query != "page=1&page_size=10" {
		t.Fatalf("list_forms: %v %s %s %s", err, path, auth, query)
	}
	if out.(map[string]any)["forms"].([]any)[0].(map[string]any)["slug"] != "f1" {
		t.Fatalf("forms = %#v", out)
	}

	out, err = formalooExecute(e, "formaloo.get_form", map[string]any{"formSlug": "f1"})
	if err != nil || path != "/v3.0/forms/f1/" || out.(map[string]any)["form"] == nil {
		t.Fatalf("get_form: %v %s %#v", err, path, out)
	}

	_, err = formalooExecute(e, "formaloo.list_rows", map[string]any{"formSlug": "f1"})
	if err != nil || path != "/v3.0/forms/f1/rows/" {
		t.Fatalf("list_rows: %v %s", err, path)
	}

	out, err = formalooExecute(e, "formaloo.create_row", map[string]any{"formSlug": "f1", "values": map[string]any{"name": "Ada"}, "rowTags": []any{"vip"}})
	if err != nil || method != http.MethodPost || body["name"] != "Ada" || body["row_tags"] == nil || out.(map[string]any)["row"] == nil {
		t.Fatalf("create_row: %v %s %#v %#v", err, method, body, out)
	}

	_, err = formalooExecute(e, "formaloo.get_row", map[string]any{"rowSlug": "r1"})
	if err != nil || path != "/v3.0/rows/r1/" {
		t.Fatalf("get_row: %v %s", err, path)
	}

	_, err = formalooExecute(e, "formaloo.update_row", map[string]any{"rowSlug": "r1", "values": map[string]any{"name": "Bob"}, "status": 1})
	if err != nil || method != http.MethodPatch || body["name"] != "Bob" || body["status"] != float64(1) {
		t.Fatalf("update_row: %v %s %#v", err, method, body)
	}

	_, err = formalooExecute(e, "formaloo.delete_row", map[string]any{"rowSlug": "r1"})
	if err != nil || method != http.MethodDelete || path != "/v3.0/rows/r1/" {
		t.Fatalf("delete_row: %v %s %s", err, method, path)
	}
}

func TestFormalooExecutorValidation(t *testing.T) {
	t.Parallel()
	e := formalooTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream request: %s", r.URL)
	})
	_, err := formalooExecute(e, "formaloo.unknown", nil)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"formaloo.get_form", map[string]any{}},
		{"formaloo.get_row", map[string]any{"rowSlug": ""}},
		{"formaloo.create_row", map[string]any{"formSlug": "f1"}},
		{"formaloo.create_row", map[string]any{"formSlug": "f1", "values": "bad"}},
		{"formaloo.list_forms", map[string]any{"page": 0}},
		{"formaloo.delete_row", map[string]any{}},
	} {
		_, err = formalooExecute(e, tc.action, tc.input)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
}

func TestFormalooExecutorErrorsAndRedaction(t *testing.T) {
	t.Parallel()
	e := formalooTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"bad fo-key fo-secret jwt-token-123"}`))
	})
	_, err := formalooExecute(e, "formaloo.list_forms", nil)
	providertest.RequireRuntimeStatus(t, err, "provider_error", 502)
	for _, secret := range []string{"fo-key", "fo-secret", "jwt-token-123"} {
		if strings.Contains(err.Error(), secret) {
			t.Fatalf("secret %q leaked in error: %v", secret, err)
		}
	}

	e429 := formalooTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = formalooExecute(e429, "formaloo.list_forms", nil)
	providertest.RequireRuntimeStatus(t, err, "rate_limited", 429)
}

func TestFormalooExecutorCredentialErrors(t *testing.T) {
	t.Parallel()
	e := formalooTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {})
	for _, credentials := range []string{"", "not-json", `{"apiKey":"k"}`, `{"apiKey":"","apiSecret":"s"}`} {
		_, err := e.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "formaloo.list_forms", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}
