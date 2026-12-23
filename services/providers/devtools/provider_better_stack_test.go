package devtools

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func newBetterStackTestExecutor(t *testing.T, handler http.HandlerFunc) *betterStackExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewBetterStackExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

const (
	betterStackTestCredentials = `{"apiKey":"secret"}`
	betterStackTestIncident    = `{"id":"42","type":"incident","attributes":{"name":"API down","status":"Started"}}`
)

func TestBetterStackActions(t *testing.T) {
	t.Parallel()

	var authorization string
	var query url.Values
	var body map[string]any
	executor := newBetterStackTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		authorization, query = r.Header.Get("Authorization"), r.URL.Query()
		if r.Method == http.MethodPost {
			body = map[string]any{}
			_ = json.NewDecoder(r.Body).Decode(&body)
		}
		switch {
		case r.URL.Path == "/api/v3/incidents" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"data":[`+betterStackTestIncident+`],"pagination":{"first":"f","last":"l","prev":null,"next":null}}`)
		case r.URL.Path == "/api/v3/incidents/42":
			_, _ = io.WriteString(w, `{"data":`+betterStackTestIncident+`,"included":{"id":"1","type":"monitor"}}`)
		case r.URL.Path == "/api/v3/incidents":
			_, _ = io.WriteString(w, `{"data":`+betterStackTestIncident+`}`)
		case r.URL.Path == "/api/v3/incidents/42/acknowledge":
			_, _ = io.WriteString(w, `{"data":`+betterStackTestIncident+`}`)
		case r.URL.Path == "/api/v3/incidents/42/escalate":
			_, _ = io.WriteString(w, `{"data":`+betterStackTestIncident+`}`)
		case r.URL.Path == "/api/v2/incidents/42/comments":
			_, _ = io.WriteString(w, `{"data":[{"id":"1","type":"incident_comment"}]}`)
		case r.URL.Path == "/api/v3/metadata":
			_, _ = io.WriteString(w, `{"data":[{"id":"m1","type":"metadata"}],"pagination":{"first":"f","last":"l","prev":"p","next":"n"}}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "better_stack.list_incidents", Credentials: betterStackTestCredentials,
		Input: map[string]any{"team_name": "core", "monitor_id": float64(3), "resolved": true, "per_page": float64(10)},
	})
	if err != nil {
		t.Fatalf("list_incidents: %v", err)
	}
	if authorization != "Bearer secret" {
		t.Fatalf("authorization = %q", authorization)
	}
	if query.Get("team_name") != "core" || query.Get("monitor_id") != "3" || query.Get("resolved") != "true" || query.Get("per_page") != "10" {
		t.Fatalf("query = %#v", query)
	}
	incidents := out.(map[string]any)["incidents"].([]any)
	if len(incidents) != 1 {
		t.Fatalf("incidents = %#v", incidents)
	}
	pagination := out.(map[string]any)["pagination"].(map[string]any)
	if pagination["first"] != "f" || pagination["next"] != nil {
		t.Fatalf("pagination = %#v", pagination)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "better_stack.get_incident", Credentials: betterStackTestCredentials,
		Input: map[string]any{"incident_id": "42"},
	})
	if err != nil {
		t.Fatalf("get_incident: %v", err)
	}
	if out.(map[string]any)["incident"].(map[string]any)["id"] != "42" || out.(map[string]any)["included"].(map[string]any)["type"] != "monitor" {
		t.Fatalf("get_incident out = %#v", out)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "better_stack.create_incident", Credentials: betterStackTestCredentials,
		Input: map[string]any{"summary": "Outage", "name": "API", "policy_id": "policy-1", "metadata": map[string]any{"k": []any{map[string]any{"type": "String", "value": "v"}}}},
	})
	if err != nil {
		t.Fatalf("create_incident: %v", err)
	}
	if body["summary"] != "Outage" || body["name"] != "API" || body["policy_id"] != "policy-1" {
		t.Fatalf("create body = %#v", body)
	}
	if _, ok := body["metadata"].(map[string]any); !ok {
		t.Fatalf("metadata = %#v", body["metadata"])
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "better_stack.acknowledge_incident", Credentials: betterStackTestCredentials,
		Input: map[string]any{"incident_id": "42", "acknowledged_by": "ops@example.com"},
	})
	if err != nil || body["acknowledged_by"] != "ops@example.com" {
		t.Fatalf("acknowledge: %#v %v", body, err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "better_stack.escalate_incident", Credentials: betterStackTestCredentials,
		Input: map[string]any{"incident_id": "42", "escalation_type": "Team", "team_id": float64(7)},
	})
	if err != nil || body["escalation_type"] != "Team" || body["team_id"] != float64(7) {
		t.Fatalf("escalate: %#v %v", body, err)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "better_stack.list_incident_comments", Credentials: betterStackTestCredentials,
		Input: map[string]any{"incident_id": "42"},
	})
	if err != nil || len(out.(map[string]any)["comments"].([]any)) != 1 {
		t.Fatalf("list comments: %#v %v", out, err)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "better_stack.list_metadata", Credentials: betterStackTestCredentials,
		Input: map[string]any{"owner_type": "Monitor", "page": float64(2), "per_page": float64(5)},
	})
	if err != nil {
		t.Fatalf("list_metadata: %v", err)
	}
	if query.Get("owner_type") != "Monitor" || query.Get("page") != "2" || query.Get("per_page") != "5" {
		t.Fatalf("metadata query = %#v", query)
	}
	if out.(map[string]any)["pagination"].(map[string]any)["prev"] != "p" {
		t.Fatalf("metadata pagination = %#v", out)
	}
}

