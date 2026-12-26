package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const superviselyTestCredentials = `{"apiKey":"sely-secret"}`

func newSuperviselyTestExecutor(t *testing.T, handler http.HandlerFunc) *superviselyExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSuperviselyExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestSuperviselyActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action   string
		input    map[string]any
		wantPath string
		wantBody map[string]any
		isList   bool
		wantKey  string
	}{
		{action: "supervisely.get_current_user", wantPath: "/users.me", wantKey: "user"},
		{action: "supervisely.list_teams", input: map[string]any{"page": 1}, wantPath: "/teams.list", wantBody: map[string]any{"page": float64(1)}, isList: true},
		{action: "supervisely.list_workspaces", input: map[string]any{"teamId": 5}, wantPath: "/workspaces.list", wantBody: map[string]any{"teamId": float64(5)}, isList: true},
		{action: "supervisely.list_projects", input: map[string]any{"workspaceId": 7}, wantPath: "/projects.list", wantBody: map[string]any{"workspaceId": float64(7)}, isList: true},
		{action: "supervisely.get_project", input: map[string]any{"id": 9}, wantPath: "/projects.info", wantBody: map[string]any{"id": float64(9)}, wantKey: "project"},
		{action: "supervisely.list_datasets", input: map[string]any{"projectId": 11}, wantPath: "/datasets.list", wantBody: map[string]any{"projectId": float64(11)}, isList: true},
		{action: "supervisely.get_dataset", input: map[string]any{"id": 13}, wantPath: "/datasets.info", wantBody: map[string]any{"id": float64(13)}, wantKey: "dataset"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newSuperviselyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want POST %s", r.Method, r.URL.Path, tc.wantPath)
				}
				if got := r.Header.Get("x-api-key"); got != "sely-secret" {
					t.Errorf("x-api-key = %q", got)
				}
				var body map[string]any
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Errorf("decode body: %v", err)
				}
				for key, want := range tc.wantBody {
					if body[key] != want {
						t.Errorf("body[%s] = %v, want %v", key, body[key], want)
					}
				}
				if tc.isList {
					_, _ = w.Write([]byte(`{"total":1,"perPage":10,"pagesCount":1,"entities":[{"id":1}]}`))
					return
				}
				_, _ = w.Write([]byte(`{"id":1,"name":"Object"}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: superviselyTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			record, ok := out.(map[string]any)
			if !ok {
				t.Fatalf("output = %T, want object", out)
			}
			if tc.isList {
				if items, ok := record["items"].([]any); !ok || len(items) != 1 {
					t.Fatalf("items = %v", record["items"])
				}
			} else if obj, ok := record[tc.wantKey].(map[string]any); !ok || obj["id"] == nil {
				t.Fatalf("output[%s] = %v", tc.wantKey, record[tc.wantKey])
			}
		})
	}
}

func TestSuperviselyValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newSuperviselyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"sely-secret rejected"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "supervisely.get_current_user", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "supervisely.get_current_user", Credentials: superviselyTestCredentials})
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "sely-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "supervisely.unknown", Credentials: superviselyTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newSuperviselyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "supervisely.get_current_user", Credentials: superviselyTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
