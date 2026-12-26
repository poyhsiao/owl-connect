package marketing

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const conductorTestCredentials = `{"apiKey":"conductor-secret"}`

func newConductorTestExecutor(t *testing.T, handler http.HandlerFunc) *conductorExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewConductorExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestConductorListWebsitesAndSegments(t *testing.T) {
	t.Parallel()

	var paths []string
	executor := newConductorTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		if r.Header.Get("Authorization") != "token conductor-secret" {
			t.Errorf("authorization = %q", r.Header.Get("Authorization"))
		}
		switch r.URL.Path {
		case "/v2/entities/websites":
			_, _ = io.WriteString(w, `{"data":[{"id":"w1","domain":"https://example.com"}],"data_captured_at":"2026-01-01"}`)
		case "/v2/entities/segments":
			if r.URL.Query().Get("website_id") != "w1" {
				t.Errorf("query = %v", r.URL.Query())
			}
			_, _ = io.WriteString(w, `{"data":[{"id":"s1"}],"is_data_golden":true}`)
		default:
			t.Errorf("unexpected path %q", r.URL.Path)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "conductor.list_websites", Credentials: conductorTestCredentials,
	})
	if err != nil {
		t.Fatalf("list_websites: %v", err)
	}
	payload := out.(map[string]any)
	if len(payload["data"].([]any)) != 1 || payload["data_captured_at"] != "2026-01-01" {
		t.Fatalf("payload = %#v", payload)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "conductor.list_segments", Input: map[string]any{"website_id": "w1"}, Credentials: conductorTestCredentials,
	})
	if err != nil {
		t.Fatalf("list_segments: %v", err)
	}
	if out.(map[string]any)["is_data_golden"] != true {
		t.Fatalf("payload = %#v", out)
	}
	if len(paths) != 2 {
		t.Fatalf("paths = %v", paths)
	}
}

func TestConductorDataActions(t *testing.T) {
	t.Parallel()

	var queries []url.Values
	executor := newConductorTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		queries = append(queries, r.URL.Query())
		switch r.URL.Path {
		case "/v2/data/statistics", "/v2/data/pages", "/v2/data/page", "/v2/data/affected_pages":
			_, _ = io.WriteString(w, `{"data":{}}`)
		default:
			_, _ = io.WriteString(w, `{"data":[]}`)
		}
	})

	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"conductor.get_statistics", map[string]any{"website_id": "w1", "scope": "website", "captured_at": "2026-01-01"}},
		{"conductor.list_pages", map[string]any{"website_id": "w1", "per_page": float64(10), "page": float64(1)}},
		{"conductor.get_page", map[string]any{"website_id": "w1", "url": "https://example.com/a"}},
		{"conductor.list_issues", map[string]any{"website_id": "w1", "scope": "website"}},
		{"conductor.list_affected_pages", map[string]any{"website_id": "w1", "issue": "broken"}},
	} {
		if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: conductorTestCredentials,
		}); err != nil {
			t.Fatalf("%s: %v", test.action, err)
		}
	}
	if queries[1].Get("per_page") != "10" || queries[2].Get("url") != "https://example.com/a" || queries[4].Get("issue") != "broken" {
		t.Fatalf("queries = %v", queries)
	}
}

func TestConductorValidationAndCredentials(t *testing.T) {
	t.Parallel()

	executor := newConductorTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})

	for _, test := range []struct {
		action      string
		input       map[string]any
		credentials string
		code        string
		status      int
	}{
		{"conductor.list_segments", map[string]any{}, conductorTestCredentials, "invalid_input", http.StatusUnprocessableEntity},
		{"conductor.get_statistics", map[string]any{"website_id": "w1"}, conductorTestCredentials, "invalid_input", http.StatusUnprocessableEntity},
		{"conductor.list_pages", map[string]any{"website_id": "w1", "per_page": float64(10), "page": float64(1), "page_cursor": "c1"}, conductorTestCredentials, "invalid_input", http.StatusUnprocessableEntity},
		{"conductor.get_page", map[string]any{"website_id": "w1"}, conductorTestCredentials, "invalid_input", http.StatusUnprocessableEntity},
		{"conductor.list_websites", nil, "", "connection_credential_invalid", http.StatusUnprocessableEntity},
		{"conductor.missing_action", nil, conductorTestCredentials, "action_not_found", http.StatusNotFound},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: test.credentials,
		})
		providertest.RequireRuntimeStatus(t, err, test.code, test.status)
	}
}

func TestConductorUpstreamErrorRedactsKey(t *testing.T) {
	t.Parallel()

	executor := newConductorTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"errors":["token conductor-secret rejected"]}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "conductor.list_websites", Credentials: conductorTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if got := err.Error(); strings.Contains(got, "conductor-secret") || !strings.Contains(got, "[REDACTED]") {
		t.Fatalf("message = %q", got)
	}
}
