package marketing

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"reflect"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const amplemarketTestCredentials = `{"apiKey":"secret"}`

func newAmplemarketTestExecutor(t *testing.T, handler http.HandlerFunc) *amplemarketExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)

	return &amplemarketExecutor{client: server.Client(), baseURL: server.URL}
}

func TestAmplemarketActions(t *testing.T) {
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
			name:    "account details",
			action:  "amplemarket.get_account_details",
			payload: `{"id":"a1","name":"Acme","email":"leak@example.com"}`,
			check: func(t *testing.T, r *http.Request, _ map[string]any) {
				if r.Method != http.MethodGet || r.URL.Path != "/account-info" {
					t.Fatalf("request = %s %s", r.Method, r.URL.Path)
				}
			},
			verify: func(t *testing.T, out any) {
				want := map[string]any{"id": "a1", "name": "Acme"}
				if got := out.(map[string]any)["account"]; !reflect.DeepEqual(got, want) {
					t.Fatalf("account = %#v, want %#v", got, want)
				}
			},
		},
		{
			name:    "get contact",
			action:  "amplemarket.get_contact",
			input:   map[string]any{"id": "c1"},
			payload: `{"id":"c1","name":"Ann"}`,
			check: func(t *testing.T, r *http.Request, _ map[string]any) {
				if r.URL.Path != "/contacts/c1" {
					t.Fatalf("path = %s", r.URL.Path)
				}
			},
			verify: func(t *testing.T, out any) {
				if out.(map[string]any)["contact"].(map[string]any)["name"] != "Ann" {
					t.Fatalf("output = %#v", out)
				}
			},
		},
		{
			name:    "get contact by email",
			action:  "amplemarket.get_contact_by_email",
			input:   map[string]any{"email": "a@b.co"},
			payload: `{"id":"c1"}`,
			check: func(t *testing.T, r *http.Request, _ map[string]any) {
				if r.URL.Path != "/contacts/email/a@b.co" {
					t.Fatalf("path = %s", r.URL.Path)
				}
			},
		},
		{
			name:    "list contacts",
			action:  "amplemarket.list_contacts",
			input:   map[string]any{"ids": []any{"c1", "c2"}},
			payload: `{"contacts":[{"id":"c1"}]}`,
			check: func(t *testing.T, r *http.Request, _ map[string]any) {
				ids := r.URL.Query()["ids[]"]
				if len(ids) != 2 || ids[0] != "c1" || ids[1] != "c2" {
					t.Fatalf("ids = %#v", ids)
				}
			},
			verify: func(t *testing.T, out any) {
				if len(out.(map[string]any)["contacts"].([]any)) != 1 {
					t.Fatalf("output = %#v", out)
				}
			},
		},
		{
			name:   "list lead lists",
			action: "amplemarket.list_lead_lists",
			input: map[string]any{
				"page_size":   50,
				"page_after":  "cursor1",
				"page_before": "cursor0",
				"status":      "active",
				"owner_email": "owner@example.com",
			},
			payload: `{"lead_lists":[{"id":"l1"}],"_links":{"next":{"href":"https://api.amplemarket.com/lead-lists?page[after]=cursor2"},"prev":{"href":"/lead-lists?page[before]=cursor0"}}}`,
			check: func(t *testing.T, r *http.Request, _ map[string]any) {
				query := r.URL.Query()
				if query.Get("page[size]") != "50" || query.Get("page[after]") != "cursor1" || query.Get("page[before]") != "cursor0" {
					t.Fatalf("query = %s", r.URL.RawQuery)
				}
				if query.Get("status") != "active" || query.Get("owner_email") != "owner@example.com" {
					t.Fatalf("query = %s", r.URL.RawQuery)
				}
			},
			verify: func(t *testing.T, out any) {
				record := out.(map[string]any)
				if len(record["lead_lists"].([]any)) != 1 || record["nextCursor"] != "cursor2" || record["previousCursor"] != "cursor0" {
					t.Fatalf("output = %#v", record)
				}
			},
		},
		{
			name:    "get lead list unwraps named object",
			action:  "amplemarket.get_lead_list",
			input:   map[string]any{"id": "l1"},
			payload: `{"lead_list":{"id":"l1","name":"List"}}`,
			verify: func(t *testing.T, out any) {
				if out.(map[string]any)["lead_list"].(map[string]any)["name"] != "List" {
					t.Fatalf("output = %#v", out)
				}
			},
		},
		{
			name:    "list tasks",
			action:  "amplemarket.list_tasks",
			input:   map[string]any{"status": "open", "type": "call", "user_id": "u1", "user_email": "u@example.com"},
			payload: `{"tasks":[{"id":"t1"}],"_links":{}}`,
			check: func(t *testing.T, r *http.Request, _ map[string]any) {
				query := r.URL.Query()
				if query.Get("status") != "open" || query.Get("type") != "call" || query.Get("user_id") != "u1" || query.Get("user_email") != "u@example.com" {
					t.Fatalf("query = %s", r.URL.RawQuery)
				}
			},
		},
		{
			name:    "complete task",
			action:  "amplemarket.complete_task",
			input:   map[string]any{"id": "t1"},
			payload: `{"task":{"id":"t1","status":"completed"}}`,
			check: func(t *testing.T, r *http.Request, _ map[string]any) {
				if r.Method != http.MethodPatch || r.URL.Path != "/tasks/t1/complete" {
					t.Fatalf("request = %s %s", r.Method, r.URL.Path)
				}
			},
			verify: func(t *testing.T, out any) {
				if out.(map[string]any)["task"].(map[string]any)["status"] != "completed" {
					t.Fatalf("output = %#v", out)
				}
			},
		},
		{
			name:    "skip task",
			action:  "amplemarket.skip_task",
			input:   map[string]any{"id": "t1"},
			payload: `{"id":"t1","status":"skipped"}`,
			check: func(t *testing.T, r *http.Request, _ map[string]any) {
				if r.Method != http.MethodPatch || r.URL.Path != "/tasks/t1/skip" {
					t.Fatalf("request = %s %s", r.Method, r.URL.Path)
				}
			},
			verify: func(t *testing.T, out any) {
				if out.(map[string]any)["task"].(map[string]any)["status"] != "skipped" {
					t.Fatalf("output = %#v", out)
				}
			},
		},
		{
			name:    "task statuses",
			action:  "amplemarket.list_task_statuses",
			payload: `{"statuses":["open","completed"]}`,
			verify: func(t *testing.T, out any) {
				if len(out.(map[string]any)["statuses"].([]any)) != 2 {
					t.Fatalf("output = %#v", out)
				}
			},
		},
		{
			name:    "task types",
			action:  "amplemarket.list_task_types",
			payload: `{"types":["call","email"]}`,
			check: func(t *testing.T, r *http.Request, _ map[string]any) {
				if r.URL.Path != "/tasks/types" {
					t.Fatalf("path = %s", r.URL.Path)
				}
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			executor := newAmplemarketTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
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
				Credentials: amplemarketTestCredentials,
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

func TestAmplemarketInputValidation(t *testing.T) {
	t.Parallel()

	executor := newAmplemarketTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("the executor must validate input before calling Amplemarket")
	})

	cases := []struct {
		name   string
		action string
		input  map[string]any
	}{
		{name: "get contact without id", action: "amplemarket.get_contact"},
		{name: "get contact by blank email", action: "amplemarket.get_contact_by_email", input: map[string]any{"email": "  "}},
		{name: "list contacts without ids", action: "amplemarket.list_contacts"},
		{name: "list contacts ids not array", action: "amplemarket.list_contacts", input: map[string]any{"ids": "c1"}},
		{name: "list contacts blank id", action: "amplemarket.list_contacts", input: map[string]any{"ids": []any{"c1", " "}}},
		{name: "page size too small", action: "amplemarket.list_lead_lists", input: map[string]any{"page_size": 0}},
		{name: "page size too large", action: "amplemarket.list_tasks", input: map[string]any{"page_size": 101}},
		{name: "task status not string", action: "amplemarket.list_tasks", input: map[string]any{"status": 1}},
		{name: "complete task without id", action: "amplemarket.complete_task"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    tc.action,
				Credentials: amplemarketTestCredentials,
				Input:       tc.input,
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestAmplemarketCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newAmplemarketTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("unexpected request")
	})

	for _, credentials := range []string{"", "not json", `{"apiKey":"  "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "amplemarket.get_account_details",
			Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestAmplemarketUpstreamErrors(t *testing.T) {
	t.Parallel()

	cases := []struct {
		status int
		body   string
		code   string
		want   int
	}{
		{status: http.StatusTooManyRequests, body: `{"message":"slow down"}`, code: "rate_limited", want: http.StatusTooManyRequests},
		{status: http.StatusUnauthorized, body: `{"message":"bad key"}`, code: "provider_error", want: http.StatusBadGateway},
		{status: http.StatusForbidden, body: `{"message":"forbidden"}`, code: "provider_error", want: http.StatusBadGateway},
		{status: http.StatusNotFound, body: `{"message":"missing"}`, code: "invalid_input", want: http.StatusUnprocessableEntity},
		{status: http.StatusUnprocessableEntity, body: `{"_errors":[{"detail":"bad field"}]}`, code: "invalid_input", want: http.StatusUnprocessableEntity},
		{status: http.StatusInternalServerError, body: `oops`, code: "provider_error", want: http.StatusBadGateway},
	}
	for _, tc := range cases {
		t.Run(http.StatusText(tc.status), func(t *testing.T) {
			t.Parallel()

			executor := newAmplemarketTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			})

			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "amplemarket.get_account_details",
				Credentials: amplemarketTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, tc.code, tc.want)
		})
	}
}

func TestAmplemarketMalformedJSON(t *testing.T) {
	t.Parallel()

	executor := newAmplemarketTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `not json`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "amplemarket.get_account_details",
		Credentials: amplemarketTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}
