package productivity

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const esignaturesIoTestCredentials = `{"apiKey":"secret-esign-token"}`

func newEsignaturesIoTestExecutor(t *testing.T, handler http.HandlerFunc) *esignaturesIoExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewEsignaturesIoExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestEsignaturesIoCreateTemplateAndList(t *testing.T) {
	t.Parallel()

	var gotAuth string
	var gotBody map[string]any
	executor := newEsignaturesIoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		if r.Method == http.MethodPost {
			_ = json.NewDecoder(r.Body).Decode(&gotBody)
			_, _ = io.WriteString(w, `{"status":"ok","data":{"templates":[{"id":"t1"}]}}`)
			return
		}
		_, _ = io.WriteString(w, `{"status":"ok","data":[{"id":"t1"}]}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "esignatures_io.create_template",
		Input:       map[string]any{"title": "NDA", "markdown": "# NDA", "labels": []any{"legal"}},
		Credentials: esignaturesIoTestCredentials,
	})
	if err != nil {
		t.Fatalf("create_template: %v", err)
	}
	if gotAuth != "Basic c2VjcmV0LWVzaWduLXRva2VuOg==" {
		t.Errorf("auth = %q", gotAuth)
	}
	if gotBody["title"] != "NDA" || gotBody["markdown"] != "# NDA" {
		t.Errorf("body = %#v", gotBody)
	}
	if _, ok := out.(map[string]any)["raw"]; !ok {
		t.Errorf("output = %#v", out)
	}

	if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "esignatures_io.list_templates", Credentials: esignaturesIoTestCredentials,
	}); err != nil {
		t.Fatalf("list_templates: %v", err)
	}
}

func TestEsignaturesIoActionRouting(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		method string
		path   string
		body   map[string]any
	}{
		{"esignatures_io.get_template", map[string]any{"templateId": "t1"}, http.MethodGet, "/templates/t1", nil},
		{"esignatures_io.get_template_content", map[string]any{"templateId": "t1"}, http.MethodGet, "/templates/t1/content", nil},
		{"esignatures_io.get_contract", map[string]any{"contractId": "c1"}, http.MethodGet, "/contracts/c1", nil},
		{"esignatures_io.get_contract_content", map[string]any{"contractId": "c1"}, http.MethodGet, "/contracts/c1/content", nil},
		{"esignatures_io.withdraw_contract", map[string]any{"contractId": "c1"}, http.MethodPost, "/contracts/c1/withdraw", nil},
		{"esignatures_io.create_contract", map[string]any{
			"templateId": "t1", "test": true,
			"signers": []any{map[string]any{"name": "Ada", "email": "ada@example.com", "signingOrder": float64(1), "autoSign": false}},
		}, http.MethodPost, "/contracts", map[string]any{"template_id": "t1", "test": "yes"}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var gotMethod, gotPath string
			var gotBody map[string]any
			executor := newEsignaturesIoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				gotMethod, gotPath = r.Method, r.URL.Path
				if r.ContentLength != 0 {
					_ = json.NewDecoder(r.Body).Decode(&gotBody)
				}
				_, _ = io.WriteString(w, `{"status":"ok","data":{}}`)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: esignaturesIoTestCredentials,
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if gotMethod != tc.method || gotPath != tc.path {
				t.Errorf("request = %s %s, want %s %s", gotMethod, gotPath, tc.method, tc.path)
			}
			for key, want := range tc.body {
				if gotBody[key] != want {
					t.Errorf("body[%s] = %#v, want %#v", key, gotBody[key], want)
				}
			}
			if out == nil {
				t.Fatal("nil output")
			}
		})
	}
}

func TestEsignaturesIoValidationCredentialErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	executor := newEsignaturesIoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"status":"ok","data":{}}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "esignatures_io.get_template", Input: map[string]any{}, Credentials: esignaturesIoTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "esignatures_io.create_contract",
		Input:       map[string]any{"templateId": "t1", "signers": []any{}},
		Credentials: esignaturesIoTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "esignatures_io.list_templates", Credentials: `{}`,
	})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "esignatures_io.unknown", Credentials: esignaturesIoTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	bad := newEsignaturesIoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"message":"bad token secret-esign-token"}`)
	})
	_, err = bad.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "esignatures_io.list_templates", Credentials: esignaturesIoTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "secret-esign-token") {
		t.Fatalf("secret leaked in error: %v", err)
	}
}
