package devtools

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func flotiqTestExecutor(t *testing.T, handler http.HandlerFunc) *flotiqExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	return &flotiqExecutor{client: server.Client(), baseURL: server.URL}
}

func flotiqExecute(e *flotiqExecutor, action string, input map[string]any) (any, error) {
	return e.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: `{"apiKey":"fq-secret"}`,
	})
}

func TestFlotiqExecutorActions(t *testing.T) {
	t.Parallel()
	var method, path, key, mode string
	var query url.Values
	e := flotiqTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		method, path, key, mode = r.Method, r.URL.EscapedPath(), r.Header.Get("X-AUTH-TOKEN"), r.Header.Get("X-MODE")
		query = r.URL.Query()
		if method == http.MethodDelete {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		_, _ = w.Write([]byte(`{"id":"o1"}`))
	})

	out, err := flotiqExecute(e, "flotiq.get_content_type", map[string]any{"contentType": "product", "resolveRef": true})
	if err != nil || method != http.MethodGet || path != "/api/v1/internal/contenttype/product" || query.Get("resolveRef") != "true" || key != "fq-secret" {
		t.Fatalf("get_content_type: %v %s %s %#v", err, method, path, query)
	}
	if out.(map[string]any)["contentType"] == nil {
		t.Fatalf("out = %#v", out)
	}

	_, err = flotiqExecute(e, "flotiq.list_content_objects", map[string]any{
		"contentType": "product", "limit": 5, "preview": true, "filters": map[string]any{"name": "x"},
	})
	if err != nil || path != "/api/v1/content/product" || mode != "preview" || query.Get("limit") != "5" || query.Get("filters") != `{"name":"x"}` {
		t.Fatalf("list_content_objects: %v %s %s %#v", err, path, mode, query)
	}

	out, err = flotiqExecute(e, "flotiq.create_content_object", map[string]any{"contentType": "product", "content": map[string]any{"name": "x"}})
	if err != nil || method != http.MethodPost || out.(map[string]any)["object"] == nil {
		t.Fatalf("create_content_object: %v %s %#v", err, method, out)
	}

	out, err = flotiqExecute(e, "flotiq.update_content_object", map[string]any{"contentType": "product", "id": "o1", "method": "PUT", "content": map[string]any{"name": "y"}})
	if err != nil || method != http.MethodPut || path != "/api/v1/content/product/o1" || out.(map[string]any)["object"] == nil {
		t.Fatalf("update_content_object: %v %s %s %#v", err, method, path, out)
	}

	_, err = flotiqExecute(e, "flotiq.get_content_object", map[string]any{"contentType": "product", "id": "o/1"})
	if err != nil || path != "/api/v1/content/product/o%2F1" {
		t.Fatalf("get_content_object: %v %s", err, path)
	}

	out, err = flotiqExecute(e, "flotiq.delete_content_object", map[string]any{"contentType": "product", "id": "o1"})
	if err != nil || method != http.MethodDelete || out.(map[string]any)["deleted"] != true {
		t.Fatalf("delete_content_object: %v %s %#v", err, method, out)
	}
}

func TestFlotiqExecutorValidation(t *testing.T) {
	t.Parallel()
	e := flotiqTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream request: %s", r.URL)
	})
	_, err := flotiqExecute(e, "flotiq.unknown", nil)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"flotiq.get_content_type", map[string]any{"contentType": ".."}},
		{"flotiq.get_content_object", map[string]any{"contentType": "product", "id": "."}},
		{"flotiq.list_content_objects", map[string]any{"contentType": "product", "order_direction": "up"}},
		{"flotiq.list_content_objects", map[string]any{"contentType": "product", "limit": 1001}},
		{"flotiq.update_content_object", map[string]any{"contentType": "product", "id": "1", "method": "POST", "content": map[string]any{}}},
		{"flotiq.create_content_object", map[string]any{"contentType": "product", "content": "bad"}},
	} {
		_, err = flotiqExecute(e, tc.action, tc.input)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
}

func TestFlotiqExecutorErrorsAndRedaction(t *testing.T) {
	t.Parallel()
	e := flotiqTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"invalid fq-secret"}`))
	})
	_, err := flotiqExecute(e, "flotiq.get_content_type", map[string]any{"contentType": "product"})
	providertest.RequireRuntimeStatus(t, err, "provider_error", 502)
	if strings.Contains(err.Error(), "fq-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	e429 := flotiqTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = flotiqExecute(e429, "flotiq.get_content_type", map[string]any{"contentType": "product"})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", 429)

	bad := flotiqTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`["not-object"]`))
	})
	_, err = flotiqExecute(bad, "flotiq.get_content_type", map[string]any{"contentType": "product"})
	providertest.AssertRuntimeCode(t, err, "provider_error")
}

func TestFlotiqExecutorCredentialErrors(t *testing.T) {
	t.Parallel()
	e := flotiqTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {})
	for _, credentials := range []string{"", "not-json", `{"apiKey":""}`} {
		_, err := e.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "flotiq.get_content_type", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}
