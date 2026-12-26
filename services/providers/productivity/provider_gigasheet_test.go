package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func gigasheetTestExecutor(t *testing.T, handler http.HandlerFunc) *gigasheetExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewGigasheetExecutor()
	executor.baseURL = server.URL
	return executor
}

func TestGigasheetActions(t *testing.T) {
	t.Parallel()
	credentials := `{"apiKey":"gigasheet-secret"}`

	t.Run("list home files and exports", func(t *testing.T) {
		t.Parallel()
		var gotPaths []string
		executor := gigasheetTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			gotPaths = append(gotPaths, r.URL.Path)
			if r.Header.Get("X-GIGASHEET-TOKEN") != "gigasheet-secret" {
				t.Errorf("token = %q", r.Header.Get("X-GIGASHEET-TOKEN"))
			}
			_, _ = w.Write([]byte(`[{"handle":"h1","name":"Sales"}]`))
		})
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "gigasheet.list_home_files", Credentials: credentials, Input: map[string]any{},
		})
		if err != nil {
			t.Fatalf("list_home_files: %v", err)
		}
		if len(out.(map[string]any)["entries"].([]any)) != 1 || gotPaths[0] != "/library/home" {
			t.Fatalf("out = %#v paths = %v", out, gotPaths)
		}
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "gigasheet.list_exports", Credentials: credentials,
			Input: map[string]any{"page": float64(2), "pageSize": float64(10)},
		})
		if err != nil {
			t.Fatalf("list_exports: %v", err)
		}
		if gotPaths[1] != "/library/exports" {
			t.Fatalf("paths = %v", gotPaths)
		}
	})

	t.Run("search library, path, dataset, space, credits", func(t *testing.T) {
		t.Parallel()
		seen := map[string]string{}
		executor := gigasheetTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			seen[r.URL.EscapedPath()] = r.Method
			switch r.URL.Path {
			case "/user/space-used":
				_, _ = w.Write([]byte(`1024`))
			case "/user/enrichment-credits":
				_, _ = w.Write([]byte(`{"credits":50}`))
			case "/dataset/h1":
				_, _ = w.Write([]byte(`{"name":"Sales"}`))
			default:
				_, _ = w.Write([]byte(`[{"handle":"h1"}]`))
			}
		})
		for _, tc := range []struct {
			action, path string
			input        map[string]any
		}{
			{"gigasheet.search_library", "/library/search", map[string]any{"searchTerm": "Sales"}},
			{"gigasheet.get_library_path", "/library/path/a%2Fb", map[string]any{"handle": "a/b"}},
			{"gigasheet.describe_dataset", "/dataset/h1", map[string]any{"handle": "h1"}},
			{"gigasheet.get_space_used", "/user/space-used", map[string]any{}},
			{"gigasheet.get_enrichment_credits", "/user/enrichment-credits", map[string]any{}},
		} {
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: credentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if seen[tc.path] == "" {
				t.Fatalf("%s did not call %s (seen %v)", tc.action, tc.path, seen)
			}
			if tc.action == "gigasheet.get_space_used" && out.(map[string]any)["space_used"] != float64(1024) {
				t.Fatalf("space = %#v", out)
			}
			if tc.action == "gigasheet.get_enrichment_credits" && out.(map[string]any)["credits"].(map[string]any)["credits"] != float64(50) {
				t.Fatalf("credits = %#v", out)
			}
		}
	})
}

func TestGigasheetErrors(t *testing.T) {
	t.Parallel()
	credentials := `{"apiKey":"gigasheet-secret"}`

	t.Run("input validation", func(t *testing.T) {
		t.Parallel()
		executor := NewGigasheetExecutor()
		for _, tc := range []struct {
			action string
			input  map[string]any
		}{
			{"gigasheet.get_library_path", map[string]any{}},
			{"gigasheet.describe_dataset", map[string]any{"handle": "  "}},
			{"gigasheet.list_exports", map[string]any{"page": -1}},
			{"gigasheet.list_exports", map[string]any{"pageSize": 0}},
			{"gigasheet.unknown", map[string]any{}},
		} {
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: tc.action, Credentials: credentials, Input: tc.input})
			if tc.action == "gigasheet.unknown" {
				providertest.AssertRuntimeCode(t, err, "action_not_found")
			} else {
				providertest.AssertRuntimeCode(t, err, "invalid_input")
			}
		}
	})

	t.Run("credential errors", func(t *testing.T) {
		t.Parallel()
		executor := NewGigasheetExecutor()
		for _, cred := range []string{"", "not-json", `{"apiKey":""}`} {
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "gigasheet.list_home_files", Credentials: cred, Input: map[string]any{},
			})
			providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
		}
	})

	t.Run("upstream errors and secret redaction", func(t *testing.T) {
		t.Parallel()
		executor := gigasheetTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"message":"slow down gigasheet-secret"}`))
		})
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "gigasheet.list_home_files", Credentials: credentials, Input: map[string]any{},
		})
		if err == nil || strings.Contains(err.Error(), "gigasheet-secret") {
			t.Fatalf("expected redacted error, got %v", err)
		}
		providertest.AssertRuntimeCode(t, err, "rate_limited")

		upstream := gigasheetTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"message":"bad key"}`))
		})
		_, err = upstream.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "gigasheet.list_home_files", Credentials: credentials, Input: map[string]any{},
		})
		providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	})
}
