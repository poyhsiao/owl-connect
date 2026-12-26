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

func newEmeliaTestExecutor(t *testing.T, handler http.HandlerFunc) *emeliaExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewEmeliaExecutor()
	executor.baseURL = server.URL

	return executor
}

func TestEmeliaActions(t *testing.T) {
	t.Parallel()

	var authorization, contactsQuery string
	var paths []string
	executor := newEmeliaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		authorization = r.Header.Get("authorization")
		paths = append(paths, r.URL.Path)
		if r.URL.Path == "/emails/campaign/contacts" {
			contactsQuery = r.URL.RawQuery
		}
		switch r.URL.Path {
		case "/emails/campaigns/c1/activities":
			_, _ = io.WriteString(w, `{"activities":[{"id":"a1"}]}`)
		case "/emails/campaigns/c1":
			_, _ = io.WriteString(w, `{"campaign":{"id":"c1"}}`)
		case "/emails/campaigns":
			_, _ = io.WriteString(w, `{"campaigns":[{"id":"c1"}]}`)
		case "/emails/campaign/contacts":
			_, _ = io.WriteString(w, `{"list":[{"id":"ct1"}],"count":1}`)
		case "/email-providers":
			_, _ = io.WriteString(w, `{"providers":[{"id":"p1"}]}`)
		case "/webhook":
			_, _ = io.WriteString(w, `{"webhooks":[{"id":"w1"}]}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"message":"missing"}`)
		}
	})

	credentials := `{"apiKey":"s3cr3t-key"}`
	cases := []struct {
		action string
		input  map[string]any
	}{
		{"emelia.list_campaigns", map[string]any{"page": 1, "limit": 10, "search": "sale"}},
		{"emelia.get_campaign", map[string]any{"campaignId": "c1"}},
		{"emelia.list_campaign_contacts", map[string]any{"campaignId": "c1", "page": 2}},
		{"emelia.get_campaign_activities", map[string]any{"campaignId": "c1", "type": "open"}},
		{"emelia.list_email_providers", nil},
		{"emelia.list_webhooks", nil},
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
	if len(paths) != 6 || authorization != "s3cr3t-key" || !strings.Contains(contactsQuery, "campaignId=c1") {
		t.Fatalf("paths=%v auth=%q query=%q", paths, authorization, contactsQuery)
	}
}

func TestEmeliaValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newEmeliaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"error":{"message":"s3cr3t-key rejected"}}`)
	})
	credentials := `{"apiKey":"s3cr3t-key"}`

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"emelia.get_campaign", nil},
		{"emelia.get_campaign_activities", nil},
		{"emelia.unknown", nil},
	} {
		expect := "invalid_input"
		if tc.action == "emelia.unknown" {
			expect = "action_not_found"
		}
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: credentials, Input: tc.input,
		})
		providertest.AssertRuntimeCode(t, err, expect)
	}
	for _, invalid := range []string{"", "not-json", `{"apiKey":""}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "emelia.list_campaigns", Credentials: invalid,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "emelia.list_campaigns", Credentials: credentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", 502)
	if strings.Contains(err.Error(), "s3cr3t-key") {
		t.Fatalf("secret leaked: %v", err)
	}
}

func TestEmeliaProxy(t *testing.T) {
	t.Parallel()

	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"key":"s3cr3t-key"}`)
	})
	proxy := NewEmeliaProxy()
	proxy.baseURL = strings.Replace(server.URL, "127.0.0.1", "localhost", 1)
	proxy.forward.Resolve = providertest.PublicResolve

	response, err := proxy.Proxy(providertest.ProxyTestContext(t), contract.ProxyRequest{
		Method: http.MethodGet, Path: "/email-providers",
		Credentials: `{"apiKey":"s3cr3t-key","baseUrl":"` + strings.Replace(server.URL, "127.0.0.1", "localhost", 1) + `"}`,
	})
	if err != nil {
		t.Fatalf("proxy: %v", err)
	}
	if strings.Contains(string(response.Body), "s3cr3t-key") {
		t.Fatalf("proxy leaked key: %s", response.Body)
	}
}
