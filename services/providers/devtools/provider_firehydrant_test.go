package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func firehydrantTestExecutor(t *testing.T, handler http.HandlerFunc) *firehydrantExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	return &firehydrantExecutor{client: server.Client(), baseURL: server.URL + "/v1"}
}

func firehydrantExecute(e *firehydrantExecutor, action string, input map[string]any) (any, error) {
	return e.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: `{"apiKey":"fh-secret"}`,
	})
}

func TestFirehydrantExecutorActions(t *testing.T) {
	t.Parallel()
	var method, path, query, auth string
	var body map[string]any
	e := firehydrantTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		method, path, query, auth = r.Method, r.URL.EscapedPath(), r.URL.RawQuery, r.Header.Get("Authorization")
		if method == http.MethodPost {
			_ = json.NewDecoder(r.Body).Decode(&body)
		}
		switch {
		case strings.HasSuffix(path, "/incidents") && method == http.MethodGet:
			_, _ = w.Write([]byte(`{"data":[{"id":"i1","name":"Outage","number":7}],"pagination":{"count":1,"page":1}}`))
		case path == "/v1/incidents" && method == http.MethodPost:
			_, _ = w.Write([]byte(`{"id":"i2","name":"New"}`))
		case strings.HasSuffix(path, "/services"):
			_, _ = w.Write([]byte(`{"data":[{"id":"s1","name":"API","service_tier":1}],"pagination":{"count":1}}`))
		case strings.HasSuffix(path, "/environments"):
			_, _ = w.Write([]byte(`{"data":[{"id":"e1","name":"Prod"}],"pagination":{"count":1}}`))
		default:
			_, _ = w.Write([]byte(`{"id":"i1","name":"Outage"}`))
		}
	})

	out, err := firehydrantExecute(e, "firehydrant.list_incidents", map[string]any{"perPage": 10, "status": "open"})
	if err != nil || method != http.MethodGet || auth != "Bearer fh-secret" || query != "per_page=10&status=open" {
		t.Fatalf("list_incidents: %v %s %s %s", err, method, auth, query)
	}
	if out.(map[string]any)["incidents"].([]any)[0].(map[string]any)["number"] != 7 {
		t.Fatalf("incidents = %#v", out)
	}

	out, err = firehydrantExecute(e, "firehydrant.get_incident", map[string]any{"incidentId": "i/1"})
	if err != nil || path != "/v1/incidents/i%2F1" || out.(map[string]any)["incident"].(map[string]any)["name"] != "Outage" {
		t.Fatalf("get_incident: %v %s %#v", err, path, out)
	}

	out, err = firehydrantExecute(e, "firehydrant.create_incident", map[string]any{"name": "New", "tagList": []any{"prod"}, "impacts": []any{map[string]any{"type": "service", "id": "s1", "conditionId": "c1"}}})
	if err != nil || method != http.MethodPost || body["name"] != "New" || body["tag_list"] == nil || body["impacts"] == nil {
		t.Fatalf("create_incident: %v %s %#v", err, method, body)
	}
	if out.(map[string]any)["incident"].(map[string]any)["id"] != "i2" {
		t.Fatalf("incident = %#v", out)
	}

	out, err = firehydrantExecute(e, "firehydrant.list_services", nil)
	if err != nil || path != "/v1/services" || out.(map[string]any)["services"].([]any)[0].(map[string]any)["serviceTier"] != 1 {
		t.Fatalf("list_services: %v %s %#v", err, path, out)
	}

	_, err = firehydrantExecute(e, "firehydrant.get_service", map[string]any{"serviceId": "s1"})
	if err != nil || path != "/v1/services/s1" {
		t.Fatalf("get_service: %v %s", err, path)
	}

	out, err = firehydrantExecute(e, "firehydrant.list_environments", nil)
	if err != nil || path != "/v1/environments" || len(out.(map[string]any)["environments"].([]any)) != 1 {
		t.Fatalf("list_environments: %v %s %#v", err, path, out)
	}

	_, err = firehydrantExecute(e, "firehydrant.get_environment", map[string]any{"environmentId": "e1"})
	if err != nil || path != "/v1/environments/e1" {
		t.Fatalf("get_environment: %v %s", err, path)
	}
}

func TestFirehydrantExecutorValidation(t *testing.T) {
	t.Parallel()
	e := firehydrantTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream request: %s", r.URL)
	})
	_, err := firehydrantExecute(e, "firehydrant.unknown", nil)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"firehydrant.get_incident", map[string]any{}},
		{"firehydrant.get_service", map[string]any{}},
		{"firehydrant.get_environment", map[string]any{}},
		{"firehydrant.create_incident", map[string]any{}},
	} {
		_, err = firehydrantExecute(e, tc.action, tc.input)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
}

func TestFirehydrantExecutorErrorsAndRedaction(t *testing.T) {
	t.Parallel()
	e := firehydrantTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"invalid fh-secret"}`))
	})
	_, err := firehydrantExecute(e, "firehydrant.list_incidents", nil)
	providertest.RequireRuntimeStatus(t, err, "provider_error", 502)
	if strings.Contains(err.Error(), "fh-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	e429 := firehydrantTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = firehydrantExecute(e429, "firehydrant.list_incidents", nil)
	providertest.RequireRuntimeStatus(t, err, "rate_limited", 429)

	bad := firehydrantTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`["not-object"]`))
	})
	_, err = firehydrantExecute(bad, "firehydrant.list_incidents", nil)
	providertest.AssertRuntimeCode(t, err, "provider_error")
}

func TestFirehydrantExecutorCredentialErrors(t *testing.T) {
	t.Parallel()
	e := firehydrantTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {})
	for _, credentials := range []string{"", "not-json", `{"apiKey":""}`} {
		_, err := e.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "firehydrant.list_incidents", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}
