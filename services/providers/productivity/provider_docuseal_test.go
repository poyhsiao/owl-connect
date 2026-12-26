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

const docusealCredentials = `{"apiKey":"docuseal-secret","region":"eu"}`

func newDocusealTestExecutor(t *testing.T, handler http.HandlerFunc) *DocusealExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &DocusealExecutor{
		Client: server.Client(),
		BaseURLs: map[string]string{
			"com": server.URL + "/com", "us": server.URL + "/com", "eu": server.URL + "/eu",
		},
	}
}

func TestDocusealActions(t *testing.T) {
	t.Parallel()

	templateJSON := `{"id":7,"slug":"nda","name":"NDA","created_at":"2026-01-01","updated_at":"2026-01-02"}`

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
			name: "list templates", action: "docuseal.list_templates",
			input:  map[string]any{"q": "nda", "archived": false, "limit": 10, "after": 1, "before": 100},
			method: http.MethodGet, path: "/eu/templates",
			query:   "after=1&archived=false&before=100&limit=10&q=nda",
			payload: `{"data":[` + templateJSON + `],"pagination":{"count":1,"next":2,"prev":null}}`,
			check: func(t *testing.T, out map[string]any) {
				data := out["data"].([]any)
				if len(data) != 1 || data[0].(map[string]any)["id"] != 7 {
					t.Fatalf("data = %#v", data)
				}
				if pagination := out["pagination"].(map[string]any); pagination["count"] != 1 || pagination["next"] != 2 {
					t.Fatalf("pagination = %#v", pagination)
				}
			},
		},
		{
			name: "get template", action: "docuseal.get_template", input: map[string]any{"id": 7},
			method: http.MethodGet, path: "/eu/templates/7", payload: templateJSON,
			check: func(t *testing.T, out map[string]any) {
				if out["slug"] != "nda" || out["createdAt"] != "2026-01-01" {
					t.Fatalf("out = %#v", out)
				}
			},
		},
		{
			name: "create submission", action: "docuseal.create_submission",
			input:  map[string]any{"template_id": 7, "submitters": []any{map[string]any{"email": "a@example.com"}}},
			method: http.MethodPost, path: "/eu/submissions",
			body:    `{"template_id":7,"submitters":[{"email":"a@example.com"}]}`,
			payload: `[{"id":11,"submission_id":3,"uuid":"u1","email":"a@example.com","status":"sent"}]`,
			check: func(t *testing.T, out map[string]any) {
				submitters := out["submitters"].([]any)
				if len(submitters) != 1 || submitters[0].(map[string]any)["submissionId"] != 3 {
					t.Fatalf("submitters = %#v", submitters)
				}
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			executor := newDocusealTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.EscapedPath() != tc.path || r.URL.RawQuery != tc.query {
					t.Errorf("request = %s %s?%s, want %s %s?%s", r.Method, r.URL.EscapedPath(), r.URL.RawQuery, tc.method, tc.path, tc.query)
				}
				if r.Header.Get("X-Auth-Token") != "docuseal-secret" {
					t.Errorf("X-Auth-Token = %q", r.Header.Get("X-Auth-Token"))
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
				ActionID: tc.action, Credentials: docusealCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			tc.check(t, out.(map[string]any))
		})
	}
}

func TestDocusealValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newDocusealTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":"slow docuseal-secret"}`))
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"docuseal.get_template", nil},
		{"docuseal.get_template", map[string]any{"id": "x"}},
		{"docuseal.create_submission", map[string]any{"template_id": 7}},
		{"docuseal.create_submission", map[string]any{"submitters": []any{}}},
		{"docuseal.list_templates", map[string]any{"limit": "10"}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: docusealCredentials, Input: tc.input,
		})
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}

	for _, credentials := range []string{"", "not json", `{"apiKey":""}`, `{"apiKey":"k","region":"invalid"}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "docuseal.list_templates", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "docuseal.list_templates", Credentials: docusealCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
	if strings.Contains(err.Error(), "docuseal-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	errorServer := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"bad docuseal-secret"}`))
	})
	errorExecutor := &DocusealExecutor{Client: errorServer.Client(), BaseURLs: map[string]string{"com": errorServer.URL}}
	_, err = errorExecutor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "docuseal.list_templates", Credentials: `{"apiKey":"docuseal-secret"}`,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "docuseal-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "docuseal.unknown"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
