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

const salesflareTestCredentials = `{"apiKey":"sf-secret"}`

func newSalesflareTestExecutor(t *testing.T, handler http.HandlerFunc) *salesflareExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSalesflareExecutor()
	executor.baseURL = server.URL
	return executor
}

func TestSalesflareActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantQuery  map[string]string
		checkBody  func(t *testing.T, body map[string]any)
		response   string
	}{
		{
			action: "salesflare.get_current_user", wantMethod: http.MethodGet, wantPath: "/me",
			response: `{"id":7,"name":"Ada"}`,
		},
		{
			action: "salesflare.list_accounts", input: map[string]any{"limit": 5, "search": "Acme"},
			wantMethod: http.MethodGet, wantPath: "/accounts",
			wantQuery: map[string]string{"limit": "5", "search": "Acme"},
			response:  `[{"id":1,"name":"Acme"}]`,
		},
		{
			action: "salesflare.create_account", input: map[string]any{"name": "Acme", "raw": map[string]any{"extra": "v"}},
			wantMethod: http.MethodPost, wantPath: "/accounts",
			checkBody: func(t *testing.T, body map[string]any) {
				if body["name"] != "Acme" || body["extra"] != "v" {
					t.Fatalf("unexpected body: %#v", body)
				}
				if _, exists := body["raw"]; exists {
					t.Fatalf("raw leaked into body: %#v", body)
				}
			},
			response: `{"id":1,"name":"Acme"}`,
		},
		{
			action: "salesflare.update_contact", input: map[string]any{"contact_id": 3, "firstname": "Ada"},
			wantMethod: http.MethodPut, wantPath: "/contacts/3",
			checkBody: func(t *testing.T, body map[string]any) {
				if body["firstname"] != "Ada" {
					t.Fatalf("unexpected body: %#v", body)
				}
				if _, exists := body["contact_id"]; exists {
					t.Fatalf("contact_id should be omitted: %#v", body)
				}
			},
			response: `{"id":3}`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newSalesflareTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.wantMethod || r.URL.Path != tc.wantPath || r.Header.Get("Authorization") != "Bearer sf-secret" {
					t.Errorf("request = %s %s auth=%q", r.Method, r.URL.Path, r.Header.Get("Authorization"))
				}
				for key, want := range tc.wantQuery {
					if got := r.URL.Query().Get(key); got != want {
						t.Errorf("query[%s] = %q, want %q", key, got, want)
					}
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
				ActionID: tc.action, Credentials: salesflareTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if len(out.(map[string]any)) == 0 {
				t.Fatalf("empty result")
			}
		})
	}
}

func TestSalesflareValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newSalesflareTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"sf-secret throttled"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "salesflare.get_current_user", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "salesflare.get_account", Credentials: salesflareTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "salesflare.get_current_user", Credentials: salesflareTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "sf-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "salesflare.unknown", Credentials: salesflareTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
