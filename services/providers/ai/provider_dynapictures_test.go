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

const dynapicturesCredentials = `{"apiKey":"dynapic-secret"}`

func newDynapicturesTestExecutor(t *testing.T, handler http.HandlerFunc) *DynapicturesExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &DynapicturesExecutor{Client: server.Client(), BaseURL: server.URL}
}

func TestDynapicturesActions(t *testing.T) {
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
			name: "list templates", action: "dynapictures.list_templates",
			method: http.MethodGet, path: "/templates",
			payload: `[{"id":"t1","name":"Card","thumbnail":"https://img","dateCreated":"2026-01-01","dateUpdated":"2026-01-02","layers":[]}]`,
			check: func(t *testing.T, out map[string]any) {
				if len(out["templates"].([]any)) != 1 {
					t.Fatalf("templates = %#v", out["templates"])
				}
			},
		},
		{
			name: "get template", action: "dynapictures.get_template", input: map[string]any{"templateId": "t/1"},
			method: http.MethodGet, path: "/templates/t%2F1",
			payload: `{"id":"t/1","name":"Card","thumbnail":"https://img","dateCreated":"2026-01-01","dateUpdated":"2026-01-02","layers":[]}`,
			check: func(t *testing.T, out map[string]any) {
				if out["template"].(map[string]any)["name"] != "Card" {
					t.Fatalf("template = %#v", out["template"])
				}
			},
		},
		{
			name: "generate images", action: "dynapictures.generate_images",
			input:  map[string]any{"templateId": "t1", "format": "png", "params": []any{map[string]any{"name": "title", "value": "Hi"}}},
			method: http.MethodPost, path: "/designs/t1",
			body:    `{"format":"png","params":[{"name":"title","value":"Hi"}]}`,
			payload: `{"templateId":"t1","pages":[{"id":"i1","imageUrl":"https://img/1.png","thumbnailUrl":"https://img/1t.png","width":100,"height":200}]}`,
			check: func(t *testing.T, out map[string]any) {
				images := out["images"].([]any)
				if len(images) != 1 || images[0].(map[string]any)["imageUrl"] != "https://img/1.png" {
					t.Fatalf("images = %#v", images)
				}
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			executor := newDynapicturesTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.EscapedPath() != tc.path {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.EscapedPath(), tc.method, tc.path)
				}
				if r.Header.Get("Authorization") != "Bearer dynapic-secret" {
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
				ActionID: tc.action, Credentials: dynapicturesCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			tc.check(t, out.(map[string]any))
		})
	}
}

func TestDynapicturesValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newDynapicturesTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow dynapic-secret"}`))
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"dynapictures.get_template", nil},
		{"dynapictures.generate_images", nil},
		{"dynapictures.generate_images", map[string]any{"templateId": "t1", "params": []any{}, "pages": []any{}}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: dynapicturesCredentials, Input: tc.input,
		})
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}

	for _, credentials := range []string{"", "not json", `{"apiKey":""}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "dynapictures.list_templates", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "dynapictures.list_templates", Credentials: dynapicturesCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
	if strings.Contains(err.Error(), "dynapic-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	errorServer := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"bad dynapic-secret"}`))
	})
	errorExecutor := &DynapicturesExecutor{Client: errorServer.Client(), BaseURL: errorServer.URL}
	_, err = errorExecutor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "dynapictures.list_templates", Credentials: dynapicturesCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "dynapic-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "dynapictures.unknown"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
