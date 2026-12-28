package productivity

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const desktimeTestCredentials = `{"apiKey":"desktime-secret"}`

func newDesktimeTestExecutor(t *testing.T, handler http.HandlerFunc) *desktimeExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewDesktimeExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestDesktimeActions(t *testing.T) {
	t.Parallel()

	projectPayload := map[string]any{"id": float64(1), "name": "P", "created": "2026-01-01", "tasks": []any{map[string]any{"id": float64(2), "name": "T"}}}
	createdPayload := map[string]any{"id": float64(3), "name": "New", "created_at": "2026-01-02"}
	cases := []struct {
		action, method, path string
		input                map[string]any
		wantQuery            map[string]string
		response             string
		want                 map[string]any
	}{
		{
			"desktime.get_company", http.MethodGet, "/company", nil,
			map[string]string{"apiKey": "desktime-secret"},
			`{"company":{"name":"Acme"}}`,
			map[string]any{"data": map[string]any{"company": map[string]any{"name": "Acme"}}},
		},
		{
			"desktime.list_employees", http.MethodGet, "/employees",
			map[string]any{"date": "2026-01-01", "period": "day"},
			map[string]string{"apiKey": "desktime-secret", "date": "2026-01-01", "period": "day"},
			`{"employees":[]}`,
			map[string]any{"data": map[string]any{"employees": []any{}}},
		},
		{
			"desktime.get_employee", http.MethodGet, "/employee",
			map[string]any{"employeeId": float64(7), "date": "2026-01-01"},
			map[string]string{"apiKey": "desktime-secret", "id": "7", "date": "2026-01-01"},
			`{"employee":{"id":7}}`,
			map[string]any{"data": map[string]any{"employee": map[string]any{"id": float64(7)}}},
		},
		{
			"desktime.list_projects", http.MethodGet, "/projects", nil,
			map[string]string{"apiKey": "desktime-secret"},
			`{"projects":[{"id":1,"name":"P","created":"2026-01-01","tasks":[{"id":2,"name":"T"}]}]}`,
			map[string]any{
				"data": map[string]any{"projects": []any{projectPayload}},
				"projects": []any{map[string]any{
					"id": int64(1), "name": "P", "createdAt": "2026-01-01", "raw": projectPayload,
					"tasks": []any{map[string]any{
						"id": int64(2), "name": "T", "raw": map[string]any{"id": float64(2), "name": "T"},
					}},
				}},
			},
		},
		{
			"desktime.create_project", http.MethodPost, "/create-project",
			map[string]any{"project": "New", "task": "Build"},
			map[string]string{"apiKey": "desktime-secret", "project": "New", "task": "Build"},
			`{"project":{"id":3,"name":"New","created_at":"2026-01-02"}}`,
			map[string]any{
				"data": map[string]any{"project": createdPayload},
				"project": map[string]any{
					"id": int64(3), "name": "New", "createdAt": "2026-01-02", "tasks": []any{}, "raw": createdPayload,
				},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var gotMethod, gotPath string
			var gotQuery url.Values
			executor := newDesktimeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				gotMethod, gotPath, gotQuery = r.Method, r.URL.Path, r.URL.Query()
				_, _ = io.WriteString(w, tc.response)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: desktimeTestCredentials,
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if gotMethod != tc.method || gotPath != tc.path {
				t.Errorf("request = %s %s", gotMethod, gotPath)
			}
			for key, value := range tc.wantQuery {
				if gotQuery.Get(key) != value {
					t.Errorf("query[%q] = %q, want %q", key, gotQuery.Get(key), value)
				}
			}
			payload, ok := out.(map[string]any)
			if !ok {
				t.Fatalf("payload = %#v", out)
			}
			for key, want := range tc.want {
				if !reflect.DeepEqual(payload[key], want) {
					t.Errorf("%s[%q] = %#v (%T), want %#v (%T)", tc.action, key, payload[key], payload[key], want, want)
				}
			}
		})
	}
}

func TestDesktimeEmployeeIDValidation(t *testing.T) {
	t.Parallel()

	executor := newDesktimeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("invalid employeeId should not reach upstream")
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "desktime.get_employee", Input: map[string]any{"employeeId": "abc"},
		Credentials: desktimeTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
}

func TestDesktimeErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	executor := newDesktimeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"message":"bad desktime-secret"}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "desktime.create_project", Credentials: desktimeTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "desktime.get_company", Credentials: `{}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "desktime.unknown", Credentials: desktimeTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "desktime.get_company", Credentials: desktimeTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "desktime-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
}
