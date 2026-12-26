package devtools

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestHookdeckActionsAndValidation(t *testing.T) {
	t.Parallel()
	const secret = "hd-key"
	seen := map[string]bool{}
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer "+secret {
			t.Errorf("authorization = %q", got)
		}
		if !strings.HasPrefix(r.URL.Path, "/2025-07-01/") {
			t.Errorf("path = %s", r.URL.Path)
		}
		seen[r.Method+" "+r.URL.Path] = true
		if strings.HasSuffix(r.Method, "DELETE") {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		switch r.Method {
		case "GET":
			if strings.Contains(r.URL.Path, "/conn") || strings.Contains(r.URL.Path, "/src") || strings.Contains(r.URL.Path, "/dest") {
				_, _ = w.Write([]byte(`{"id":"x-1","name":"One"}`))
				return
			}
			_, _ = w.Write([]byte(`{"models":[{"id":"x-1","name":"One"}],"count":1}`))
		default:
			_, _ = w.Write([]byte(`{"id":"x-1","name":"One"}`))
		}
	})
	executor := NewHookdeckExecutor()
	executor.baseURL = server.URL
	creds := `{"apiKey":"` + secret + `"}`

	for _, resource := range []string{"connection", "source", "destination"} {
		plural := resource + "s"
		cases := []struct {
			action, key string
			input       map[string]any
		}{
			{"list_" + plural, "GET /2025-07-01/" + plural, map[string]any{"limit": 10, "name": "One"}},
			{"get_" + resource, "GET /2025-07-01/" + plural + "/x-1", map[string]any{resource + "Id": "x-1"}},
			{"create_" + resource, "POST /2025-07-01/" + plural, map[string]any{"name": "One"}},
			{"update_" + resource, "PUT /2025-07-01/" + plural + "/x-1", map[string]any{resource + "Id": "x-1", "name": "Two"}},
			{"delete_" + resource, "DELETE /2025-07-01/" + plural + "/x-1", map[string]any{resource + "Id": "x-1"}},
		}
		for _, tc := range cases {
			if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "hookdeck." + tc.action, Credentials: creds, Input: tc.input,
			}); err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if !seen[tc.key] {
				t.Errorf("%s did not hit %s", tc.action, tc.key)
			}
		}
	}
	t.Logf("seen = %v", seen)
	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"get_connection", map[string]any{}},
		{"delete_source", map[string]any{}},
		{"update_destination", map[string]any{}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "hookdeck." + tc.action, Credentials: creds, Input: tc.input,
		})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "hookdeck.list_sources"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "hookdeck.unknown", Credentials: creds})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestHookdeckErrorRedaction(t *testing.T) {
	t.Parallel()
	const secret = "hd-echo-key"
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"Bad ` + secret + `"}`))
	})
	executor := NewHookdeckExecutor()
	executor.baseURL = server.URL
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "hookdeck.list_sources", Credentials: `{"apiKey":"` + secret + `"}`,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), secret) {
		t.Fatalf("secret leaked: %v", err)
	}
}
