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

func fomoTestExecutor(t *testing.T, handler http.HandlerFunc) *fomoExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	return &fomoExecutor{client: server.Client(), baseURL: server.URL + "/api/v1"}
}

func fomoExecute(e *fomoExecutor, action string, input map[string]any) (any, error) {
	return e.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: `{"apiKey":"fomo-secret"}`,
	})
}

func TestFomoExecutorActions(t *testing.T) {
	t.Parallel()
	var method, path, auth string
	var body map[string]any
	e := fomoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		method, path, auth = r.Method, r.URL.Path, r.Header.Get("Authorization")
		if r.Method == http.MethodPost || r.Method == http.MethodPatch {
			_ = json.NewDecoder(r.Body).Decode(&body)
		}
		switch {
		case strings.HasSuffix(path, "/events") && r.Method == http.MethodGet:
			_, _ = w.Write([]byte(`{"events":[{"id":1,"title":"Purchase","created_at":"2026-01-01"}],"meta":{"per_page":10,"page":1,"total_count":1,"total_pages":1}}`))
		case strings.HasSuffix(path, "/events") && r.Method == http.MethodPost:
			_, _ = w.Write([]byte(`{"event":{"id":2,"title":"Signup"}}`))
		case r.Method == http.MethodDelete:
			_, _ = w.Write([]byte(`{"message":"deleted"}`))
		default:
			_, _ = w.Write([]byte(`{"event":{"id":1,"title":"Purchase"}}`))
		}
	})

	out, err := fomoExecute(e, "fomo.list_events", map[string]any{"page": 1, "per_page": 10})
	if err != nil || method != http.MethodGet || auth != "Token fomo-secret" || out.(map[string]any)["meta"].(map[string]any)["total_count"] != 1 {
		t.Fatalf("list_events: %v %s %s %#v", err, method, auth, out)
	}
	out, err = fomoExecute(e, "fomo.create_event", map[string]any{"event_type_tag": "purchase", "url": "https://example.com"})
	if err != nil || method != http.MethodPost || body["event"].(map[string]any)["event_type_tag"] != "purchase" || out.(map[string]any)["event"].(map[string]any)["title"] != "Signup" {
		t.Fatalf("create_event: %v %s %#v %#v", err, method, body, out)
	}

	out, err = fomoExecute(e, "fomo.update_event", map[string]any{"id": "1", "title": "Updated"})
	if err != nil || method != http.MethodPatch || path != "/api/v1/applications/me/events/1" || body["event"].(map[string]any)["title"] != "Updated" {
		t.Fatalf("update_event: %v %s %s %#v", err, method, path, body)
	}

	_, err = fomoExecute(e, "fomo.get_event", map[string]any{"id": 1})
	if err != nil || path != "/api/v1/applications/me/events/1" {
		t.Fatalf("get_event: %v %s", err, path)
	}

	out, err = fomoExecute(e, "fomo.delete_event", map[string]any{"id": "1"})
	if err != nil || method != http.MethodDelete || out.(map[string]any)["message"] != "deleted" {
		t.Fatalf("delete_event: %v %s %#v", err, method, out)
	}
}

func TestFomoExecutorValidation(t *testing.T) {
	t.Parallel()
	e := fomoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream request: %s", r.URL)
	})
	_, err := fomoExecute(e, "fomo.unknown", nil)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"fomo.create_event", map[string]any{}},
		{"fomo.create_event", map[string]any{"event_type_id": 1, "event_type_tag": "x"}},
		{"fomo.update_event", map[string]any{"id": "1", "event_type_id": 1, "event_type_tag": "x"}},
		{"fomo.get_event", map[string]any{}},
		{"fomo.list_events", map[string]any{"page": 0}},
		{"fomo.list_events", map[string]any{"per_page": -1}},
	} {
		_, err = fomoExecute(e, tc.action, tc.input)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
}

func TestFomoExecutorErrorsAndRedaction(t *testing.T) {
	t.Parallel()
	e := fomoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"invalid fomo-secret"}`))
	})
	_, err := fomoExecute(e, "fomo.list_events", nil)
	providertest.RequireRuntimeStatus(t, err, "provider_error", 502)
	if strings.Contains(err.Error(), "fomo-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	e429 := fomoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = fomoExecute(e429, "fomo.list_events", nil)
	providertest.RequireRuntimeStatus(t, err, "rate_limited", 429)

	bad := fomoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`not-json`))
	})
	_, err = fomoExecute(bad, "fomo.list_events", nil)
	providertest.AssertRuntimeCode(t, err, "provider_error")
}

func TestFomoExecutorCredentialErrors(t *testing.T) {
	t.Parallel()
	e := fomoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {})
	for _, credentials := range []string{"", "not-json", `{"apiKey":""}`} {
		_, err := e.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "fomo.list_events", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}
