package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const dovetailCredentials = `{"apiKey":"dovetail-secret"}`

func newDovetailTestExecutor(t *testing.T, handler http.HandlerFunc) *DovetailExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &DovetailExecutor{Client: server.Client(), BaseURL: server.URL}
}

func TestDovetailActions(t *testing.T) {
	t.Parallel()

	pageMetadata := `"page":{"total_count":1,"has_more":false,"next_cursor":null}`
	dataItem := `{"id":"d1","title":"Interview","content":"notes"}`

	tests := []struct {
		name    string
		action  string
		input   map[string]any
		method  string
		path    string
		query   string
		body    string
		payload string
		check   func(*testing.T, map[string]any)
	}{
		{
			name: "get token info", action: "dovetail.get_token_info",
			method: http.MethodGet, path: "/v1/token/info",
			payload: `{"data":{"id":"tok1","subdomain":"acme"}}`,
			check: func(t *testing.T, out map[string]any) {
				if token := out["token"].(map[string]any); token["id"] != "tok1" {
					t.Fatalf("token = %#v", token)
				}
			},
		},
		{
			name: "list projects", action: "dovetail.list_projects",
			input:  map[string]any{"startCursor": "c1", "limit": 10, "sort": "title:asc", "titleContains": "App"},
			method: http.MethodGet, path: "/v1/projects",
			query:   "filter%5Btitle%5D%5Bcontains%5D=App&page%5Blimit%5D=10&page%5Bstart_cursor%5D=c1&sort=title%3Aasc",
			payload: `{"data":[{"id":"p1","title":"App"}],` + pageMetadata + `}`,
			check: func(t *testing.T, out map[string]any) {
				if len(out["projects"].([]any)) != 1 || out["totalCount"] != 1 || out["hasMore"] != false {
					t.Fatalf("out = %#v", out)
				}
			},
		},
		{
			name: "list data", action: "dovetail.list_data",
			input:  map[string]any{"projectId": "p1", "createdAtGte": "2026-01-01", "limit": 5},
			method: http.MethodGet, path: "/v1/data",
			query:   "filter%5Bcreated_at%5D%5Bgte%5D=2026-01-01&filter%5Bproject_id%5D=p1&page%5Blimit%5D=5",
			payload: `{"data":[` + dataItem + `],` + pageMetadata + `}`,
			check: func(t *testing.T, out map[string]any) {
				if len(out["dataItems"].([]any)) != 1 {
					t.Fatalf("dataItems = %#v", out["dataItems"])
				}
			},
		},
		{
			name: "get data", action: "dovetail.get_data", input: map[string]any{"dataId": "d/1"},
			method: http.MethodGet, path: "/v1/data/d%2F1", payload: `{"data":` + dataItem + `}`,
			check: func(t *testing.T, out map[string]any) {
				if out["dataItem"].(map[string]any)["id"] != "d1" {
					t.Fatalf("dataItem = %#v", out["dataItem"])
				}
			},
		},
		{
			name: "create data", action: "dovetail.create_data",
			input:  map[string]any{"projectId": "p1", "title": "Interview", "content": "notes"},
			method: http.MethodPost, path: "/v1/data",
			body:    `{"project_id":"p1","title":"Interview","content":"notes"}`,
			payload: `{"data":` + dataItem + `}`,
			check: func(t *testing.T, out map[string]any) {
				if out["dataItem"].(map[string]any)["title"] != "Interview" {
					t.Fatalf("dataItem = %#v", out["dataItem"])
				}
			},
		},
		{
			name: "update data", action: "dovetail.update_data",
			input:  map[string]any{"dataId": "d1", "title": "Updated"},
			method: http.MethodPatch, path: "/v1/data/d1", body: `{"title":"Updated"}`,
			payload: `{"data":{"id":"d1","title":"Updated"}}`,
			check: func(t *testing.T, out map[string]any) {
				if out["dataItem"].(map[string]any)["title"] != "Updated" {
					t.Fatalf("dataItem = %#v", out["dataItem"])
				}
			},
		},
		{
			name: "export data", action: "dovetail.export_data",
			input:  map[string]any{"dataId": "d1", "format": "markdown"},
			method: http.MethodGet, path: "/v1/data/d1/export/markdown",
			payload: `{"data":{"content":"# Notes"}}`,
			check: func(t *testing.T, out map[string]any) {
				if out["exportedData"].(map[string]any)["content"] != "# Notes" {
					t.Fatalf("exportedData = %#v", out["exportedData"])
				}
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			executor := newDovetailTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.EscapedPath() != tc.path || r.URL.RawQuery != tc.query {
					t.Errorf("request = %s %s?%s, want %s %s?%s", r.Method, r.URL.EscapedPath(), r.URL.RawQuery, tc.method, tc.path, tc.query)
				}
				if r.Header.Get("Authorization") != "Bearer dovetail-secret" {
					t.Errorf("Authorization = %q", r.Header.Get("Authorization"))
				}
				if tc.body != "" {
					var got, want any
					if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
						t.Errorf("decode: %v", err)
					}
					if err := json.Unmarshal([]byte(tc.body), &want); err != nil {
						t.Fatal(err)
					}
					gotJSON, _ := json.Marshal(got)
					wantJSON, _ := json.Marshal(want)
					if string(gotJSON) != string(wantJSON) {
						t.Errorf("body = %s, want %s", gotJSON, wantJSON)
					}
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tc.payload))
			})

			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: dovetailCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			tc.check(t, out.(map[string]any))
		})
	}
}

func TestDovetailValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newDovetailTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"errors":[{"message":"slow dovetail-secret"}]}`))
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"dovetail.get_data", nil},
		{"dovetail.create_data", nil},
		{"dovetail.update_data", map[string]any{"title": "x"}},
		{"dovetail.export_data", map[string]any{"dataId": "d1"}},
		{"dovetail.list_projects", map[string]any{"limit": "10"}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: dovetailCredentials, Input: tc.input,
		})
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}

	for _, credentials := range []string{"", "not json", `{"apiKey":""}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "dovetail.get_token_info", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "dovetail.get_token_info", Credentials: dovetailCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
	if strings.Contains(err.Error(), "dovetail-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	errorServer := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"errors":[{"message":"bad dovetail-secret"}]}`))
	})
	errorExecutor := &DovetailExecutor{Client: errorServer.Client(), BaseURL: errorServer.URL}
	_, err = errorExecutor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "dovetail.get_token_info", Credentials: dovetailCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "dovetail-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "dovetail.unknown"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
