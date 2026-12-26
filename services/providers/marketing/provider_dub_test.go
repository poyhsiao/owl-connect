package marketing

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const dubCredentials = `{"apiKey":"dub-secret"}`

func newDubTestExecutor(t *testing.T, handler http.HandlerFunc) *DubExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &DubExecutor{Client: server.Client(), BaseURL: server.URL}
}

func TestDubActions(t *testing.T) {
	t.Parallel()

	linkJSON := `{"id":"l1","domain":"dub.sh","key":"abc","url":"https://example.com","shortLink":"https://dub.sh/abc","clicks":3}`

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
			name: "create link", action: "dub.create_link",
			input:  map[string]any{"url": "https://example.com", "domain": "dub.sh", "key": "abc"},
			method: http.MethodPost, path: "/links", body: `{"domain":"dub.sh","key":"abc","url":"https://example.com"}`,
			payload: linkJSON,
			check: func(t *testing.T, out map[string]any) {
				if out["link"].(map[string]any)["shortLink"] != "https://dub.sh/abc" {
					t.Fatalf("link = %#v", out["link"])
				}
			},
		},
		{
			name: "list links", action: "dub.list_links",
			input:  map[string]any{"domain": "dub.sh", "tagIds": []any{"t1", "t2"}, "pageSize": 10},
			method: http.MethodGet, path: "/links", query: "domain=dub.sh&pageSize=10&tagIds=t1%2Ct2",
			payload: `[` + linkJSON + `]`,
			check: func(t *testing.T, out map[string]any) {
				if len(out["links"].([]any)) != 1 {
					t.Fatalf("links = %#v", out["links"])
				}
			},
		},
		{
			name: "retrieve link", action: "dub.retrieve_link", input: map[string]any{"linkId": "l/1"},
			method: http.MethodGet, path: "/links/info", query: "linkId=l%2F1", payload: linkJSON,
			check: func(t *testing.T, out map[string]any) {
				if out["link"].(map[string]any)["id"] != "l1" {
					t.Fatalf("link = %#v", out["link"])
				}
			},
		},
		{
			name: "update link", action: "dub.update_link", input: map[string]any{"linkId": "l/1", "url": "https://new.example.com"},
			method: http.MethodPatch, path: "/links/l%2F1", body: `{"url":"https://new.example.com"}`, payload: linkJSON,
			check: func(t *testing.T, out map[string]any) {
				if out["link"].(map[string]any)["id"] != "l1" {
					t.Fatalf("link = %#v", out["link"])
				}
			},
		},
		{
			name: "delete link", action: "dub.delete_link", input: map[string]any{"linkId": "l/1"},
			method: http.MethodDelete, path: "/links/l%2F1", payload: `{"success":true}`,
			check: func(t *testing.T, out map[string]any) {
				if out["deleted"] != true {
					t.Fatalf("out = %#v", out)
				}
			},
		},
		{
			name: "count links", action: "dub.count_links", input: map[string]any{"domain": "dub.sh"},
			method: http.MethodGet, path: "/links/count", query: "domain=dub.sh",
			payload: `{"count":42}`,
			check: func(t *testing.T, out map[string]any) {
				if out["count"] != float64(42) {
					t.Fatalf("out = %#v", out)
				}
			},
		},
		{
			name: "list tags", action: "dub.list_tags", input: map[string]any{"pageSize": 5},
			method: http.MethodGet, path: "/tags", query: "pageSize=5",
			payload: `[{"id":"t1","name":"Promo","color":"blue"}]`,
			check: func(t *testing.T, out map[string]any) {
				if out["tags"].([]any)[0].(map[string]any)["name"] != "Promo" {
					t.Fatalf("tags = %#v", out["tags"])
				}
			},
		},
		{
			name: "create tag", action: "dub.create_tag", input: map[string]any{"name": "Promo"},
			method: http.MethodPost, path: "/tags", body: `{"name":"Promo"}`, payload: `{"id":"t1","name":"Promo"}`,
			check: func(t *testing.T, out map[string]any) {
				if out["tag"].(map[string]any)["id"] != "t1" {
					t.Fatalf("tag = %#v", out["tag"])
				}
			},
		},
		{
			name: "update tag", action: "dub.update_tag", input: map[string]any{"id": "t1", "name": "New"},
			method: http.MethodPatch, path: "/tags/t1", body: `{"name":"New"}`, payload: `{"id":"t1","name":"New"}`,
			check: func(t *testing.T, out map[string]any) {
				if out["tag"].(map[string]any)["name"] != "New" {
					t.Fatalf("tag = %#v", out["tag"])
				}
			},
		},
		{
			name: "delete tag", action: "dub.delete_tag", input: map[string]any{"id": "t1"},
			method: http.MethodDelete, path: "/tags/t1", payload: `{"success":true}`,
			check: func(t *testing.T, out map[string]any) {
				if out["deleted"] != true {
					t.Fatalf("out = %#v", out)
				}
			},
		},
		{
			name: "list folders", action: "dub.list_folders", input: map[string]any{"page": 1},
			method: http.MethodGet, path: "/folders", query: "page=1",
			payload: `[{"id":"f1","name":"Docs","accessLevel":"workspace"}]`,
			check: func(t *testing.T, out map[string]any) {
				if out["folders"].([]any)[0].(map[string]any)["name"] != "Docs" {
					t.Fatalf("folders = %#v", out["folders"])
				}
			},
		},
		{
			name: "create folder", action: "dub.create_folder", input: map[string]any{"name": "Docs"},
			method: http.MethodPost, path: "/folders", body: `{"name":"Docs"}`, payload: `{"id":"f1","name":"Docs"}`,
			check: func(t *testing.T, out map[string]any) {
				if out["folder"].(map[string]any)["id"] != "f1" {
					t.Fatalf("folder = %#v", out["folder"])
				}
			},
		},
		{
			name: "update folder", action: "dub.update_folder", input: map[string]any{"id": "f1", "name": "Guides"},
			method: http.MethodPatch, path: "/folders/f1", body: `{"name":"Guides"}`, payload: `{"id":"f1","name":"Guides"}`,
			check: func(t *testing.T, out map[string]any) {
				if out["folder"].(map[string]any)["name"] != "Guides" {
					t.Fatalf("folder = %#v", out["folder"])
				}
			},
		},
		{
			name: "delete folder", action: "dub.delete_folder", input: map[string]any{"id": "f1"},
			method: http.MethodDelete, path: "/folders/f1", payload: `{"success":true}`,
			check: func(t *testing.T, out map[string]any) {
				if out["deleted"] != true {
					t.Fatalf("out = %#v", out)
				}
			},
		},
		{
			name: "retrieve analytics", action: "dub.retrieve_analytics", input: map[string]any{"event": "clicks", "interval": "7d"},
			method: http.MethodGet, path: "/analytics", query: "event=clicks&interval=7d",
			payload: `[{"clicks":10}]`,
			check: func(t *testing.T, out map[string]any) {
				if len(out["data"].([]any)) != 1 {
					t.Fatalf("data = %#v", out["data"])
				}
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			executor := newDubTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.EscapedPath() != tc.path || r.URL.RawQuery != tc.query {
					t.Errorf("request = %s %s?%s, want %s %s?%s", r.Method, r.URL.EscapedPath(), r.URL.RawQuery, tc.method, tc.path, tc.query)
				}
				if r.Header.Get("Authorization") != "Bearer dub-secret" {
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
				ActionID: tc.action, Credentials: dubCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			tc.check(t, out.(map[string]any))
		})
	}
}

func TestDubValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newDubTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow dub-secret"}`))
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"dub.create_link", nil},
		{"dub.retrieve_link", nil},
		{"dub.retrieve_link", map[string]any{"domain": "dub.sh"}},
		{"dub.update_link", map[string]any{"linkId": "l1"}},
		{"dub.delete_link", nil},
		{"dub.create_tag", nil},
		{"dub.update_folder", map[string]any{"id": "f1"}},
		{"dub.delete_folder", nil},
		{"dub.delete_tag", nil},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: dubCredentials, Input: tc.input,
		})
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}

	for _, credentials := range []string{"", "not json", `{"apiKey":""}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "dub.count_links", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "dub.count_links", Credentials: dubCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
	if strings.Contains(err.Error(), "dub-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	errorServer := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"message":"bad dub-secret"}}`))
	})
	errorExecutor := &DubExecutor{Client: errorServer.Client(), BaseURL: errorServer.URL}
	_, err = errorExecutor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "dub.count_links", Credentials: dubCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "dub-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "dub.unknown"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
