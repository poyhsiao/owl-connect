package devtools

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

const commonninjaTestCredentials = `{"apiKey":"cninja_secret"}`

func newCommonninjaTestExecutor(t *testing.T, handler http.HandlerFunc) *CommonninjaExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewCommonninjaExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestCommonninjaActions(t *testing.T) {
	t.Parallel()

	type captured struct {
		method, uri, auth string
		body              map[string]any
	}
	var calls []captured
	executor := newCommonninjaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		calls = append(calls, captured{r.Method, r.URL.RequestURI(), r.Header.Get("CN-API-Token"), body})
		if r.Method == http.MethodDelete {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		_, _ = io.WriteString(w, `{"id":"w1","name":"Widget"}`)
	})

	cases := []struct {
		actionID string
		input    map[string]any
		method   string
		uri      string
	}{
		{"commonninja.get_user", nil, http.MethodGet, "/user"},
		{"commonninja.list_widgets", map[string]any{"page": float64(2)}, http.MethodGet, "/widgets?page=2"},
		{"commonninja.list_widget_types", nil, http.MethodGet, "/widget-types"},
		{"commonninja.list_projects", nil, http.MethodGet, "/projects"},
		{"commonninja.create_widget", map[string]any{"name": "Widget"}, http.MethodPost, "/widgets"},
		{"commonninja.get_widget", map[string]any{"id": "w1"}, http.MethodGet, "/widgets/w1"},
		{"commonninja.get_widget_embed_code", map[string]any{"id": "w1"}, http.MethodGet, "/widgets/w1/embed-code"},
		{"commonninja.get_widget_editor_url", map[string]any{"id": "w1"}, http.MethodGet, "/widgets/w1/editor"},
		{"commonninja.get_widget_type", map[string]any{"id": "t1"}, http.MethodGet, "/widget-types/t1"},
		{"commonninja.get_widget_type_schema", map[string]any{"id": "t1"}, http.MethodGet, "/widget-types/t1/schema"},
		{"commonninja.get_project", map[string]any{"id": "p1"}, http.MethodGet, "/projects/p1"},
		{"commonninja.delete_widget", map[string]any{"id": "w1", "permanent": true}, http.MethodDelete, "/widgets/w1?permanent=true"},
		{"commonninja.update_widget", map[string]any{"id": "w1", "name": "Renamed"}, http.MethodPut, "/widgets/w1"},
	}
	for _, tc := range cases {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.actionID, Input: tc.input, Credentials: commonninjaTestCredentials,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.actionID, err)
		}
		if out == nil {
			t.Fatalf("%s returned nil", tc.actionID)
		}
	}
	if len(calls) != len(cases) {
		t.Fatalf("calls = %d, want %d", len(calls), len(cases))
	}
	for i, tc := range cases {
		if calls[i].method != tc.method || calls[i].uri != tc.uri || calls[i].auth != "cninja_secret" {
			t.Fatalf("call %d (%s) = %s %s auth %q", i, tc.actionID, calls[i].method, calls[i].uri, calls[i].auth)
		}
	}
	if calls[12].body["id"] != nil || calls[12].body["name"] != "Renamed" {
		t.Fatalf("update body = %#v", calls[12].body)
	}
}

func TestCommonninjaErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	executor := newCommonninjaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/user":
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"message":"bad cninja_secret"}`)
		default:
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = io.WriteString(w, `{"message":"slow down"}`)
		}
	})

	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "commonninja.get_user", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "commonninja.get_widget", Input: map[string]any{"id": ".."}, Credentials: commonninjaTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "commonninja.get_user", Credentials: commonninjaTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadRequest)
	if strings.Contains(err.Error(), "cninja_secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "commonninja.list_widgets", Credentials: commonninjaTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
