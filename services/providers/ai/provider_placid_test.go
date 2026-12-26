package ai

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const placidTestCredentials = `{"apiKey":"placid-secret"}`

func newPlacidTestExecutor(t *testing.T, handler http.HandlerFunc) *placidExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPlacidExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestPlacidActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		response   string
		check      func(t *testing.T, out any)
	}{
		{
			action: "placid.list_templates", input: map[string]any{"tag": "social"},
			wantPath: "/api/rest/templates", response: `{"data":[{"uuid":"t1","title":"Card","tags":["social"]}],"links":{},"meta":{"per_page":10}}`,
			check: func(t *testing.T, out any) {
				templates := out.(map[string]any)["templates"].([]any)
				if len(templates) != 1 || templates[0].(map[string]any)["title"] != "Card" {
					t.Fatalf("templates = %v", templates)
				}
			},
		},
		{
			action: "placid.get_template", input: map[string]any{"template_uuid": "t1"},
			wantPath: "/api/rest/templates/t1", response: `{"uuid":"t1","title":"Card"}`,
		},
		{
			action: "placid.create_image", input: map[string]any{"template_uuid": "t1", "create_now": true},
			wantMethod: http.MethodPost, wantPath: "/api/rest/images",
			response: `{"id":9,"status":"pending","image_url":"https://img.example/9.png"}`,
			check: func(t *testing.T, out any) {
				if out.(map[string]any)["image"].(map[string]any)["status"] != "pending" {
					t.Fatalf("out = %v", out)
				}
			},
		},
		{
			action: "placid.get_image", input: map[string]any{"image_id": 9},
			wantPath: "/api/rest/images/9", response: `{"id":9,"status":"done"}`,
		},
		{
			action: "placid.delete_image", input: map[string]any{"image_id": 9},
			wantMethod: http.MethodDelete, wantPath: "/api/rest/images/9", response: ``,
			check: func(t *testing.T, out any) {
				if out.(map[string]any)["deleted"] != true {
					t.Fatalf("out = %v", out)
				}
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			method := tc.wantMethod
			if method == "" {
				method = http.MethodGet
			}
			executor := newPlacidTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != method || r.URL.Path != tc.wantPath || r.Header.Get("authorization") != "Bearer placid-secret" {
					t.Errorf("request = %s %s auth=%q", r.Method, r.URL.Path, r.Header.Get("authorization"))
				}
				if tc.response == "" {
					w.WriteHeader(http.StatusNoContent)
					return
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: placidTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if tc.check != nil {
				tc.check(t, out)
			}
		})
	}
}

func TestPlacidErrors(t *testing.T) {
	t.Parallel()
	executor := newPlacidTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"bad placid-secret"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "placid.list_templates", Credentials: placidTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "placid-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "placid.list_templates"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "placid.get_image", Credentials: placidTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "placid.unknown", Credentials: placidTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
