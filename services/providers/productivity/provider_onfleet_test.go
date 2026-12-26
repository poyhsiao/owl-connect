package productivity

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const onfleetTestCredentials = `{"apiKey":"onfleet-secret"}`

var onfleetTestAuth = "Basic " + base64.StdEncoding.EncodeToString([]byte("onfleet-secret:"))

func newOnfleetTestExecutor(t *testing.T, handler http.HandlerFunc) *onfleetExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewOnfleetExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestOnfleetActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		method string
		path   string
		query  string
		body   any
		reply  string
	}{
		{"onfleet.create_task", map[string]any{"destination": map[string]any{"address": "1 Main"}, "recipients": []any{"r1"}}, http.MethodPost, "/tasks", "", map[string]any{"destination": map[string]any{"address": "1 Main"}, "recipients": []any{"r1"}}, `{"id":"t1"}`},
		{"onfleet.list_tasks", map[string]any{"from": 1000, "state": []any{"0", "1"}}, http.MethodGet, "/tasks/all", "from=1000&state=0%2C1", nil, `{"tasks":[{"id":"t1"}],"lastId":"t1"}`},
		{"onfleet.get_task", map[string]any{"taskId": "t1"}, http.MethodGet, "/tasks/t1", "", nil, `{"id":"t1"}`},
		{"onfleet.update_task", map[string]any{"taskId": "t1", "notes": "Updated"}, http.MethodPut, "/tasks/t1", "", map[string]any{"notes": "Updated"}, `{"id":"t1"}`},
		{"onfleet.clone_task", map[string]any{"taskId": "t1", "options": []any{"copyNotes"}}, http.MethodPost, "/tasks/t1/clone", "", map[string]any{"options": []any{"copyNotes"}}, `{"id":"t2"}`},
		{"onfleet.complete_task", map[string]any{"taskId": "t1", "completionDetails": map[string]any{"success": true}}, http.MethodPost, "/tasks/t1/complete", "", map[string]any{"completionDetails": map[string]any{"success": true}}, `{}`},
		{"onfleet.delete_task", map[string]any{"taskId": "t1"}, http.MethodDelete, "/tasks/t1", "", nil, ``},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			called := false
			executor := newOnfleetTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				called = true
				if r.Method != tc.method || r.URL.Path != tc.path || r.URL.RawQuery != tc.query {
					t.Errorf("got %s %s?%s, want %s %s?%s", r.Method, r.URL.Path, r.URL.RawQuery, tc.method, tc.path, tc.query)
				}
				if r.Header.Get("authorization") != onfleetTestAuth {
					t.Errorf("authorization = %q", r.Header.Get("authorization"))
				}
				if tc.body != nil {
					var got any
					if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
						t.Fatalf("decode body: %v", err)
					}
					want, _ := json.Marshal(tc.body)
					have, _ := json.Marshal(got)
					if string(have) != string(want) {
						t.Errorf("body = %s, want %s", have, want)
					}
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tc.reply))
			})
			result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    tc.action,
				Credentials: onfleetTestCredentials,
				Input:       tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if !called {
				t.Fatal("upstream was not called")
			}
			if (tc.action == "onfleet.complete_task" || tc.action == "onfleet.delete_task") && result.(map[string]any)["success"] != true {
				t.Fatalf("result = %#v", result)
			}
		})
	}
}

func TestOnfleetValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newOnfleetTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"onfleet-secret denied"}`))
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"onfleet.create_task", nil},
		{"onfleet.create_task", map[string]any{"destination": "1 Main"}},
		{"onfleet.create_task", map[string]any{"destination": "1 Main", "recipients": []any{"r1"}, "priority": 500}},
		{"onfleet.get_task", nil},
		{"onfleet.update_task", nil},
		{"onfleet.clone_task", nil},
		{"onfleet.complete_task", map[string]any{"taskId": "t1"}},
		{"onfleet.delete_task", nil},
		{"onfleet.list_tasks", nil},
		{"onfleet.unknown", nil},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    tc.action,
			Credentials: onfleetTestCredentials,
			Input:       tc.input,
		})
		if tc.action == "onfleet.unknown" {
			providertest.RequireRuntimeStatus(t, err, contract.ErrActionNotFound.Code, http.StatusNotFound)
			continue
		}
		providertest.RequireRuntimeStatus(t, err, contract.ErrInvalidInput.Code, http.StatusUnprocessableEntity)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "onfleet.get_task",
		Credentials: `{}`,
		Input:       map[string]any{"taskId": "t1"},
	})
	providertest.RequireRuntimeStatus(t, err, contract.ErrCredentialInvalid.Code, http.StatusUnprocessableEntity)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "onfleet.get_task",
		Credentials: onfleetTestCredentials,
		Input:       map[string]any{"taskId": "t1"},
	})
	if err == nil || strings.Contains(err.Error(), "onfleet-secret") {
		t.Fatalf("expected redacted upstream error, got %v", err)
	}
	providertest.AssertRuntimeCode(t, err, "provider_error")
}
