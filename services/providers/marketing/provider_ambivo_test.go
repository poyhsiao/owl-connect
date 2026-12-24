package marketing

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const ambivoTestCredentials = `{"apiKey":"secret"}`

func newAmbivoTestExecutor(t *testing.T, handler http.HandlerFunc) *ambivoExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)

	return &ambivoExecutor{client: server.Client(), baseURL: server.URL}
}

func TestAmbivoActions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		action  string
		input   map[string]any
		payload string
		check   func(t *testing.T, r *http.Request, body map[string]any)
		verify  func(t *testing.T, out any)
	}{
		{
			name:   "list leads",
			action: "ambivo.list_leads",
			input: map[string]any{
				"matchFilter":  map[string]any{"status": "new"},
				"evalObjectId": true,
				"sort":         map[string]any{"name": 1},
				"pageSize":     25,
				"pageNum":      2,
				"startDate":    " 2026-01-01 ",
				"endDate":      "2026-02-01",
			},
			payload: `{"leads":[{"_id":"1"}],"page_size":25,"page_num":2}`,
			check: func(t *testing.T, r *http.Request, _ map[string]any) {
				if r.Method != http.MethodGet || r.URL.Path != "/crm/leads" {
					t.Fatalf("request = %s %s", r.Method, r.URL.Path)
				}
				query := r.URL.Query()
				if query.Get("match_filter_dict") != `{"status":"new"}` || query.Get("sort_dict") != `{"name":1}` {
					t.Fatalf("query = %s", r.URL.RawQuery)
				}
				if query.Get("eval_object_id") != "true" || query.Get("page_size") != "25" || query.Get("page_num") != "2" {
					t.Fatalf("query = %s", r.URL.RawQuery)
				}
				if query.Get("start_date") != "2026-01-01" || query.Get("end_date") != "2026-02-01" {
					t.Fatalf("query = %s", r.URL.RawQuery)
				}
			},
			verify: func(t *testing.T, out any) {
				record := out.(map[string]any)
				if len(record["leads"].([]any)) != 1 || record["pageSize"] != 25 || record["pageNum"] != 2 {
					t.Fatalf("output = %#v", record)
				}
			},
		},
		{
			name:    "list contacts array payload",
			action:  "ambivo.list_contacts",
			payload: `[{"_id":"c1"},{"_id":"c2"}]`,
			check: func(t *testing.T, r *http.Request, _ map[string]any) {
				if r.URL.Path != "/crm/contacts" {
					t.Fatalf("path = %s", r.URL.Path)
				}
			},
			verify: func(t *testing.T, out any) {
				record := out.(map[string]any)
				if len(record["contacts"].([]any)) != 2 {
					t.Fatalf("output = %#v", record)
				}
				if _, ok := record["raw"].([]any); !ok {
					t.Fatalf("raw = %#v", record["raw"])
				}
			},
		},
		{
			name:    "create lead",
			action:  "ambivo.create_lead",
			input:   map[string]any{"name": " Ann ", "email": "a@example.com", "employerName": "Acme", "tags": []any{"x"}},
			payload: `{"_id":"1","name":"Ann"}`,
			check: func(t *testing.T, r *http.Request, body map[string]any) {
				if r.Method != http.MethodPost || r.URL.Path != "/crm/leads" {
					t.Fatalf("request = %s %s", r.Method, r.URL.Path)
				}
				if body["name"] != "Ann" || body["employer_name"] != "Acme" || body["email"] != "a@example.com" {
					t.Fatalf("body = %#v", body)
				}
			},
			verify: func(t *testing.T, out any) {
				if out.(map[string]any)["record"].(map[string]any)["_id"] != "1" {
					t.Fatalf("output = %#v", out)
				}
			},
		},
		{
			name:    "update lead",
			action:  "ambivo.update_lead",
			input:   map[string]any{"leadId": "lead 1", "status": "won"},
			payload: `{"_id":"lead 1","status":"won"}`,
			check: func(t *testing.T, r *http.Request, body map[string]any) {
				if r.Method != http.MethodPatch || r.URL.Path != "/crm/leads/lead 1" {
					t.Fatalf("request = %s %s", r.Method, r.URL.Path)
				}
				if body["status"] != "won" {
					t.Fatalf("body = %#v", body)
				}
			},
		},
		{
			name:    "create task",
			action:  "ambivo.create_task",
			input:   map[string]any{"name": "Call", "priority": 1, "dueDate": 1700000000, "actionData": map[string]any{"a": true}},
			payload: `{"_id":"t1"}`,
			check: func(t *testing.T, r *http.Request, body map[string]any) {
				if body["name"] != "Call" || body["due_date"] != float64(1700000000) {
					t.Fatalf("body = %#v", body)
				}
				if body["action_data"].(map[string]any)["a"] != true {
					t.Fatalf("body = %#v", body)
				}
			},
		},
		{
			name:    "update task",
			action:  "ambivo.update_task",
			input:   map[string]any{"taskId": "t1", "isCompleted": true, "completedDate": 1700000001},
			payload: `{"_id":"t1","is_completed":true}`,
			check: func(t *testing.T, r *http.Request, body map[string]any) {
				if r.Method != http.MethodPatch || r.URL.Path != "/crm/tasks/t1" {
					t.Fatalf("request = %s %s", r.Method, r.URL.Path)
				}
				if body["is_completed"] != true || body["completed_date"] != float64(1700000001) {
					t.Fatalf("body = %#v", body)
				}
			},
		},
		{
			name:    "delete task",
			action:  "ambivo.delete_task",
			input:   map[string]any{"taskId": "t1"},
			payload: `{"deleted":true,"ids":["t1"]}`,
			check: func(t *testing.T, r *http.Request, _ map[string]any) {
				if r.Method != http.MethodDelete || r.URL.Path != "/crm/tasks/t1" {
					t.Fatalf("request = %s %s", r.Method, r.URL.Path)
				}
			},
			verify: func(t *testing.T, out any) {
				record := out.(map[string]any)
				if record["deleted"] != true || len(record["ids"].([]any)) != 1 {
					t.Fatalf("output = %#v", record)
				}
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			executor := newAmbivoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if got := r.Header.Get("Authorization"); got != "Bearer secret" {
					t.Errorf("Authorization = %q", got)
				}
				var body map[string]any
				raw, _ := io.ReadAll(r.Body)
				if len(raw) > 0 {
					_ = json.Unmarshal(raw, &body)
				}
				if test.check != nil {
					test.check(t, r, body)
				}
				_, _ = io.WriteString(w, test.payload)
			})

			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    test.action,
				Credentials: ambivoTestCredentials,
				Input:       test.input,
			})
			if err != nil {
				t.Fatalf("%s: %v", test.action, err)
			}
			if test.verify != nil {
				test.verify(t, out)
			}
		})
	}
}

