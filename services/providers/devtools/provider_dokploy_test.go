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

const dokployCredentials = `{"apiKey":"dokploy-secret","baseUrl":"https://dokploy.example.com"}`

func newDokployTestExecutor(t *testing.T, handler http.HandlerFunc) *DokployExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &DokployExecutor{
		Client:              server.Client(),
		AllowPrivateNetwork: true,
		BaseURL:             server.URL,
	}
}

func TestDokployActions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		action  string
		input   map[string]any
		method  string
		path    string
		body    string
		payload string
		check   func(*testing.T, map[string]any)
	}{
		{
			name: "create project", action: "dokploy.project-create",
			input:  map[string]any{"name": "App", "description": "Demo", "environment": "prod"},
			method: http.MethodPost, path: "/api/project.create",
			body: `{"name":"App","description":"Demo"}`, payload: `{"projectId":"p1"}`,
			check: func(t *testing.T, out map[string]any) {
				if out["projectId"] != "p1" {
					t.Fatalf("out = %#v", out)
				}
			},
		},
		{
			name: "get one project", action: "dokploy.project-one",
			input:  map[string]any{"projectId": "p/1"},
			method: http.MethodGet, path: "/api/project.one?projectId=p%2F1",
			payload: `{"name":"App"}`,
			check: func(t *testing.T, out map[string]any) {
				if out["name"] != "App" {
					t.Fatalf("out = %#v", out)
				}
			},
		},
		{
			name: "query escaping", action: "dokploy.application-one",
			input:  map[string]any{"applicationId": "a/1"},
			method: http.MethodGet, path: "/api/application.one?applicationId=a%2F1",
			payload: `{"name":"web"}`,
			check: func(t *testing.T, out map[string]any) {
				if out["name"] != "web" {
					t.Fatalf("out = %#v", out)
				}
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			executor := newDokployTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.RequestURI() != tc.path {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.RequestURI(), tc.method, tc.path)
				}
				if r.Header.Get("x-api-key") != "dokploy-secret" {
					t.Errorf("x-api-key = %q", r.Header.Get("x-api-key"))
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

			credentials := `{"apiKey":"dokploy-secret","baseUrl":"` + executor.BaseURL + `"}`
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: credentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			tc.check(t, out.(map[string]any))
		})
	}
}

func TestDokployActionCountAndMetadata(t *testing.T) {
	t.Parallel()

	operations := DokployOperations()
	if len(operations) != 524 {
		t.Fatalf("operations = %d, want 524", len(operations))
	}
	for _, op := range operations {
		if !strings.HasPrefix(op.ActionID, "dokploy.") {
			t.Fatalf("unexpected action id %q", op.ActionID)
		}
	}
}

func TestDokployValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newDokployTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/project.one" {
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"message":"slow dokploy-secret","password":"hidden"}`))
			return
		}
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"bad dokploy-secret"}`))
	})

	credentials := `{"apiKey":"dokploy-secret","baseUrl":"` + executor.BaseURL + `"}`

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"dokploy.application-one", nil},
		{"dokploy.docker-uploadFileToContainer", map[string]any{"containerId": "c1", "destinationPath": "/tmp"}},
		{"dokploy.project-create", map[string]any{"description": "Demo"}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: credentials, Input: tc.input,
		})
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}

	for _, cred := range []string{
		"", "not json", `{"apiKey":""}`,
		`{"apiKey":"dokploy-secret"}`,
		`{"apiKey":"dokploy-secret","baseUrl":"https://user:pass@example.com"}`,
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "dokploy.project-one", Credentials: cred,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}

	blocked := &DokployExecutor{Client: executor.Client}
	_, err := blocked.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "dokploy.project-one", Credentials: credentials, Input: map[string]any{"projectId": "p1"},
	})
	providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "dokploy.project-one", Credentials: credentials, Input: map[string]any{"projectId": "p1"},
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
	if strings.Contains(err.Error(), "dokploy-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "dokploy.project-all", Credentials: credentials, Input: map[string]any{"projectId": "p1"},
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "dokploy-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "dokploy.unknown"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
