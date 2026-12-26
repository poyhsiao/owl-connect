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

const raindropTestCredentials = `{"apiKey":"raindrop-secret"}`

func newRaindropTestExecutor(t *testing.T, handler http.HandlerFunc) *raindropExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewRaindropExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestRaindropActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		method string
		path   string
		body   string
	}{
		{"raindrop.get_user", nil, http.MethodGet, "/user", ""},
		{"raindrop.list_collections", map[string]any{"includeChildren": true}, http.MethodGet, "/collections", ""},
		{"raindrop.get_collection", map[string]any{"collectionId": 42}, http.MethodGet, "/collection/42", ""},
		{"raindrop.create_collection", map[string]any{"title": "Work"}, http.MethodPost, "/collection", `"title":"Work"`},
		{"raindrop.update_collection", map[string]any{"collectionId": 42, "title": "New"}, http.MethodPut, "/collection/42", `"title":"New"`},
		{"raindrop.delete_collection", map[string]any{"collectionId": 42}, http.MethodDelete, "/collection/42", ""},
		{"raindrop.list_raindrops", map[string]any{"search": "go", "perPage": 10}, http.MethodGet, "/raindrops/0", ""},
		{"raindrop.get_raindrop", map[string]any{"raindropId": 7}, http.MethodGet, "/raindrop/7", ""},
		{"raindrop.create_raindrop", map[string]any{"link": "https://example.com", "tags": []any{"go"}}, http.MethodPost, "/raindrop", `"link":"https://example.com"`},
		{"raindrop.update_raindrop", map[string]any{"raindropId": 7, "title": "T"}, http.MethodPut, "/raindrop/7", `"title":"T"`},
		{"raindrop.delete_raindrop", map[string]any{"raindropId": 7}, http.MethodDelete, "/raindrop/7", ""},
		{"raindrop.list_tags", map[string]any{"collectionId": 42}, http.MethodGet, "/tags/42", ""},
	}

	for _, tc := range cases {
		executor := newRaindropTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			wantPath := tc.path
			if tc.action == "raindrop.list_collections" && r.URL.Path == "/collections/childrens" {
				wantPath = "/collections/childrens"
			}
			if r.Method != tc.method || r.URL.Path != wantPath {
				t.Errorf("%s: got %s %s, want %s %s", tc.action, r.Method, r.URL.Path, tc.method, wantPath)
			}
			if r.Header.Get("Authorization") != "Bearer raindrop-secret" {
				t.Errorf("%s: missing bearer auth", tc.action)
			}
			if tc.body != "" || tc.action == "raindrop.list_raindrops" {
				var raw map[string]any
				_ = json.NewDecoder(r.Body).Decode(&raw)
				encoded, _ := json.Marshal(raw)
				if !strings.Contains(string(encoded), tc.body) && tc.body != "" {
					t.Errorf("%s: body %s missing %s", tc.action, encoded, tc.body)
				}
			}
			if tc.action == "raindrop.list_raindrops" && r.URL.Query().Get("perpage") != "10" {
				t.Errorf("perpage = %q", r.URL.Query().Get("perpage"))
			}
			w.Header().Set("content-type", "application/json")
			_, _ = w.Write([]byte(`{"result":true,"items":[{"_id":1}]}`))
		})
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: raindropTestCredentials, Input: tc.input,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		record, ok := out.(map[string]any)
		if !ok || record["result"] != true {
			t.Fatalf("%s: unexpected output %#v", tc.action, out)
		}
		if tc.action == "raindrop.list_collections" {
			items, _ := record["items"].([]any)
			if len(items) != 2 {
				t.Fatalf("list_collections merged items = %d, want 2", len(items))
			}
		}
	}
}

func TestRaindropValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newRaindropTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/user" && r.Header.Get("Authorization") == "Bearer raindrop-secret" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"errorMessage":"bad raindrop-secret"}`))
			return
		}
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"errorMessage":"slow down"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "raindrop.get_user", Credentials: `invalid`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "raindrop.get_collection", Credentials: raindropTestCredentials, Input: map[string]any{"collectionId": "abc"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "raindrop.create_raindrop", Credentials: raindropTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "raindrop.get_user", Credentials: raindropTestCredentials})
	if err == nil || strings.Contains(err.Error(), "raindrop-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("expected redacted upstream error, got %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "raindrop.unknown", Credentials: raindropTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
