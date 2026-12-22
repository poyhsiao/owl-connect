package marketing

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestCustomerioRequests(t *testing.T) {
	t.Parallel()
	var method, path, body string
	response := `{}`
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.Path
		raw, _ := io.ReadAll(r.Body)
		body = string(raw)
		if user, pass, ok := r.BasicAuth(); !ok || user != "site" || pass != "key" {
			t.Errorf("basic auth = %q, %q, %v", user, pass, ok)
		}
		_, _ = io.WriteString(w, response)
	})
	executor := &customerioExecutor{client: server.Client(), baseURL: server.URL}
	credentials := `{"siteId":"site","apiKey":"key"}`

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "customerio.identify_customer",
		Input:       map[string]any{"identifier": "abc", "attributes": map[string]any{"email": "a@example.com"}},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("identify: %v", err)
	}
	if method != http.MethodPut || path != "/api/v1/customers/abc" || out.(map[string]any)["ok"] != true {
		t.Fatalf("request = %s %s out=%#v", method, path, out)
	}
	var attributes map[string]any
	if err := json.Unmarshal([]byte(body), &attributes); err != nil || attributes["email"] != "a@example.com" {
		t.Fatalf("body = %q", body)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "customerio.track_customer_event",
		Input:       map[string]any{"identifier": "abc", "name": "seen", "type": "screen"},
		Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "customerio.track_customer_event",
		Input:       map[string]any{"identifier": "abc", "name": "seen", "anonymousId": "anon", "timestamp": float64(1700000000)},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("track: %v", err)
	}
	var event map[string]any
	if err := json.Unmarshal([]byte(body), &event); err != nil {
		t.Fatalf("body: %v", err)
	}
	if path != "/api/v1/customers/abc/events" || event["anonymous_id"] != "anon" || event["timestamp"] != float64(1700000000) || event["name"] != "seen" {
		t.Fatalf("path = %s event = %#v", path, event)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "customerio.merge_customers",
		Input: map[string]any{
			"primary":   map[string]any{"id": "1"},
			"secondary": map[string]any{"email": "a@example.com", "cio_id": "2"},
		},
		Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "customerio.merge_customers",
		Input: map[string]any{
			"primary":   map[string]any{"id": "1"},
			"secondary": map[string]any{"email": "a@example.com"},
		},
		Credentials: credentials,
	}); err != nil {
		t.Fatalf("merge: %v", err)
	}
}

func TestCustomerioIdentityAndErrors(t *testing.T) {
	t.Parallel()
	status := http.StatusOK
	response := `{"region":"eu","url":"https://track-eu.customer.io","environment_id":42}`
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, response)
	})
	executor := &customerioExecutor{client: server.Client(), baseURL: server.URL}
	credentials := `{"siteId":"site","apiKey":"key"}`

	identity, err := executor.QueryIdentity(context.Background(), credentials)
	if err != nil || identity != "42" {
		t.Fatalf("identity = %q, %v", identity, err)
	}

	response = `{"region":"eu","url":"https://track-eu.customer.io"}`
	identity, err = executor.QueryIdentity(context.Background(), credentials)
	if err != nil || identity != "eu:site" {
		t.Fatalf("identity = %q, %v", identity, err)
	}

	status = http.StatusUnauthorized
	_, err = executor.QueryIdentity(context.Background(), credentials)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	status = http.StatusTooManyRequests
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "customerio.delete_customer",
		Input:       map[string]any{"identifier": "abc"},
		Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "rate_limited")

	status = http.StatusOK
	response = `not json`
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "customerio.delete_customer",
		Input:       map[string]any{"identifier": "abc"},
		Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
}
