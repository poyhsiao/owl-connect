package security

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const roamSCIMTestCredentials = `{"apiKey":"scim-secret"}`

func newRoamSCIMTestExecutor(t *testing.T, handler http.HandlerFunc) *roamSCIMExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewRoamScimExecutor()
	executor.baseURL = server.URL
	return executor
}

func TestRoamSCIMActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		check      func(t *testing.T, body map[string]any)
		response   string
	}{
		{
			action: "roam_scim.get_service_provider_config", wantMethod: http.MethodGet,
			wantPath: "/ServiceProviderConfig", check: func(t *testing.T, body map[string]any) {},
			response: `{"documentationUri":"https://example.test"}`,
		},
		{
			action:     "roam_scim.create_user",
			input:      map[string]any{"email": "a@example.com", "givenName": "Ada", "familyName": "Lovelace", "role": "admin"},
			wantMethod: http.MethodPost, wantPath: "/Users",
			check: func(t *testing.T, body map[string]any) {
				if body["userName"] != "a@example.com" {
					t.Fatalf("unexpected body: %#v", body)
				}
				if len(body["schemas"].([]any)) != 2 {
					t.Fatalf("unexpected schemas: %#v", body["schemas"])
				}
			},
			response: `{"id":"u1","userName":"a@example.com"}`,
		},
		{
			action: "roam_scim.set_user_active", input: map[string]any{"id": "u1", "active": false},
			wantMethod: http.MethodPatch, wantPath: "/Users/u1",
			check: func(t *testing.T, body map[string]any) {
				ops := body["Operations"].([]any)
				if len(ops) != 1 || ops[0].(map[string]any)["value"] != false {
					t.Fatalf("unexpected patch: %#v", body)
				}
			},
			response: `{"id":"u1","active":false}`,
		},
		{
			action:     "roam_scim.update_group_members",
			input:      map[string]any{"id": "g1", "operation": "add", "memberIds": []any{"u1"}},
			wantMethod: http.MethodPatch, wantPath: "/Groups/g1",
			check: func(t *testing.T, body map[string]any) {
				ops := body["Operations"].([]any)
				if len(ops) != 1 || ops[0].(map[string]any)["op"] != "add" {
					t.Fatalf("unexpected patch: %#v", body)
				}
			},
			response: `{"id":"g1","displayName":"team"}`,
		},
		{
			action: "roam_scim.delete_group", input: map[string]any{"id": "g1"},
			wantMethod: http.MethodDelete, wantPath: "/Groups/g1",
			check: func(t *testing.T, body map[string]any) {}, response: ``,
		},
		{
			action: "roam_scim.list_users", input: map[string]any{"filter": `userName eq "a@example.com"`, "count": 10},
			wantMethod: http.MethodGet, wantPath: "/Users",
			check:    func(t *testing.T, body map[string]any) {},
			response: `{"Resources":[{"id":"u1"}],"totalResults":1,"startIndex":1,"itemsPerPage":1}`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newRoamSCIMTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.wantMethod || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, tc.wantMethod, tc.wantPath)
				}
				if tc.wantMethod != http.MethodDelete && r.Header.Get("Authorization") != "Bearer scim-secret" {
					t.Errorf("unexpected auth: %q", r.Header.Get("Authorization"))
				}
				body := map[string]any{}
				if r.Body != nil && r.ContentLength != 0 {
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("decode body: %v", err)
					}
				}
				tc.check(t, body)
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: roamSCIMTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			result := out.(map[string]any)
			switch tc.action {
			case "roam_scim.list_users":
				if result["totalResults"] != 1 || len(result["users"].([]map[string]any)) != 1 {
					t.Fatalf("unexpected result: %v", result)
				}
			case "roam_scim.delete_group":
				if result["archived"] != true || result["id"] != "g1" {
					t.Fatalf("unexpected result: %v", result)
				}
			default:
				if len(result) == 0 {
					t.Fatalf("empty result")
				}
			}
		})
	}
}

func TestRoamSCIMValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newRoamSCIMTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"detail":"scim-secret rejected"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "roam_scim.list_users", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "roam_scim.create_user", Credentials: roamSCIMTestCredentials,
		Input: map[string]any{"email": "a@example.com"},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "roam_scim.list_users", Credentials: roamSCIMTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "scim-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "roam_scim.unknown", Credentials: roamSCIMTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newRoamSCIMTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"detail":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "roam_scim.list_users", Credentials: roamSCIMTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
