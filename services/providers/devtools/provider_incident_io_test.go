package devtools

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const incidentIOCredentials = `{"apiKey":"incident-secret"}`

func newIncidentIOTestExecutor(t *testing.T, handler http.HandlerFunc) *incidentIOExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewIncidentIOExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestIncidentIOActions(t *testing.T) {
	t.Parallel()

	var gotAuth, gotPath, gotQuery string
	executor := newIncidentIOTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotAuth, gotPath, gotQuery = r.Header.Get("authorization"), r.URL.EscapedPath(), r.URL.RawQuery
		switch gotPath {
		case "/v2/incidents":
			_, _ = io.WriteString(w, `{"incidents":[{"id":"i1","name":"Outage","incident_status":{"category":"live","name":"Investigating"},"severity":{"name":"SEV1"}}],"pagination_meta":{"after":"c1","page_size":10,"total_record_count":1}}`)
		case "/v2/incidents/i%2F1":
			_, _ = io.WriteString(w, `{"incident":{"id":"i/1","name":"Outage"}}`)
		case "/v2/actions":
			_, _ = io.WriteString(w, `{"actions":[{"id":"a1","incident_id":"i1","description":"Fix","status":"open","assignee":{"name":"Ada"}}]}`)
		case "/v2/actions/a1":
			_, _ = io.WriteString(w, `{"action":{"id":"a1","incident_id":"i1","description":"Fix","status":"done"}}`)
		case "/v1/severities":
			_, _ = io.WriteString(w, `{"severities":[{"id":"s1","name":"SEV1","description":"Critical","rank":1}]}`)
		case "/v1/incident_statuses":
			_, _ = io.WriteString(w, `{"incident_statuses":[{"id":"st1","name":"Investigating","description":"Active","category":"live","rank":2}]}`)
		default:
			t.Errorf("unexpected path %q", gotPath)
		}
	})

	incidents, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "incident_io.list_incidents",
		Input:       map[string]any{"pageSize": float64(10), "filterMode": "all", "modeOneOf": []any{"standard", "test"}},
		Credentials: incidentIOCredentials,
	})
	if err != nil || gotAuth != "Bearer incident-secret" {
		t.Fatalf("list_incidents = %#v, auth=%q, %v", incidents, gotAuth, err)
	}
	if !strings.Contains(gotQuery, "mode%5Bone_of%5D=standard") || !strings.Contains(gotQuery, "mode%5Bone_of%5D=test") {
		t.Fatalf("query = %q", gotQuery)
	}
	first := incidents.(map[string]any)["incidents"].([]any)[0].(map[string]any)
	if first["statusCategory"] != "live" || first["severityName"] != "SEV1" {
		t.Fatalf("incident = %#v", first)
	}
	if incidents.(map[string]any)["paginationMeta"].(map[string]any)["totalRecordCount"] != float64(1) {
		t.Fatalf("paginationMeta = %#v", incidents.(map[string]any)["paginationMeta"])
	}

	incident, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "incident_io.get_incident", Input: map[string]any{"id": "i/1"}, Credentials: incidentIOCredentials,
	})
	if err != nil || gotPath != "/v2/incidents/i%2F1" || incident.(map[string]any)["incident"].(map[string]any)["id"] != "i/1" {
		t.Fatalf("get_incident = %#v, path=%q, %v", incident, gotPath, err)
	}
	actions, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "incident_io.list_actions", Input: map[string]any{"incidentId": "i1"},
		Credentials: incidentIOCredentials,
	})
	if err != nil || actions.(map[string]any)["actions"].([]any)[0].(map[string]any)["assigneeName"] != "Ada" {
		t.Fatalf("list_actions = %#v, %v", actions, err)
	}
	action, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "incident_io.get_action", Input: map[string]any{"id": "a1"}, Credentials: incidentIOCredentials,
	})
	if err != nil || action.(map[string]any)["action"].(map[string]any)["status"] != "done" {
		t.Fatalf("get_action = %#v, %v", action, err)
	}
	severities, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "incident_io.list_severities", Input: map[string]any{}, Credentials: incidentIOCredentials,
	})
	if err != nil || severities.(map[string]any)["severities"].([]any)[0].(map[string]any)["rank"] != float64(1) {
		t.Fatalf("list_severities = %#v, %v", severities, err)
	}
	statuses, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "incident_io.list_incident_statuses", Input: map[string]any{}, Credentials: incidentIOCredentials,
	})
	if err != nil || statuses.(map[string]any)["incidentStatuses"].([]any)[0].(map[string]any)["category"] != "live" {
		t.Fatalf("list_incident_statuses = %#v, %v", statuses, err)
	}
}

func TestIncidentIOInputValidation(t *testing.T) {
	t.Parallel()

	executor := newIncidentIOTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	for _, test := range []struct {
		name   string
		action string
		input  map[string]any
	}{
		{"missing incident id", "incident_io.get_incident", map[string]any{}},
		{"missing action id", "incident_io.get_action", map[string]any{}},
		{"pageSize too high", "incident_io.list_incidents", map[string]any{"pageSize": float64(251)}},
		{"bad filterMode", "incident_io.list_incidents", map[string]any{"filterMode": "some"}},
		{"bad incidentMode", "incident_io.list_actions", map[string]any{"incidentMode": "invalid"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: test.action, Input: test.input, Credentials: incidentIOCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestIncidentIOCredentialAndUpstreamErrors(t *testing.T) {
	t.Parallel()

	executor := newIncidentIOTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "incident_io.list_severities", Input: map[string]any{}, Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}

	for _, test := range []struct {
		name   string
		status int
		body   string
		code   string
		want   int
	}{
		{"rate limited", http.StatusTooManyRequests, `{"errors":[{"message":"slow incident-secret"}]}`, "rate_limited", 429},
		{"unauthorized", http.StatusUnauthorized, `{"message":"bad incident-secret"}`, "provider_error", 502},
		{"bad request", http.StatusBadRequest, `{"errors":[{"message":"invalid"}]}`, "provider_error", 400},
		{"server error", http.StatusInternalServerError, ``, "provider_error", 502},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			server := newIncidentIOTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})
			_, err := server.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "incident_io.list_severities", Input: map[string]any{}, Credentials: incidentIOCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, test.code, test.want)
			var runtimeError *contract.RuntimeError
			if errors.As(err, &runtimeError) && strings.Contains(runtimeError.Message, "incident-secret") {
				t.Fatalf("error leaked key: %v", err)
			}
		})
	}
}

func TestIncidentIOUnknownAction(t *testing.T) {
	t.Parallel()

	_, err := NewIncidentIOExecutor().Execute(context.Background(), contract.ExecuteRequest{ActionID: "incident_io.nope"})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}
