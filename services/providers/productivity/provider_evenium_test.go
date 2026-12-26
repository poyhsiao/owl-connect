package productivity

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

const eveniumTestCredentials = `{"apiKey":"secret-evenium-token"}`

func newEveniumTestExecutor(t *testing.T, handler http.HandlerFunc) *eveniumExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewEveniumExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestEveniumListEventsAndGuests(t *testing.T) {
	t.Parallel()

	var gotPath string
	var gotQuery url.Values
	var gotToken string
	executor := newEveniumTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotQuery, gotToken = r.URL.Path, r.URL.Query(), r.Header.Get("X-Evenium-Token")
		_, _ = io.WriteString(w, `{"nbrResults":1,"maxResults":10,"firstResult":0,"more":false,"event":[{"id":"e1"}],"guests":[{"id":"g1"}]}`)
	})

	if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "evenium.list_events",
		Input:       map[string]any{"maxResults": float64(10), "title": "Summit"},
		Credentials: eveniumTestCredentials,
	}); err != nil {
		t.Fatalf("list_events: %v", err)
	}
	if gotPath != "/api/1/events" || gotQuery.Get("maxResults") != "10" || gotQuery.Get("title") != "Summit" ||
		gotToken != "secret-evenium-token" {
		t.Errorf("list_events request = %s %v token=%q", gotPath, gotQuery, gotToken)
	}

	if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "evenium.list_guests",
		Input:       map[string]any{"eventId": "e1", "fields": []any{"firstName", "email"}},
		Credentials: eveniumTestCredentials,
	}); err != nil {
		t.Fatalf("list_guests: %v", err)
	}
	if gotPath != "/api/1/events/e1/guests" || gotQuery.Get("fields") != "firstName,email" {
		t.Errorf("list_guests request = %s %v", gotPath, gotQuery)
	}
}

func TestEveniumActionRouting(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		path   string
		resp   string
	}{
		{"evenium.get_event", map[string]any{"eventId": "e1"}, "/api/1/events/e1", `{"id":"e1"}`},
		{"evenium.get_guest", map[string]any{"eventId": "e1", "guestCode": "ABC"}, "/api/1/events/e1/guests/guestCode/ABC", `{"id":"g1"}`},
		{"evenium.get_guest_status", map[string]any{"eventId": "e1", "contactId": "c1"}, "/api/1/events/e1/guests/c1/status", `{"contactId":"c1","eventId":"e1","status":"confirmed"}`},
		{"evenium.get_guest_post_status", map[string]any{"eventId": "e1", "contactId": "c1"}, "/api/1/events/e1/guests/c1/postStatus", `{"contactId":"c1","eventId":"e1","postStatus":"attended"}`},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var gotPath string
			executor := newEveniumTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				gotPath = r.URL.Path
				_, _ = io.WriteString(w, tc.resp)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: eveniumTestCredentials,
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if gotPath != tc.path {
				t.Errorf("path = %q, want %q", gotPath, tc.path)
			}
			if out == nil {
				t.Fatal("nil output")
			}
		})
	}
}

func TestEveniumValidationCredentialErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	executor := newEveniumTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "evenium.get_guest", Input: map[string]any{"eventId": "e1"}, Credentials: eveniumTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "evenium.get_guest",
		Input:       map[string]any{"eventId": "e1", "contactId": "c1", "guestCode": "ABC"},
		Credentials: eveniumTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "evenium.list_events", Credentials: `{}`,
	})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "evenium.unknown", Credentials: eveniumTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	bad := newEveniumTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"message":"invalid secret-evenium-token"}`)
	})
	_, err = bad.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "evenium.list_events", Credentials: eveniumTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "secret-evenium-token") {
		t.Fatalf("secret leaked in error: %v", err)
	}
}
