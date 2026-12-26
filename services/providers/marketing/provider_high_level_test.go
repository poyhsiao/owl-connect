package marketing

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestHighLevelActionsAndValidation(t *testing.T) {
	t.Parallel()
	const secret = "ghl-secret"
	seen := map[string]string{}
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer "+secret {
			t.Errorf("authorization = %q", got)
		}
		if got := r.Header.Get("Version"); got != "2021-07-28" {
			t.Errorf("version = %q", got)
		}
		seen[r.Method+" "+r.URL.Path] = "ok"
		switch {
		case r.Method == "POST" && r.URL.Path == "/contacts/search":
			_, _ = w.Write([]byte(`{"contacts":[{"id":"c1"}],"total":1}`))
		case r.Method == "DELETE":
			_, _ = w.Write([]byte(`{"success":true}`))
		default:
			_, _ = w.Write([]byte(`{"contact":{"id":"c1"}}`))
		}
	})
	executor := NewHighLevelExecutor()
	executor.baseURL = server.URL
	creds := `{"apiKey":"` + secret + `","locationId":"loc-1"}`

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "high_level.create_contact", Credentials: creds,
		Input: map[string]any{"fields": map[string]any{"firstName": "Ada"}},
	})
	if err != nil {
		t.Fatalf("create_contact: %v", err)
	}
	if _, ok := out.(map[string]any)["contact"]; !ok {
		t.Fatalf("out = %#v", out)
	}

	cases := []struct {
		action string
		input  map[string]any
		key    string
	}{
		{"high_level.get_contact", map[string]any{"contactId": "c1"}, "GET /contacts/c1"},
		{"high_level.update_contact", map[string]any{"contactId": "c1", "fields": map[string]any{"firstName": "Ada"}}, "PUT /contacts/c1"},
		{"high_level.delete_contact", map[string]any{"contactId": "c1"}, "DELETE /contacts/c1"},
		{"high_level.search_contacts", map[string]any{"query": "Ada"}, "POST /contacts/search"},
	}
	for _, tc := range cases {
		if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: creds, Input: tc.input,
		}); err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if seen[tc.key] == "" {
			t.Errorf("%s did not reach %s", tc.action, tc.key)
		}
	}

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"high_level.get_contact", map[string]any{}},
		{"high_level.create_contact", map[string]any{}},
		{"high_level.update_contact", map[string]any{"contactId": "c1"}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: creds, Input: tc.input,
		})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "high_level.get_contact", Input: map[string]any{"contactId": "c1"}})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "high_level.get_contact", Credentials: `{"apiKey":"k"}`, Input: map[string]any{"contactId": "c1"}})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "high_level.unknown", Credentials: creds})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	// Verify locationId is injected into create_contact body.
	server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := map[string]any{}
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		if body["locationId"] != "loc-1" {
			t.Errorf("body = %#v", body)
		}
		_, _ = w.Write([]byte(`{"contact":{"id":"c1"}}`))
	})
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "high_level.create_contact", Credentials: creds,
		Input: map[string]any{"fields": map[string]any{"firstName": "Ada"}},
	})
	if err != nil {
		t.Fatalf("create_contact body check: %v", err)
	}
}

func TestHighLevelErrorRedaction(t *testing.T) {
	t.Parallel()
	const secret = "ghl-echo-secret"
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"bad token ` + secret + `"}`))
	})
	executor := NewHighLevelExecutor()
	executor.baseURL = server.URL
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "high_level.get_contact", Credentials: `{"apiKey":"` + secret + `","locationId":"loc-1"}`,
		Input: map[string]any{"contactId": "c1"},
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), secret) {
		t.Fatalf("secret leaked: %v", err)
	}
}