func TestAmbivoInputValidation(t *testing.T) {
	t.Parallel()

	executor := newAmbivoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("the executor must validate input before calling Ambivo")
	})

	cases := []struct {
		name   string
		action string
		input  map[string]any
	}{
		{name: "create lead without name", action: "ambivo.create_lead"},
		{name: "update lead without id", action: "ambivo.update_lead", input: map[string]any{"name": "A"}},
		{name: "update contact blank id", action: "ambivo.update_contact", input: map[string]any{"contactId": "  "}},
		{name: "delete task without id", action: "ambivo.delete_task"},
		{name: "page size too small", action: "ambivo.list_leads", input: map[string]any{"pageSize": 0}},
		{name: "page size too large", action: "ambivo.list_leads", input: map[string]any{"pageSize": 501}},
		{name: "page number zero", action: "ambivo.list_tasks", input: map[string]any{"pageNum": 0}},
		{name: "match filter not object", action: "ambivo.list_leads", input: map[string]any{"matchFilter": "status=new"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    tc.action,
				Credentials: ambivoTestCredentials,
				Input:       tc.input,
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestAmbivoCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newAmbivoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("unexpected request")
	})

	for _, credentials := range []string{"", "not json", `{"apiKey":"  "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "ambivo.list_leads",
			Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestAmbivoUpstreamErrors(t *testing.T) {
	t.Parallel()

	cases := []struct {
		status int
		body   string
		code   string
		want   int
	}{
		{status: http.StatusTooManyRequests, body: `{"detail":"slow down"}`, code: "rate_limited", want: http.StatusTooManyRequests},
		{status: http.StatusUnauthorized, body: `{"detail":"bad token"}`, code: "provider_error", want: http.StatusBadGateway},
		{status: http.StatusNotFound, body: `{"error":{"message":"missing"}}`, code: "provider_error", want: http.StatusNotFound},
		{status: http.StatusBadRequest, body: `{"detail":[{"msg":"bad field"}]}`, code: "provider_error", want: http.StatusBadRequest},
		{status: http.StatusInternalServerError, body: `oops`, code: "provider_error", want: http.StatusBadGateway},
	}
	for _, tc := range cases {
		t.Run(http.StatusText(tc.status), func(t *testing.T) {
			t.Parallel()

			executor := newAmbivoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			})

			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "ambivo.list_leads",
				Credentials: ambivoTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, tc.code, tc.want)
		})
	}
}

func TestAmbivoMalformedJSON(t *testing.T) {
	t.Parallel()

	executor := newAmbivoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `not json`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "ambivo.list_leads",
		Credentials: ambivoTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}

func TestAmbivoAuthorizationHeader(t *testing.T) {
	t.Parallel()

	if got := ambivoAuthorizationHeader("token"); got != "Bearer token" {
		t.Fatalf("header = %q", got)
	}
	if got := ambivoAuthorizationHeader("Bearer token"); got != "Bearer token" {
		t.Fatalf("header = %q", got)
	}
}
