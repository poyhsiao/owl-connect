package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func gemTestExecutor(t *testing.T, handler http.HandlerFunc) *gemExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewGemExecutor()
	executor.baseURL = server.URL
	return executor
}

func TestGemActions(t *testing.T) {
	t.Parallel()
	credentials := `{"apiKey":"gem-secret"}`

	t.Run("list candidates with pagination header", func(t *testing.T) {
		t.Parallel()
		var gotPath, gotKey, gotQuery string
		executor := gemTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			gotPath, gotKey, gotQuery = r.URL.Path, r.Header.Get("x-api-key"), r.URL.RawQuery
			w.Header().Set("X-Pagination", `{"total":1,"page":1}`)
			_, _ = w.Write([]byte(`[{"id":"c1","name":"Alice"}]`))
		})
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "gem.list_candidates", Credentials: credentials,
			Input: map[string]any{"email": "alice@example.com", "page": float64(1), "page_size": float64(10)},
		})
		if err != nil {
			t.Fatalf("list_candidates: %v", err)
		}
		if gotPath != "/v0/candidates" || gotKey != "gem-secret" || !strings.Contains(gotQuery, "email=alice%40example.com") {
			t.Fatalf("upstream = %s ?%s key=%q", gotPath, gotQuery, gotKey)
		}
		result := out.(map[string]any)
		candidates := result["candidates"].([]any)
		if len(candidates) != 1 || result["pagination"].(map[string]any)["total"] != float64(1) {
			t.Fatalf("result = %#v", result)
		}
	})

	t.Run("get candidate escapes path", func(t *testing.T) {
		t.Parallel()
		var gotPath string
		executor := gemTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			gotPath = r.URL.EscapedPath()
			_, _ = w.Write([]byte(`{"id":"a/b"}`))
		})
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "gem.get_candidate", Credentials: credentials, Input: map[string]any{"candidate_id": "a/b"},
		})
		if err != nil {
			t.Fatalf("get_candidate: %v", err)
		}
		if gotPath != "/v0/candidates/a%2Fb" {
			t.Fatalf("path = %q", gotPath)
		}
		if out.(map[string]any)["candidate"].(map[string]any)["id"] != "a/b" {
			t.Fatalf("output = %#v", out)
		}
	})

	t.Run("lists and object actions", func(t *testing.T) {
		t.Parallel()
		seen := map[string]bool{}
		executor := gemTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			seen[r.URL.Path] = true
			if strings.Contains(r.URL.Path, "/projects/") && !strings.HasSuffix(r.URL.Path, "/candidates") {
				_, _ = w.Write([]byte(`{"id":"pr1"}`))
				return
			}
			if strings.Contains(r.URL.Path, "/sequences/") {
				_, _ = w.Write([]byte(`{"id":"s1"}`))
				return
			}
			_, _ = w.Write([]byte(`[]`))
		})
		for action, wantPath := range map[string]string{
			"gem.list_users":              "/v0/users",
			"gem.list_projects":           "/v0/projects",
			"gem.get_project":             "/v0/projects/pr1",
			"gem.list_project_candidates": "/v0/projects/pr1/candidates",
			"gem.list_sequences":          "/v0/sequences",
			"gem.get_sequence":            "/v0/sequences/s1",
			"gem.list_custom_fields":      "/v0/custom_fields",
		} {
			input := map[string]any{}
			if strings.Contains(action, "project") {
				input["project_id"] = "pr1"
			}
			if action == "gem.get_sequence" {
				input["sequence_id"] = "s1"
			}
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: action, Credentials: credentials, Input: input,
			})
			if err != nil {
				t.Fatalf("%s: %v", action, err)
			}
			if !seen[wantPath] {
				t.Fatalf("%s did not call %s", action, wantPath)
			}
		}
	})
}

func TestGemErrors(t *testing.T) {
	t.Parallel()
	credentials := `{"apiKey":"gem-secret"}`

	t.Run("input validation", func(t *testing.T) {
		t.Parallel()
		executor := NewGemExecutor()
		for _, tc := range []struct {
			action string
			input  map[string]any
		}{
			{"gem.get_candidate", map[string]any{}},
			{"gem.get_project", map[string]any{}},
			{"gem.list_project_candidates", map[string]any{}},
			{"gem.get_sequence", map[string]any{}},
			{"gem.list_candidates", map[string]any{"page": "one"}},
			{"gem.unknown", map[string]any{}},
		} {
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: tc.action, Credentials: credentials, Input: tc.input})
			if tc.action == "gem.unknown" {
				providertest.AssertRuntimeCode(t, err, "action_not_found")
			} else {
				providertest.AssertRuntimeCode(t, err, "invalid_input")
			}
		}
	})

	t.Run("credential errors", func(t *testing.T) {
		t.Parallel()
		executor := NewGemExecutor()
		for _, cred := range []string{"", "not-json", `{"apiKey":""}`} {
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "gem.list_users", Credentials: cred, Input: map[string]any{},
			})
			providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
		}
	})

	t.Run("upstream errors and secret redaction", func(t *testing.T) {
		t.Parallel()
		executor := gemTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"message":"slow down gem-secret"}`))
		})
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "gem.list_users", Credentials: credentials, Input: map[string]any{},
		})
		if err == nil || strings.Contains(err.Error(), "gem-secret") {
			t.Fatalf("expected redacted error, got %v", err)
		}
		providertest.AssertRuntimeCode(t, err, "rate_limited")

		upstream := gemTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"message":"bad key"}`))
		})
		_, err = upstream.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "gem.list_users", Credentials: credentials, Input: map[string]any{},
		})
		providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	})
}
