package marketing

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const salesmateTestCredentials = `{"apiKey":"sm-secret","linkName":"acme"}`

func newSalesmateTestExecutor(t *testing.T, handler http.HandlerFunc) *salesmateExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSalesmateExecutor()
	executor.baseURL = server.URL
	return executor
}

func TestSalesmateActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		checkBody  func(t *testing.T, body map[string]any)
		response   string
	}{
		{
			action: "salesmate.create_company", input: map[string]any{"name": "Acme", "customFields": map[string]any{"tier": "gold"}},
			wantMethod: http.MethodPost, wantPath: "/apis/company/v4",
			checkBody: func(t *testing.T, body map[string]any) {
				if body["name"] != "Acme" || body["tier"] != "gold" {
					t.Fatalf("unexpected body: %#v", body)
				}
				if _, exists := body["customFields"]; exists {
					t.Fatalf("customFields should be flattened: %#v", body)
				}
			},
			response: `{"data":{"id":1,"name":"Acme"}}`,
		},
		{
			action: "salesmate.get_company", input: map[string]any{"companyId": 1},
			wantMethod: http.MethodGet, wantPath: "/apis/company/v4/1",
			response: `{"data":{"id":1,"name":"Acme"}}`,
		},
		{
			action: "salesmate.delete_product", input: map[string]any{"productId": 9},
			wantMethod: http.MethodDelete, wantPath: "/apis/v1/products/9",
			response: `{"success":true}`,
		},
		{
			action: "salesmate.get_active_users", wantMethod: http.MethodGet,
			wantPath: "/apis/core/v4/users?status=active",
			response: `{"data":[{"id":3}]}`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newSalesmateTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				gotPath := r.URL.Path
				if r.URL.RawQuery != "" {
					gotPath += "?" + r.URL.RawQuery
				}
				if r.Method != tc.wantMethod || gotPath != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, gotPath, tc.wantMethod, tc.wantPath)
				}
				if r.Header.Get("accessToken") != "sm-secret" || r.Header.Get("x-linkname") != "acme.salesmate.io" {
					t.Errorf("headers accessToken=%q x-linkname=%q", r.Header.Get("accessToken"), r.Header.Get("x-linkname"))
				}
				if tc.checkBody != nil {
					body := map[string]any{}
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("decode body: %v", err)
					}
					tc.checkBody(t, body)
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: salesmateTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			result := out.(map[string]any)
			switch tc.action {
			case "salesmate.delete_product":
				if result["success"] != true {
					t.Fatalf("unexpected success: %v", result)
				}
			case "salesmate.get_active_users":
				if len(result["users"].([]any)) != 1 {
					t.Fatalf("unexpected users: %v", result)
				}
			default:
				if len(result) == 0 {
					t.Fatalf("empty result")
				}
			}
		})
	}
}

func TestSalesmateValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newSalesmateTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"sm-secret throttled"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "salesmate.list_modules", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "salesmate.get_company", Credentials: salesmateTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "salesmate.list_modules", Credentials: salesmateTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "sm-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "salesmate.unknown", Credentials: salesmateTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
