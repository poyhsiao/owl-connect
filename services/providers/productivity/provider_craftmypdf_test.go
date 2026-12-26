package productivity

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const craftmypdfTestCredentials = `{"apiKey":"craftmypdf-secret"}`

func newCraftmypdfTestExecutor(t *testing.T, handler http.HandlerFunc) *craftmypdfExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewCraftmypdfExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestCraftmypdfActions(t *testing.T) {
	t.Parallel()

	var seen []string
	executor := newCraftmypdfTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Method+" "+r.URL.Path)
		if r.Header.Get("x-api-key") != "craftmypdf-secret" {
			t.Errorf("x-api-key = %q", r.Header.Get("x-api-key"))
		}
		switch r.URL.Path {
		case "/get-account-info":
			_, _ = io.WriteString(w, `{"username":"dev","quota_counter":10,"quota_max":100,"template_counter":1,"template_max":5,"created_at":"2026-01-01"}`)
		case "/list-templates":
			if r.URL.Query().Get("limit") != "2" {
				t.Errorf("query = %v", r.URL.Query())
			}
			_, _ = io.WriteString(w, `{"templates":[{"template_id":"t1","name":"Invoice","status":"active","created_at":"2026-01-01"}]}`)
		case "/get-template":
			if r.URL.Query().Get("template_id") != "t1" {
				t.Errorf("query = %v", r.URL.Query())
			}
			_, _ = io.WriteString(w, `{"name":"Invoice","body":"<html/>","json":null}`)
		case "/create":
			body, _ := io.ReadAll(r.Body)
			if !strings.Contains(string(body), `"export_type":"json"`) {
				t.Errorf("body = %s", body)
			}
			_, _ = io.WriteString(w, `{"file":"https://example.com/out.pdf","transaction_ref":"tx1","anchors":[]}`)
		default:
			t.Errorf("unexpected path %q", r.URL.Path)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "craftmypdf.get_account_info", Credentials: craftmypdfTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_account_info: %v", err)
	}
	if out.(map[string]any)["account"].(map[string]any)["username"] != "dev" {
		t.Fatalf("out = %#v", out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "craftmypdf.list_templates", Input: map[string]any{"limit": float64(2)}, Credentials: craftmypdfTestCredentials,
	})
	if err != nil {
		t.Fatalf("list_templates: %v", err)
	}
	if len(out.(map[string]any)["templates"].([]any)) != 1 {
		t.Fatalf("out = %#v", out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "craftmypdf.get_template", Input: map[string]any{"templateId": "t1"}, Credentials: craftmypdfTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_template: %v", err)
	}
	if out.(map[string]any)["template"].(map[string]any)["name"] != "Invoice" {
		t.Fatalf("out = %#v", out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "craftmypdf.create_pdf", Input: map[string]any{"templateId": "t1", "data": map[string]any{"name": "Ada"}}, Credentials: craftmypdfTestCredentials,
	})
	if err != nil {
		t.Fatalf("create_pdf: %v", err)
	}
	if out.(map[string]any)["transactionRef"] != "tx1" {
		t.Fatalf("out = %#v", out)
	}
	if len(seen) != 4 {
		t.Fatalf("seen = %v", seen)
	}
}

func TestCraftmypdfValidationCredentialsAndErrors(t *testing.T) {
	t.Parallel()

	executor := newCraftmypdfTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"message":"craftmypdf-secret failed"}`)
	})

	for _, test := range []struct {
		action      string
		input       map[string]any
		credentials string
		code        string
		status      int
	}{
		{"craftmypdf.get_template", nil, craftmypdfTestCredentials, "invalid_input", http.StatusUnprocessableEntity},
		{"craftmypdf.create_pdf", map[string]any{"templateId": "t1"}, craftmypdfTestCredentials, "invalid_input", http.StatusUnprocessableEntity},
		{"craftmypdf.get_account_info", nil, `{"apiKey":"craftmypdf-secret","apiBaseUrl":"http://api.craftmypdf.com/v1"}`, "invalid_input", http.StatusUnprocessableEntity},
		{"craftmypdf.get_account_info", nil, "", "connection_credential_invalid", http.StatusUnprocessableEntity},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: test.credentials,
		})
		providertest.RequireRuntimeStatus(t, err, test.code, test.status)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "craftmypdf.get_account_info", Credentials: craftmypdfTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if got := err.Error(); strings.Contains(got, "craftmypdf-secret") || !strings.Contains(got, "[REDACTED]") {
		t.Fatalf("message = %q", got)
	}
}
