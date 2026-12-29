package comms

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestLeexiExecutor(t *testing.T) {
	t.Parallel()

	type recorded struct {
		method, path, query, authorization string
	}
	var last recorded
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		last = recorded{r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Get("Authorization")}
		w.Header().Set("content-type", "application/json")
		_, _ = io.WriteString(w, `{"data":[{"id":"x1"}],"pagination":{"page":1,"items":10,"count":1}}`)
	})
	executor := NewLeexiExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	credentials := `{"apiKey":"leexi-secret","keyId":"key-id"}`

	for _, tc := range []struct {
		action, path, query string
		input               map[string]any
	}{
		{"leexi.list_users", "/users", "items=10&page=1", map[string]any{"page": float64(1), "items": float64(10)}},
		{"leexi.list_teams", "/teams", "", nil},
		{"leexi.list_calls", "/calls", "order=created_at+desc&source_id=a&source_id=b", map[string]any{"order": "created_at desc", "sourceIds": []any{"a", "b"}}},
		{"leexi.get_call", "/calls/11111111-1111-4111-8111-111111111111", "", map[string]any{"uuid": "11111111-1111-4111-8111-111111111111"}},
		{"leexi.list_call_notes", "/call_notes", "call_uuid=11111111-1111-4111-8111-111111111111", map[string]any{"callUuid": "11111111-1111-4111-8111-111111111111"}},
		{"leexi.get_call_note", "/call_notes/22222222-2222-4222-8222-222222222222", "", map[string]any{"uuid": "22222222-2222-4222-8222-222222222222"}},
	} {
		last = recorded{}
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: credentials, Input: tc.input,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if last.method != http.MethodGet || last.path != tc.path || last.query != tc.query || last.authorization != "Basic a2V5LWlkOmxlZXhpLXNlY3JldA==" {
			t.Fatalf("%s request = %#v", tc.action, last)
		}
		key := map[string]string{
			"leexi.list_users": "users", "leexi.list_teams": "teams",
			"leexi.list_calls": "calls", "leexi.list_call_notes": "callNotes",
			"leexi.get_call": "call", "leexi.get_call_note": "callNote",
		}[tc.action]
		if out.(map[string]any)[key] == nil {
			t.Fatalf("%s out = %#v", tc.action, out)
		}
	}

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"leexi.get_call", nil},
		{"leexi.get_call_note", nil},
		{"leexi.list_call_notes", nil},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: credentials, Input: tc.input,
		})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "leexi.list_users"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "leexi.list_users", Credentials: `{"apiKey":"leexi-secret"}`,
	})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "leexi.unknown", Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	errorServer := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"message":"bad leexi-secret"}`)
	})
	executor.client, executor.baseURL = errorServer.Client(), errorServer.URL
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "leexi.list_users", Credentials: credentials,
	})
	if err == nil || strings.Contains(err.Error(), "leexi-secret") {
		t.Fatalf("expected redacted error, got %v", err)
	}
}
