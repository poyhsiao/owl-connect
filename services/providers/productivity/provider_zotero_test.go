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

const zoteroTestCredentials = `{"apiKey":"test-secret"}`

func newZoteroTestExecutor(t *testing.T, handler http.HandlerFunc) *zoteroExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewZoteroExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestZoteroActions(t *testing.T) {
	t.Parallel()
	t.Run("list groups resolves user id", func(t *testing.T) {
		var paths []string
		executor := newZoteroTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			paths = append(paths, r.URL.Path)
			if got := r.Header.Get("Zotero-API-Key"); got != "test-secret" {
				t.Errorf("Zotero-API-Key = %q", got)
			}
			if got := r.Header.Get("Zotero-Api-Version"); got != "3" {
				t.Errorf("Zotero-Api-Version = %q", got)
			}
			w.Header().Set("content-type", "application/json")
			switch r.URL.Path {
			case "/keys/current":
				_, _ = w.Write([]byte(`{"userID":123,"username":"reader"}`))
			case "/users/123/groups":
				w.Header().Set("total-results", "1")
				w.Header().Set("last-modified-version", "7")
				w.Header().Set("link", `</users/123/groups?start=10>; rel="next"`)
				_, _ = w.Write([]byte(`[{"id":9,"name":"Lab"}]`))
			default:
				t.Errorf("unexpected path %s", r.URL.Path)
				w.WriteHeader(http.StatusNotFound)
			}
		})
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "zotero.list_groups", Credentials: zoteroTestCredentials,
		})
		if err != nil {
			t.Fatalf("Execute: %v", err)
		}
		result := out.(map[string]any)
		if items, ok := result["groups"].([]any); !ok || len(items) != 1 {
			t.Fatalf("groups = %v", result["groups"])
		}
		if result["totalResults"] != 1 || result["nextStart"] != 10 {
			t.Fatalf("pagination metadata = %#v", result)
		}
		if len(paths) != 2 || paths[0] != "/keys/current" || paths[1] != "/users/123/groups" {
			t.Fatalf("paths = %v", paths)
		}
	})

	t.Run("group collection listing", func(t *testing.T) {
		executor := newZoteroTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/groups/42/collections/top" {
				t.Errorf("path = %s", r.URL.Path)
			}
			if got := r.URL.Query().Get("limit"); got != "5" {
				t.Errorf("limit = %q", got)
			}
			w.Header().Set("content-type", "application/json")
			_, _ = w.Write([]byte(`[{"key":"ABCD2345","version":3}]`))
		})
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "zotero.list_collections", Credentials: zoteroTestCredentials,
			Input: map[string]any{"libraryType": "group", "libraryId": 42, "limit": 5, "topLevelOnly": true},
		})
		if err != nil {
			t.Fatalf("Execute: %v", err)
		}
		if items, ok := out.(map[string]any)["collections"].([]any); !ok || len(items) != 1 {
			t.Fatalf("collections = %#v", out)
		}
	})

	t.Run("create collection", func(t *testing.T) {
		executor := newZoteroTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost || r.URL.Path != "/users/7/collections" {
				t.Errorf("request = %s %s", r.Method, r.URL.Path)
			}
			if r.Header.Get("Zotero-Write-Token") == "" {
				t.Error("missing Zotero-Write-Token")
			}
			var body []map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body) != 1 || body[0]["name"] != "Papers" {
				t.Errorf("body = %v, err = %v", body, err)
			}
			w.Header().Set("content-type", "application/json")
			w.Header().Set("last-modified-version", "12")
			_, _ = w.Write([]byte(`{"successful":{"0":{"key":"ABCD2345","version":12}},"failed":{}}`))
		})
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "zotero.create_collection", Credentials: zoteroTestCredentials,
			Input: map[string]any{"libraryId": 7, "name": "Papers"},
		})
		if err != nil {
			t.Fatalf("Execute: %v", err)
		}
		result := out.(map[string]any)
		collection, ok := result["collection"].(map[string]any)
		if !ok || collection["key"] != "ABCD2345" || result["libraryVersion"] != 12 {
			t.Fatalf("result = %#v", result)
		}
	})

	t.Run("update item", func(t *testing.T) {
		executor := newZoteroTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPatch || r.URL.Path != "/users/7/items/ABCD2345" {
				t.Errorf("request = %s %s", r.Method, r.URL.Path)
			}
			if got := r.Header.Get("If-Unmodified-Since-Version"); got != "4" {
				t.Errorf("If-Unmodified-Since-Version = %q", got)
			}
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body["title"] != "New" {
				t.Errorf("body = %v, err = %v", body, err)
			}
			w.Header().Set("last-modified-version", "5")
			w.WriteHeader(http.StatusNoContent)
		})
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "zotero.update_item", Credentials: zoteroTestCredentials,
			Input: map[string]any{"libraryId": 7, "itemKey": "ABCD2345", "version": 4, "changes": map[string]any{"title": "New"}},
		})
		if err != nil {
			t.Fatalf("Execute: %v", err)
		}
		result := out.(map[string]any)
		if result["itemKey"] != "ABCD2345" || result["updated"] != true || result["libraryVersion"] != 5 {
			t.Fatalf("result = %#v", result)
		}
	})

	t.Run("delete item", func(t *testing.T) {
		executor := newZoteroTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodDelete || r.URL.Path != "/users/7/items/ABCD2345" {
				t.Errorf("request = %s %s", r.Method, r.URL.Path)
			}
			if got := r.Header.Get("If-Unmodified-Since-Version"); got != "4" {
				t.Errorf("If-Unmodified-Since-Version = %q", got)
			}
			w.WriteHeader(http.StatusNoContent)
		})
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "zotero.delete_item", Credentials: zoteroTestCredentials,
			Input: map[string]any{"libraryId": 7, "itemKey": "ABCD2345", "version": 4},
		})
		if err != nil {
			t.Fatalf("Execute: %v", err)
		}
		if result := out.(map[string]any); result["deleted"] != true {
			t.Fatalf("result = %#v", result)
		}
	})
}

func TestZoteroValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newZoteroTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`[]`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "zotero.list_groups", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "zotero.list_collections", Credentials: zoteroTestCredentials, Input: map[string]any{"libraryType": "group"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "zotero.get_item", Credentials: zoteroTestCredentials, Input: map[string]any{"itemKey": "INVALID"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "zotero.delete_item", Credentials: zoteroTestCredentials, Input: map[string]any{"itemKey": "ABCD2345"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "zotero.update_item", Credentials: zoteroTestCredentials, Input: map[string]any{"itemKey": "ABCD2345", "version": 1, "changes": map[string]any{}}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "zotero.unknown", Credentials: zoteroTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newZoteroTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"test-secret rate limited"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "zotero.list_groups", Credentials: zoteroTestCredentials})
	if err == nil || strings.Contains(err.Error(), "test-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("error = %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)

	notFound := newZoteroTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"message":"collection not found"}`))
	})
	_, err = notFound.Execute(context.Background(), contract.ExecuteRequest{ActionID: "zotero.list_groups", Credentials: zoteroTestCredentials, Input: map[string]any{"libraryId": 7}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	upstream := newZoteroTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"message":"upstream failed"}`))
	})
	_, err = upstream.Execute(context.Background(), contract.ExecuteRequest{ActionID: "zotero.list_groups", Credentials: zoteroTestCredentials, Input: map[string]any{"libraryId": 7}})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}
