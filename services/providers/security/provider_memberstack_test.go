package security

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const memberstackTestCredentials = `{"apiKey":"ms-secret"}`

func TestMemberstackExecutorActions(t *testing.T) {
	t.Parallel()

	var lastRequest *http.Request
	var lastBody string
	status := http.StatusOK
	body := `{"data":[]}`
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		lastRequest = r
		raw, _ := io.ReadAll(r.Body)
		lastBody = string(raw)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})

	executor := NewMemberstackExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	execute := func(action string, credentials string, input map[string]any) (any, error) {
		t.Helper()

		return executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    action,
			Input:       input,
			Credentials: credentials,
		})
	}

	cases := []struct {
		action, method, path string
		input                map[string]any
		response             string
	}{
		{"memberstack.list_members", http.MethodGet, "/members", map[string]any{"first": 10, "order": "ASC"}, `{"data":[]}`},
		{"memberstack.get_member", http.MethodGet, "/members/m1", map[string]any{"idOrEmail": "m1", "includeTeams": true}, `{"data":{"id":"m1"}}`},
		{"memberstack.create_member", http.MethodPost, "/members", map[string]any{"email": "a@example.com"}, `{"data":{"id":"m1"}}`},
		{"memberstack.update_member", http.MethodPatch, "/members/m1", map[string]any{"id": "m1", "verified": true}, `{"data":{"id":"m1"}}`},
		{"memberstack.delete_member", http.MethodDelete, "/members/m1", map[string]any{"id": "m1"}, `{"success":true}`},
		{"memberstack.add_free_plan", http.MethodPost, "/members/m1/add-plan", map[string]any{"id": "m1", "planId": "p1"}, ""},
		{"memberstack.remove_free_plan", http.MethodPost, "/members/m1/remove-plan", map[string]any{"id": "m1", "planId": "p1"}, ""},
		{"memberstack.verify_member_token", http.MethodPost, "/members/verify-token", map[string]any{"token": "tok"}, `{"data":{"id":"m1"}}`},
	}
	for _, tc := range cases {
		status, body = http.StatusOK, tc.response
		if _, err := execute(tc.action, memberstackTestCredentials, tc.input); err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if lastRequest.Method != tc.method || lastRequest.URL.Path != tc.path || lastRequest.Header.Get("x-api-key") != "ms-secret" {
			t.Fatalf("%s = %s %s auth %s", tc.action, lastRequest.Method, lastRequest.URL.Path, lastRequest.Header.Get("x-api-key"))
		}
		if tc.action == "memberstack.get_member" && lastRequest.URL.Query().Get("include") != "teams" {
			t.Fatalf("get_member query = %s", lastRequest.URL.RawQuery)
		}
		if tc.action == "memberstack.add_free_plan" && !strings.Contains(lastBody, `"planId":"p1"`) {
			t.Fatalf("add free plan body = %s", lastBody)
		}
	}

	status, body = http.StatusUnauthorized, `{"message":"invalid key ms-secret"}`
	_, err := execute("memberstack.list_members", memberstackTestCredentials, nil)
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "ms-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	status, body = http.StatusTooManyRequests, `{"message":"slow"}`
	_, err = execute("memberstack.list_members", memberstackTestCredentials, nil)
	providertest.AssertRuntimeCode(t, err, "rate_limited")
	_, err = execute("memberstack.list_members", `{}`, nil)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	_, err = execute("memberstack.create_member", memberstackTestCredentials, nil)
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = execute("memberstack.add_free_plan", memberstackTestCredentials, map[string]any{"id": "m1"})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
}
