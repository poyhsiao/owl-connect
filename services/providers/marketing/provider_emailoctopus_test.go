package marketing

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func newEmailoctopusTestExecutor(t *testing.T, handler http.HandlerFunc) *emailoctopusExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewEmailoctopusExecutor()
	executor.baseURL = server.URL

	return executor
}

func TestEmailoctopusActions(t *testing.T) {
	t.Parallel()

	var apiKeys []string
	executor := newEmailoctopusTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet || r.Method == http.MethodDelete {
			apiKeys = append(apiKeys, r.URL.Query().Get("api_key"))
		} else {
			raw, _ := io.ReadAll(r.Body)
			apiKeys = append(apiKeys, string(raw))
		}
		switch {
		case r.URL.Path == "/lists" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"data":[{"id":"l1"}],"paging":{"current_page":1}}`)
		case r.URL.Path == "/campaigns" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"data":[{"id":"c1"}],"paging":{"current_page":1}}`)
		case strings.HasSuffix(r.URL.Path, "/contacts") && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"data":[{"id":"ct1"}],"paging":{"current_page":1}}`)
		case r.Method == http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		default:
			_, _ = io.WriteString(w, `{"id":"obj1"}`)
		}
	})

	credentials := `{"apiKey":"s3cr3t-key"}`
	cases := []struct {
		action string
		input  map[string]any
	}{
		{"emailoctopus.list_lists", map[string]any{"page": 1, "limit": 10}},
		{"emailoctopus.list_campaigns", nil},
		{"emailoctopus.get_list", map[string]any{"list_id": "l1"}},
		{"emailoctopus.list_list_contacts", map[string]any{"list_id": "l1"}},
		{"emailoctopus.get_list_contact", map[string]any{"list_id": "l1", "contact_id": "ct1"}},
		{"emailoctopus.create_list_contact", map[string]any{"list_id": "l1", "email_address": "a@example.com", "tags": []any{"vip"}}},
		{"emailoctopus.update_list_contact", map[string]any{"list_id": "l1", "contact_id": "ct1", "status": "subscribed"}},
		{"emailoctopus.delete_list_contact", map[string]any{"list_id": "l1", "contact_id": "ct1"}},
		{"emailoctopus.get_campaign", map[string]any{"campaign_id": "c1"}},
	}
	for _, tc := range cases {
		result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: credentials, Input: tc.input,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if result == nil {
			t.Fatalf("%s: nil result", tc.action)
		}
	}
	if len(apiKeys) != 9 || !strings.Contains(apiKeys[0], "s3cr3t-key") || !strings.Contains(apiKeys[5], "s3cr3t-key") {
		t.Fatalf("apiKeys = %v", apiKeys)
	}
}

func TestEmailoctopusValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newEmailoctopusTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"error":{"message":"s3cr3t-key invalid"}}`)
	})
	credentials := `{"apiKey":"s3cr3t-key"}`

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"emailoctopus.get_list", nil},
		{"emailoctopus.get_list_contact", map[string]any{"list_id": "l1"}},
		{"emailoctopus.create_list_contact", map[string]any{"list_id": "l1"}},
		{"emailoctopus.unknown", nil},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: credentials, Input: tc.input,
		})
		expect := "invalid_input"
		if tc.action == "emailoctopus.unknown" {
			expect = "action_not_found"
		}
		providertest.AssertRuntimeCode(t, err, expect)
	}
	for _, invalid := range []string{"", "not-json", `{"apiKey":""}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "emailoctopus.list_lists", Credentials: invalid,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "emailoctopus.list_lists", Credentials: credentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", 502)
	if strings.Contains(err.Error(), "s3cr3t-key") {
		t.Fatalf("secret leaked: %v", err)
	}
}

func TestEmailoctopusProxy(t *testing.T) {
	t.Parallel()

	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"key":"s3cr3t-key"}`)
	})
	proxy := NewEmailoctopusProxy()
	proxy.baseURL = strings.Replace(server.URL, "127.0.0.1", "localhost", 1)
	proxy.forward.Resolve = providertest.PublicResolve

	response, err := proxy.Proxy(providertest.ProxyTestContext(t), contract.ProxyRequest{
		Method: http.MethodGet, Path: "/lists",
		Credentials: `{"apiKey":"s3cr3t-key","baseUrl":"` + strings.Replace(server.URL, "127.0.0.1", "localhost", 1) + `"}`,
	})
	if err != nil {
		t.Fatalf("proxy: %v", err)
	}
	if strings.Contains(string(response.Body), "s3cr3t-key") {
		t.Fatalf("proxy leaked key: %s", response.Body)
	}
}
