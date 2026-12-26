package productivity

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const hubPlannerCredentials = `{"apiKey":"hp-secret-key"}`

func newHubPlannerTestExecutor(t *testing.T, handler http.HandlerFunc) *hubPlannerExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewHubPlannerExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestHubPlannerProjectsAndResources(t *testing.T) {
	t.Parallel()

	var gotAuth string
	var gotMethod, gotPath string
	var gotBody map[string]any
	executor := newHubPlannerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotAuth, gotMethod, gotPath = r.Header.Get("authorization"), r.Method, r.URL.EscapedPath()
		raw, _ := io.ReadAll(r.Body)
		if len(raw) > 0 {
			_ = json.Unmarshal(raw, &gotBody)
		} else {
			gotBody = nil
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/project":
			if r.URL.Query().Get("limit") != "5" || len(r.URL.Query()["sort"]) != 2 {
				t.Errorf("query = %s", r.URL.RawQuery)
			}
			_, _ = io.WriteString(w, `[{"id":"p1","name":"Alpha"}]`)
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/project/"):
			_, _ = io.WriteString(w, `{"id":"p/1","name":"Alpha"}`)
		case r.Method == http.MethodPost && r.URL.Path == "/project":
			_, _ = io.WriteString(w, `{"id":"p2","name":"Beta"}`)
		case r.Method == http.MethodGet && r.URL.Path == "/resource":
			_, _ = io.WriteString(w, `[{"id":"r1","firstName":"Ada"}]`)
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/resource/"):
			_, _ = io.WriteString(w, `{"id":"r1","firstName":"Ada"}`)
		case r.Method == http.MethodPost && r.URL.Path == "/resource":
			_, _ = io.WriteString(w, `{"id":"r2","firstName":"Grace"}`)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
	})

	list, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "hub_planner.list_projects",
		Input:       map[string]any{"limit": float64(5), "sort": []any{"name", "-start"}},
		Credentials: hubPlannerCredentials,
	})
	if err != nil {
		t.Fatalf("list_projects: %v", err)
	}
	if gotAuth != "hp-secret-key" || len(list.(map[string]any)["projects"].([]any)) != 1 {
		t.Fatalf("auth=%q list=%#v", gotAuth, list)
	}

	project, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "hub_planner.get_project", Input: map[string]any{"projectId": "p/1"},
		Credentials: hubPlannerCredentials,
	})
	if err != nil || gotPath != "/project/p%2F1" || project.(map[string]any)["project"].(map[string]any)["id"] != "p/1" {
		t.Fatalf("get_project = %#v, path=%q, err=%v", project, gotPath, err)
	}

	created, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "hub_planner.create_project",
		Input: map[string]any{
			"name": "Beta", "useProjectDuration": true, "start": "2026-01-01", "end": "2026-02-01",
			"resources": []any{"r1"}, "status": "STATUS_ACTIVE",
		},
		Credentials: hubPlannerCredentials,
	})
	if err != nil || created.(map[string]any)["project"].(map[string]any)["id"] != "p2" {
		t.Fatalf("create_project = %#v, %v", created, err)
	}
	if gotBody["resources"].([]any)[0] != "r1" || gotBody["name"] != "Beta" {
		t.Fatalf("create body = %#v", gotBody)
	}

	resources, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "hub_planner.list_resources", Input: map[string]any{}, Credentials: hubPlannerCredentials,
	})
	if err != nil || len(resources.(map[string]any)["resources"].([]any)) != 1 {
		t.Fatalf("list_resources = %#v, %v", resources, err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "hub_planner.get_resource", Input: map[string]any{"resourceId": "r1"}, Credentials: hubPlannerCredentials,
	})
	if err != nil || gotMethod != http.MethodGet {
		t.Fatalf("get_resource: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "hub_planner.create_resource",
		Input:       map[string]any{"firstName": "Grace", "email": "grace@example.com", "sendInviteEmail": true, "calendarIds": []any{"c1"}},
		Credentials: hubPlannerCredentials,
	})
	if err != nil || gotBody["calendarIds"].([]any)[0] != "c1" {
		t.Fatalf("create_resource = %#v, %v", gotBody, err)
	}
}

func TestHubPlannerInputValidation(t *testing.T) {
	t.Parallel()

	executor := newHubPlannerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	for _, test := range []struct {
		name   string
		action string
		input  map[string]any
	}{
		{"missing name", "hub_planner.create_project", map[string]any{}},
		{"duration without end", "hub_planner.create_project", map[string]any{"name": "p", "useProjectDuration": true, "start": "2026-01-01"}},
		{"start without duration", "hub_planner.create_project", map[string]any{"name": "p", "start": "2026-01-01"}},
		{"bad status", "hub_planner.create_project", map[string]any{"name": "p", "status": "BAD"}},
		{"limit too high", "hub_planner.list_projects", map[string]any{"limit": float64(1001)}},
		{"missing firstName", "hub_planner.create_resource", map[string]any{}},
		{"invite without email", "hub_planner.create_resource", map[string]any{"firstName": "A", "sendInviteEmail": true}},
		{"missing projectId", "hub_planner.get_project", map[string]any{}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: test.action, Input: test.input, Credentials: hubPlannerCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestHubPlannerCredentialAndUpstreamErrors(t *testing.T) {
	t.Parallel()

	executor := newHubPlannerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "hub_planner.list_projects", Input: map[string]any{}, Credentials: credentials,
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
		{"rate limited", http.StatusTooManyRequests, `{"message":"slow"}`, "rate_limited", 429},
		{"unauthorized", http.StatusUnauthorized, `{"message":"bad hp-secret-key"}`, "provider_error", 502},
		{"bad request", http.StatusBadRequest, `{"error":{"message":"invalid"}}`, "provider_error", 400},
		{"server error", http.StatusInternalServerError, ``, "provider_error", 502},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			server := newHubPlannerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})
			_, err := server.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "hub_planner.list_projects", Input: map[string]any{}, Credentials: hubPlannerCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, test.code, test.want)
			var runtimeError *contract.RuntimeError
			if errors.As(err, &runtimeError) && strings.Contains(runtimeError.Message, "hp-secret-key") {
				t.Fatalf("error leaked key: %v", err)
			}
		})
	}
}

func TestHubPlannerUnknownAction(t *testing.T) {
	t.Parallel()

	_, err := NewHubPlannerExecutor().Execute(context.Background(), contract.ExecuteRequest{ActionID: "hub_planner.nope"})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}
