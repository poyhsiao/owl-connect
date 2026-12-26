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

const maintainxCredentials = `{"apiKey":"mx-secret"}`

func newMaintainxTestExecutor(t *testing.T, handler http.HandlerFunc) *maintainxExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewMaintainxExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestMaintainxActions(t *testing.T) {
	t.Parallel()

	var authorization, organizationID string
	var calls []string
	var bodies = map[string]map[string]any{}
	executor := newMaintainxTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		authorization = r.Header.Get("Authorization")
		organizationID = r.Header.Get("x-organization-id")
		calls = append(calls, r.Method+" "+r.URL.RequestURI())
		if r.Body != nil {
			body := map[string]any{}
			_ = json.NewDecoder(r.Body).Decode(&body)
			bodies[r.Method+" "+r.URL.Path] = body
		}
		_, _ = io.WriteString(w, `{"data":[]}`)
	})
	cases := []struct {
		action string
		input  map[string]any
	}{
		{"maintainx.list_work_orders", map[string]any{"limit": 10, "organizationId": 7, "statuses": []any{"OPEN"}}},
		{"maintainx.get_work_order", map[string]any{"id": 5}},
		{"maintainx.create_work_order", map[string]any{"title": "Fix pump", "organizationId": 7}},
		{"maintainx.update_work_order", map[string]any{"id": 5, "title": "Fix pump 2"}},
		{"maintainx.update_work_order_status", map[string]any{"id": 5, "status": "COMPLETED"}},
		{"maintainx.list_work_order_comments", map[string]any{"id": 5}},
		{"maintainx.create_work_order_comment", map[string]any{"id": 5, "content": "Done"}},
		{"maintainx.list_locations", map[string]any{"organizationIds": []any{7, 8}}},
		{"maintainx.get_location", map[string]any{"id": 9}},
		{"maintainx.create_location", map[string]any{"name": "Plant A", "organizationId": 7}},
		{"maintainx.update_location", map[string]any{"id": 9, "name": "Plant B"}},
		{"maintainx.delete_location", map[string]any{"id": 9}},
		{"maintainx.list_users", map[string]any{"onlyAssignable": true, "organizationId": 7}},
		{"maintainx.get_user", map[string]any{"id": 11, "organizationId": 7}},
		{"maintainx.create_user", map[string]any{"firstName": "Ada", "organizationId": 7}},
		{"maintainx.update_user", map[string]any{"id": 11, "firstName": "Grace", "organizationId": 7}},
	}
	for _, tc := range cases {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: maintainxCredentials,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if out == nil {
			t.Fatalf("%s: nil output", tc.action)
		}
	}
	if authorization != "Bearer mx-secret" || organizationID != "7" {
		t.Fatalf("authorization=%q organizationID=%q", authorization, organizationID)
	}
	if bodies["POST /workorders"]["title"] != "Fix pump" {
		t.Fatalf("work order body = %#v", bodies["POST /workorders"])
	}
	if bodies["PATCH /workorders/5/status"]["status"] != "COMPLETED" {
		t.Fatalf("status body = %#v", bodies["PATCH /workorders/5/status"])
	}
	if !strings.Contains(calls[7], "/locations") {
		t.Fatalf("list_locations call = %q", calls[7])
	}
}

func TestMaintainxValidationAndCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newMaintainxTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
	})
	for _, request := range []contract.ExecuteRequest{
		{ActionID: "maintainx.get_work_order"},
		{ActionID: "maintainx.create_work_order", Input: map[string]any{"organizationId": 7, "organizationIds": []any{7}}},
		{ActionID: "maintainx.update_work_order_status", Input: map[string]any{"id": 5}},
		{ActionID: "maintainx.create_work_order_comment", Input: map[string]any{"id": 5}},
	} {
		request.Credentials = maintainxCredentials
		_, err := executor.Execute(context.Background(), request)
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "maintainx.unknown", Credentials: maintainxCredentials})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "maintainx.list_work_orders"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
}

func TestMaintainxUpstreamErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name   string
		status int
		body   string
		code   string
		want   int
	}{
		{"bad request", http.StatusBadRequest, `{"message":"invalid"}`, "invalid_input", http.StatusUnprocessableEntity},
		{"not found", http.StatusNotFound, `{"message":"missing"}`, "invalid_input", http.StatusUnprocessableEntity},
		{"rate limited", http.StatusTooManyRequests, `{"message":"slow"}`, "rate_limited", http.StatusTooManyRequests},
		{"unauthorized", http.StatusUnauthorized, `{"message":"Bearer mx-secret rejected"}`, "provider_error", http.StatusBadGateway},
		{"server", http.StatusInternalServerError, ``, "provider_error", http.StatusBadGateway},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			executor := newMaintainxTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "maintainx.list_work_orders", Credentials: maintainxCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, tc.code, tc.want)
			if strings.Contains(err.Error(), "mx-secret") {
				t.Fatalf("credential leaked in error: %v", err)
			}
		})
	}
}
