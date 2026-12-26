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

const configcatTestCredentials = `{"apiKey":"configcat-user","password":"configcat-pass"}`

func newConfigcatTestExecutor(t *testing.T, handler http.HandlerFunc) *configcatExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewConfigcatExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestConfigcatReadActions(t *testing.T) {
	t.Parallel()

	executor := newConfigcatTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("Authorization"), "Basic ") {
			t.Errorf("authorization = %q", r.Header.Get("Authorization"))
		}
		switch r.URL.Path {
		case "/v1/me":
			_, _ = io.WriteString(w, `{"email":"dev@example.com","fullName":"Dev"}`)
		case "/v1/products":
			_, _ = io.WriteString(w, `[{"productId":"p1","name":"Product","order":1,"reasonRequired":false,"approveRequired":false,"organization":{"organizationId":"o1","name":"Org"}}]`)
		case "/v1/products/p1/configs":
			if r.URL.Path != "/v1/products/p1/configs" {
				t.Errorf("path = %q", r.URL.Path)
			}
			_, _ = io.WriteString(w, `[{"configId":"c1","name":"Main","order":1,"product":{"productId":"p1","name":"Product","order":1,"reasonRequired":false,"approveRequired":false,"organization":{"organizationId":"o1","name":"Org"}}}]`)
		case "/v1/products/p1/environments":
			_, _ = io.WriteString(w, `[{"environmentId":"e1","name":"Prod","order":1,"reasonRequired":false,"approveRequired":false,"product":{"productId":"p1","name":"Product","order":1,"reasonRequired":false,"approveRequired":false,"organization":{"organizationId":"o1","name":"Org"}}}]`)
		case "/v1/configs/c1/settings":
			_, _ = io.WriteString(w, `[{"settingId":7,"key":"flag","name":"Flag","order":1,"settingType":"boolean","isJson":false,"configId":"c1","configName":"Main"}]`)
		case "/v1/environments/e1/settings/7/value":
			_, _ = io.WriteString(w, `{"setting":{"settingId":7,"key":"flag","name":"Flag","settingType":"boolean"},"value":true,"readOnly":false,"config":{"configId":"c1","name":"Main","order":1,"product":{"productId":"p1","name":"Product","order":1,"reasonRequired":false,"approveRequired":false,"organization":{"organizationId":"o1","name":"Org"}}},"environment":{"environmentId":"e1","name":"Prod","order":1,"reasonRequired":false,"approveRequired":false,"product":{"productId":"p1","name":"Product","order":1,"reasonRequired":false,"approveRequired":false,"organization":{"organizationId":"o1","name":"Org"}}}}`)
		case "/v2/configs/c1/environments/e1/values":
			_, _ = io.WriteString(w, `{"config":{"configId":"c1","name":"Main","order":1,"product":{"productId":"p1","name":"Product","order":1,"reasonRequired":false,"approveRequired":false,"organization":{"organizationId":"o1","name":"Org"}}},"environment":{"environmentId":"e1","name":"Prod","order":1,"reasonRequired":false,"approveRequired":false,"product":{"productId":"p1","name":"Product","order":1,"reasonRequired":false,"approveRequired":false,"organization":{"organizationId":"o1","name":"Org"}}},"readOnly":false,"settingFormulas":[{"setting":{"settingId":7,"key":"flag","name":"Flag","settingType":"boolean"},"defaultValue":{"value":true}}]}`)
		default:
			t.Errorf("unexpected path %q", r.URL.Path)
		}
	})

	for _, test := range []struct {
		action string
		input  map[string]any
		field  string
	}{
		{"configcat.get_me", nil, "user"},
		{"configcat.list_products", nil, "products"},
		{"configcat.list_configs", map[string]any{"productId": "p1"}, "configs"},
		{"configcat.list_environments", map[string]any{"productId": "p1"}, "environments"},
		{"configcat.list_settings", map[string]any{"configId": "c1"}, "settings"},
		{"configcat.get_setting_value", map[string]any{"environmentId": "e1", "settingId": float64(7)}, "settingValue"},
		{"configcat.list_setting_values", map[string]any{"configId": "c1", "environmentId": "e1"}, "settingValues"},
	} {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: configcatTestCredentials,
		})
		if err != nil {
			t.Fatalf("%s: %v", test.action, err)
		}
		if _, ok := out.(map[string]any)[test.field]; !ok {
			t.Fatalf("%s missing %s: %#v", test.action, test.field, out)
		}
	}
}

func TestConfigcatValidationCredentialsAndErrors(t *testing.T) {
	t.Parallel()

	executor := newConfigcatTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"message":"bad configcat-user configcat-pass"}`)
	})

	for _, test := range []struct {
		action      string
		input       map[string]any
		credentials string
		code        string
		status      int
	}{
		{"configcat.list_configs", map[string]any{}, configcatTestCredentials, "invalid_input", http.StatusUnprocessableEntity},
		{"configcat.get_setting_value", map[string]any{"environmentId": "e1", "settingId": "7"}, configcatTestCredentials, "invalid_input", http.StatusUnprocessableEntity},
		{"configcat.get_me", nil, `{"apiKey":"configcat-user"}`, "connection_credential_invalid", http.StatusUnprocessableEntity},
		{"configcat.get_me", nil, "", "connection_credential_invalid", http.StatusUnprocessableEntity},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: test.credentials,
		})
		providertest.RequireRuntimeStatus(t, err, test.code, test.status)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "configcat.get_me", Credentials: configcatTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if got := err.Error(); strings.Contains(got, "configcat-user") || strings.Contains(got, "configcat-pass") || !strings.Contains(got, "[REDACTED]") {
		t.Fatalf("message = %q", got)
	}
}
