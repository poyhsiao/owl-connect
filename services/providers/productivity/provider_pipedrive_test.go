package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const pipedriveTestCredentials = `{"apiKey":"pipedrive-secret"}`

func newPipedriveTestExecutor(t *testing.T, handler http.HandlerFunc) *pipedriveExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPipedriveExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestPipedriveActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantQuery  string
		response   string
		check      func(t *testing.T, out any)
	}{
		{
			action: "pipedrive.list_persons", input: map[string]any{"start": 0},
			wantPath: "/api/v2/persons", wantQuery: "start=0",
			response: `{"success":true,"data":[{"id":1}],"additional_data":{"pagination":{"next_cursor":"c2"}}}`,
			check: func(t *testing.T, out any) {
				if out.(map[string]any)["nextCursor"] != "c2" || len(out.(map[string]any)["persons"].([]any)) != 1 {
					t.Fatalf("out = %v", out)
				}
			},
		},
		{
			action: "pipedrive.get_person", input: map[string]any{"personId": 1},
			wantPath: "/api/v2/persons/1", response: `{"success":true,"data":{"id":1,"name":"Alice"}}`,
			check: func(t *testing.T, out any) {
				if out.(map[string]any)["person"].(map[string]any)["name"] != "Alice" {
					t.Fatalf("out = %v", out)
				}
			},
		},
		{
			action: "pipedrive.create_person", input: map[string]any{"name": "Bob", "ownerId": 3},
			wantMethod: http.MethodPost, wantPath: "/api/v2/persons",
			response: `{"success":true,"data":{"id":2,"name":"Bob"}}`,
		},
		{
			action: "pipedrive.update_deal", input: map[string]any{"dealId": 5, "title": "Big"},
			wantMethod: http.MethodPatch, wantPath: "/api/v2/deals/5",
			response: `{"success":true,"data":{"id":5,"title":"Big"}}`,
		},
		{
			action: "pipedrive.delete_activity", input: map[string]any{"activityId": 7},
			wantMethod: http.MethodDelete, wantPath: "/api/v2/activities/7",
			response: `{"success":true,"data":{"id":7}}`,
			check: func(t *testing.T, out any) {
				if out.(map[string]any)["deleted"] != true {
					t.Fatalf("out = %v", out)
				}
			},
		},
		{
			action: "pipedrive.search_organizations", input: map[string]any{"term": "Acme"},
			wantPath: "/api/v2/organizations/search", wantQuery: "term=Acme",
			response: `{"success":true,"data":{"items":[{"id":9}]}}`,
			check: func(t *testing.T, out any) {
				if len(out.(map[string]any)["items"].([]any)) != 1 {
					t.Fatalf("out = %v", out)
				}
			},
		},
		{
			action: "pipedrive.list_pipelines", wantPath: "/api/v2/pipelines",
			response: `{"success":true,"data":[{"id":1}]}`,
		},
		{
			action: "pipedrive.get_stage", input: map[string]any{"stageId": 4},
			wantPath: "/api/v2/stages/4", response: `{"success":true,"data":{"id":4}}`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			method := tc.wantMethod
			if method == "" {
				method = http.MethodGet
			}
			executor := newPipedriveTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != method || r.URL.Path != tc.wantPath || r.Header.Get("x-api-token") != "pipedrive-secret" {
					t.Errorf("request = %s %s token=%q", r.Method, r.URL.Path, r.Header.Get("x-api-token"))
				}
				if tc.wantQuery != "" && r.URL.RawQuery != tc.wantQuery {
					t.Errorf("query = %q, want %q", r.URL.RawQuery, tc.wantQuery)
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: pipedriveTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if tc.check != nil {
				tc.check(t, out)
			}
		})
	}
}

func TestPipedriveAllActionsAreSupported(t *testing.T) {
	t.Parallel()
	executor := newPipedriveTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"success":true,"data":{"id":1,"items":[]}}`))
	})
	for action := range pipedriveOperations {
		input := map[string]any{}
		if op := pipedriveOperations[action]; op.idField != "" {
			input[op.idField] = 1
		}
		if pipedriveOperations[action].search {
			input["term"] = "acme"
		}
		if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: action, Credentials: pipedriveTestCredentials, Input: input,
		}); err != nil {
			t.Errorf("%s: %v", action, err)
		}
	}
}

func TestPipedriveErrors(t *testing.T) {
	t.Parallel()
	executor := newPipedriveTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"bad pipedrive-secret"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "pipedrive.list_persons", Credentials: pipedriveTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "pipedrive-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "pipedrive.list_persons"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "pipedrive.get_person", Credentials: pipedriveTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "pipedrive.unknown", Credentials: pipedriveTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
