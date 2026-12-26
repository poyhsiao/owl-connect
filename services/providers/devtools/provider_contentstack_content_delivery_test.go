package devtools

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const contentstackDeliveryTestCredentials = `{"apiKey":"stack-key","deliveryToken":"delivery-secret","branch":"main"}`

func newContentstackDeliveryTestExecutor(t *testing.T, handler http.HandlerFunc) *contentstackContentDeliveryExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewContentstackContentDeliveryExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL+"/v3"

	return executor
}

func TestContentstackDeliveryActions(t *testing.T) {
	t.Parallel()

	var paths []string
	executor := newContentstackDeliveryTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		if r.Header.Get("api_key") != "stack-key" || r.Header.Get("access_token") != "delivery-secret" || r.Header.Get("branch") != "main" {
			t.Errorf("headers = %v", r.Header)
		}
		switch r.URL.Path {
		case "/v3/content_types":
			_, _ = io.WriteString(w, `{"content_types":[{"uid":"article"}],"count":1}`)
		case "/v3/content_types/article":
			_, _ = io.WriteString(w, `{"content_type":{"uid":"article"}}`)
		case "/v3/content_types/article/entries":
			_, _ = io.WriteString(w, `{"entries":[{"uid":"e1"}],"count":1}`)
		case "/v3/content_types/article/entries/e1":
			_, _ = io.WriteString(w, `{"entry":{"uid":"e1"}}`)
		case "/v3/assets":
			_, _ = io.WriteString(w, `{"assets":[{"uid":"a1"}],"count":1}`)
		default:
			t.Errorf("unexpected path %q", r.URL.Path)
		}
	})

	for _, test := range []struct {
		action string
		input  map[string]any
		field  string
	}{
		{"contentstack_content_delivery.list_content_types", map[string]any{"limit": float64(5)}, "contentTypes"},
		{"contentstack_content_delivery.get_content_type", map[string]any{"contentTypeUid": "article"}, "contentType"},
		{"contentstack_content_delivery.list_entries", map[string]any{"contentTypeUid": "article", "includeFields": []any{"title"}}, "entries"},
		{"contentstack_content_delivery.get_entry", map[string]any{"contentTypeUid": "article", "entryUid": "e1"}, "entry"},
		{"contentstack_content_delivery.list_assets", nil, "assets"},
	} {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: contentstackDeliveryTestCredentials,
		})
		if err != nil {
			t.Fatalf("%s: %v", test.action, err)
		}
		if _, ok := out.(map[string]any)[test.field]; !ok {
			t.Fatalf("%s missing %s: %#v", test.action, test.field, out)
		}
	}
	if len(paths) != 5 {
		t.Fatalf("paths = %v", paths)
	}
}

func TestContentstackDeliveryValidationCredentialsAndErrors(t *testing.T) {
	t.Parallel()

	executor := newContentstackDeliveryTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"error_message":"delivery-secret bad stack-key"}`)
	})

	for _, test := range []struct {
		action      string
		input       map[string]any
		credentials string
		code        string
		status      int
	}{
		{"contentstack_content_delivery.get_entry", map[string]any{"contentTypeUid": "article"}, contentstackDeliveryTestCredentials, "invalid_input", http.StatusUnprocessableEntity},
		{"contentstack_content_delivery.list_entries", nil, contentstackDeliveryTestCredentials, "invalid_input", http.StatusUnprocessableEntity},
		{"contentstack_content_delivery.list_content_types", nil, `{"apiKey":"stack-key"}`, "connection_credential_invalid", http.StatusUnprocessableEntity},
		{"contentstack_content_delivery.list_content_types", nil, "", "connection_credential_invalid", http.StatusUnprocessableEntity},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: test.credentials,
		})
		providertest.RequireRuntimeStatus(t, err, test.code, test.status)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "contentstack_content_delivery.list_content_types", Credentials: contentstackDeliveryTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if got := err.Error(); strings.Contains(got, "delivery-secret") || strings.Contains(got, "stack-key") || !strings.Contains(got, "[REDACTED]") {
		t.Fatalf("message = %q", got)
	}
}
