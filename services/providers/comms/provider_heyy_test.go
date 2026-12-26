package comms

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestHeyyActionsAndValidation(t *testing.T) {
	t.Parallel()
	const secret = "heyy-secret"
	var seen url.Values
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer "+secret {
			t.Errorf("authorization = %q", got)
		}
		seen = r.URL.Query()
		switch {
		case r.URL.Path == "/contacts" && r.Method == "GET":
			_, _ = w.Write([]byte(`{"data":{"contacts":[{"id":"c1"}]}}`))
		case r.URL.Path == "/contacts/c1" && (r.Method == "GET" || r.Method == "PUT"):
			_, _ = w.Write([]byte(`{"data":{"id":"c1"}}`))
		case r.URL.Path == "/contacts" && r.Method == "POST":
			_, _ = w.Write([]byte(`{"data":{"id":"c2"}}`))
		case r.URL.Path == "/labels" && r.Method == "GET":
			_, _ = w.Write([]byte(`{"data":[{"id":"l1"}]}`))
		case r.URL.Path == "/labels" && r.Method == "POST":
			_, _ = w.Write([]byte(`{"data":{"id":"l2"}}`))
		case r.URL.Path == "/attributes" && r.Method == "GET":
			_, _ = w.Write([]byte(`{"data":[{"id":"a1"}]}`))
		case r.URL.Path == "/attributes" && r.Method == "POST":
			_, _ = w.Write([]byte(`{"data":{"id":"a2"}}`))
		case r.URL.Path == "/channels":
			_, _ = w.Write([]byte(`{"data":[{"id":"ch1"}]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	executor := NewHeyyExecutor()
	executor.baseURL = server.URL
	creds := `{"apiKey":"` + secret + `"}`

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "heyy.list_contacts", Credentials: creds,
		Input: map[string]any{"page": 2, "pageSize": 50, "search": "Ann"},
	})
	if err != nil {
		t.Fatalf("list_contacts: %v", err)
	}
	if seen.Get("page") != "2" || seen.Get("search") != "Ann" {
		t.Fatalf("query = %v", seen)
	}
	if _, ok := out.(map[string]any)["contacts"]; !ok {
		t.Fatalf("out = %#v", out)
	}

	cases := []struct {
		action string
		input  map[string]any
	}{
		{"heyy.get_contact", map[string]any{"contactId": "c1"}},
		{"heyy.create_contact", map[string]any{"firstName": "Ann", "email": "ann@example.com"}},
		{"heyy.update_contact", map[string]any{"contactId": "c1", "firstName": "Anne"}},
		{"heyy.list_labels", map[string]any{}},
		{"heyy.create_label", map[string]any{"name": "VIP"}},
		{"heyy.list_attributes", map[string]any{}},
		{"heyy.create_attribute", map[string]any{"name": "Tier", "externalId": "tier"}},
		{"heyy.list_channels", map[string]any{}},
	}
	for _, tc := range cases {
		if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: creds, Input: tc.input,
		}); err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
	}

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"heyy.get_contact", map[string]any{}},
		{"heyy.create_contact", map[string]any{}},
		{"heyy.create_label", map[string]any{}},
		{"heyy.create_attribute", map[string]any{"name": "Tier"}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: creds, Input: tc.input,
		})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "heyy.list_labels"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "heyy.unknown", Credentials: creds})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestHeyyUpstreamErrorAndRedaction(t *testing.T) {
	t.Parallel()
	const secret = "heyy-echo-secret"
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"message":"Bad key ` + secret + `"}}`))
	})
	executor := NewHeyyExecutor()
	executor.baseURL = server.URL
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "heyy.list_labels", Credentials: `{"apiKey":"` + secret + `"}`,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), secret) {
		t.Fatalf("secret leaked: %v", err)
	}
	server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"too many"}`))
	})
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "heyy.list_labels", Credentials: `{"apiKey":"` + secret + `"}`,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