func TestBetterStackInputErrors(t *testing.T) {
	t.Parallel()

	executor := newBetterStackTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"better_stack.create_incident", map[string]any{}},
		{"better_stack.get_incident", map[string]any{}},
		{"better_stack.acknowledge_incident", map[string]any{}},
		{"better_stack.escalate_incident", map[string]any{"incident_id": "42"}},
		{"better_stack.list_incident_comments", map[string]any{}},
		{"better_stack.list_incidents", map[string]any{"per_page": float64(0)}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Credentials: betterStackTestCredentials, Input: test.input,
		})
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}
}

func TestBetterStackUpstreamErrors(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name   string
		action string
		status int
		body   string
		code   string
		want   int
	}{
		{"server error", "better_stack.list_incidents", http.StatusInternalServerError, `{"message":"boom"}`, "provider_error", http.StatusBadGateway},
		{"rate limited", "better_stack.list_incidents", http.StatusTooManyRequests, `{"message":"slow"}`, "rate_limited", http.StatusTooManyRequests},
		{"unauthorized", "better_stack.list_incidents", http.StatusUnauthorized, `{"message":"key"}`, "provider_error", http.StatusBadGateway},
		{"missing list", "better_stack.list_incidents", http.StatusNotFound, `{"message":"missing"}`, "provider_error", http.StatusBadGateway},
		{"missing incident", "better_stack.get_incident", http.StatusNotFound, `{"message":"missing"}`, "invalid_input", http.StatusUnprocessableEntity},
		{"unprocessable", "better_stack.list_incidents", http.StatusUnprocessableEntity, `{"errors":[{"title":"bad"}]}`, "invalid_input", http.StatusUnprocessableEntity},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := newBetterStackTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})
			input := map[string]any{"incident_id": "42"}
			if test.action == "better_stack.list_incidents" {
				input = nil
			}
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: test.action, Credentials: betterStackTestCredentials, Input: input,
			})
			providertest.RequireRuntimeStatus(t, err, test.code, test.want)
		})
	}
}

func TestBetterStackCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newBetterStackTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "better_stack.list_incidents", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestBetterStackUnknownAction(t *testing.T) {
	t.Parallel()

	executor := NewBetterStackExecutor()
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "better_stack.nope"})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}

func TestBetterStackProxyCredentialValidation(t *testing.T) {
	t.Parallel()

	for _, credentials := range []string{"", "not-json", `{"apiKey":" "}`} {
		_, err := NewBetterStackProxy().Proxy(context.Background(), contract.ProxyRequest{Path: "/api/v3/incidents", Credentials: credentials})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}
