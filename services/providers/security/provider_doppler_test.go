package security

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const dopplerCredentials = `{"apiKey":"dp.pt-secret"}`

func newDopplerTestExecutor(t *testing.T, handler http.HandlerFunc) *DopplerExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &DopplerExecutor{Client: server.Client(), BaseURL: server.URL}
}

func TestDopplerActions(t *testing.T) {
	t.Parallel()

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
			name: "get auth me", action: "doppler.get_auth_me",
			method: http.MethodGet, path: "/v3/me",
			payload: `{"token":{"name":"bot"}}`,
			check: func(t *testing.T, out map[string]any) {
				if token := out["token"].(map[string]any); token["name"] != "bot" {
					t.Fatalf("token = %#v", token)
				}
			},
		},
		{
			name: "list projects", action: "doppler.list_projects", input: map[string]any{"page": 1, "perPage": 20},
			method: http.MethodGet, path: "/v3/projects", query: "page=1&per_page=20",
			payload: `{"projects":[{"slug":"app","name":"App"}]}`,
			check: func(t *testing.T, out map[string]any) {
				if len(out["projects"].([]any)) != 1 {
					t.Fatalf("projects = %#v", out["projects"])
				}
			},
		},
		{
			name: "get project", action: "doppler.get_project", input: map[string]any{"project": "my/app"},
			method: http.MethodGet, path: "/v3/projects/my%2Fapp",
			payload: `{"project":{"slug":"my/app"}}`,
			check: func(t *testing.T, out map[string]any) {
				if out["project"].(map[string]any)["slug"] != "my/app" {
					t.Fatalf("project = %#v", out["project"])
				}
			},
		},
		{
			name: "create project", action: "doppler.create_project", input: map[string]any{"name": "App", "description": "Demo"},
			method: http.MethodPost, path: "/v3/projects", body: `{"description":"Demo","name":"App"}`,
			payload: `{"project":{"slug":"app"}}`,
			check: func(t *testing.T, out map[string]any) {
				if out["project"].(map[string]any)["slug"] != "app" {
					t.Fatalf("project = %#v", out["project"])
				}
			},
		},
		{
			name: "get secret", action: "doppler.get_secret",
			input:  map[string]any{"project": "app", "config": "dev", "name": "API_TOKEN"},
			method: http.MethodGet, path: "/v3/configs/config/secret", query: "config=dev&name=API_TOKEN&project=app",
			payload: `{"secret":{"name":"API_TOKEN","value":"v"}}`,
			check: func(t *testing.T, out map[string]any) {
				if out["secret"].(map[string]any)["value"] != "v" {
					t.Fatalf("secret = %#v", out["secret"])
				}
			},
		},
		{
			name: "delete service token", action: "doppler.delete_service_token",
			input:  map[string]any{"project": "app", "config": "dev", "slug": "t1"},
			method: http.MethodDelete, path: "/v3/configs/config/tokens/token",
			body:    `{"config":"dev","project":"app","slug":"t1"}`,
			payload: `{"success":true}`,
			check: func(t *testing.T, out map[string]any) {
				if out["success"] != true {
					t.Fatalf("out = %#v", out)
				}
			},
		},
		{
			name: "change request path", action: "doppler.get_change_request",
			input:  map[string]any{"changeRequestId": "cr/1"},
			method: http.MethodGet, path: "/v3/workplace/change_requests/change_request/cr%2F1",
			payload: `{"changeRequest":{"id":"cr/1"}}`,
			check: func(t *testing.T, out map[string]any) {
				if out["changeRequest"].(map[string]any)["id"] != "cr/1" {
					t.Fatalf("changeRequest = %#v", out["changeRequest"])
				}
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			executor := newDopplerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.EscapedPath() != tc.path || r.URL.RawQuery != tc.query {
					t.Errorf("request = %s %s?%s, want %s %s?%s", r.Method, r.URL.EscapedPath(), r.URL.RawQuery, tc.method, tc.path, tc.query)
				}
				if r.Header.Get("Authorization") != "Bearer dp.pt-secret" {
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
				ActionID: tc.action, Credentials: dopplerCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			tc.check(t, out.(map[string]any))
		})
	}
}

func TestDopplerActionCount(t *testing.T) {
	t.Parallel()

	if len(DopplerOperations()) != 44 {
		t.Fatalf("operations = %d, want 44", len(DopplerOperations()))
	}
}

func TestDopplerValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newDopplerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v3/projects" && r.Method == http.MethodGet {
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"message":"slow dp.pt-secret"}`))
			return
		}
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"bad dp.pt-secret"}`))
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"doppler.get_project", nil},
		{"doppler.get_secret", map[string]any{"project": "app", "config": "dev"}},
		{"doppler.create_change_request", nil},
		{"doppler.update_change_request_unit_status", map[string]any{"changeRequestId": "cr1"}},
		{"doppler.delete_service_token", map[string]any{"project": "app", "config": "dev"}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: dopplerCredentials, Input: tc.input,
		})
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}

	for _, credentials := range []string{"", "not json", `{"apiKey":""}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "doppler.get_auth_me", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "doppler.list_projects", Credentials: dopplerCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
	if strings.Contains(err.Error(), "dp.pt-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "doppler.get_auth_me", Credentials: dopplerCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "dp.pt-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "doppler.unknown"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
