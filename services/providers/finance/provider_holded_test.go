package finance

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestHoldedActionsAndValidation(t *testing.T) {
	t.Parallel()
	const secret = "holded-secret"
	var seen url.Values
	var createBody map[string]any
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer "+secret {
			t.Errorf("authorization = %q", got)
		}
		seen = r.URL.Query()
		if r.Method == http.MethodPost {
			_ = json.NewDecoder(r.Body).Decode(&createBody)
			_, _ = w.Write([]byte(`{"id":"c2","name":"Ada"}`))
			return
		}
		switch r.URL.Path {
		case "/contacts":
			_, _ = w.Write([]byte(`[{"id":"c1","name":"Bob","custom_id":"x1"}]`))
		case "/products":
			_, _ = w.Write([]byte(`{"data":[{"id":"p1","name":"Widget","SKU":"W-1","price":9.5}],"pagination":{"next_cursor":"next","has_more":true}}`))
		case "/contacts/c1":
			_, _ = w.Write([]byte(`{"data":{"id":"c1","name":"Bob"}}`))
		case "/products/p1":
			_, _ = w.Write([]byte(`{"data":{"id":"p1","name":"Widget","sku":"W-1"}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	executor := NewHoldedExecutor()
	executor.baseURL = server.URL
	creds := `{"apiKey":"` + secret + `"}`

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "holded.list_contacts", Credentials: creds,
		Input: map[string]any{"email": "bob@example.com", "limit": 20},
	})
	if err != nil {
		t.Fatalf("list_contacts: %v", err)
	}
	if seen.Get("email") != "bob@example.com" || seen.Get("limit") != "20" {
		t.Fatalf("query = %v", seen)
	}
	if contacts := out.(map[string]any)["contacts"].([]any); len(contacts) != 1 || contacts[0].(map[string]any)["customId"] != "x1" {
		t.Fatalf("out = %#v", out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "holded.list_products", Credentials: creds,
	})
	if err != nil {
		t.Fatalf("list_products: %v", err)
	}
	if out.(map[string]any)["pagination"].(map[string]any)["nextCursor"] != "next" {
		t.Fatalf("pagination = %#v", out.(map[string]any)["pagination"])
	}

	cases := []struct {
		action, path string
		input        map[string]any
	}{
		{"holded.get_contact", "/contacts/c1", map[string]any{"contactId": "c1"}},
		{"holded.create_contact", "/contacts", map[string]any{"name": "Ada", "customId": "a1"}},
		{"holded.get_product", "/products/p1", map[string]any{"productId": "p1"}},
	}
	for _, tc := range cases {
		if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: creds, Input: tc.input,
		}); err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
	}
	if createBody["custom_id"] != "a1" || createBody["name"] != "Ada" {
		t.Fatalf("createBody = %#v", createBody)
	}

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"holded.get_contact", map[string]any{}},
		{"holded.get_product", map[string]any{}},
		{"holded.create_contact", map[string]any{}},
		{"holded.list_contacts", map[string]any{"limit": "many"}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: creds, Input: tc.input,
		})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "holded.list_contacts"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "holded.unknown", Credentials: creds})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestHoldedUpstreamErrorAndRedaction(t *testing.T) {
	t.Parallel()
	const secret = "holded-echo-token"
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"message":"Bad ` + secret + `"}`))
	})
	executor := NewHoldedExecutor()
	executor.baseURL = server.URL
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "holded.list_products", Credentials: `{"apiKey":"` + secret + `"}`,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), secret) {
		t.Fatalf("secret leaked: %v", err)
	}

	server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":"slow down"}`))
	})
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "holded.list_products", Credentials: `{"apiKey":"` + secret + `"}`,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
