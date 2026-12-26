package marketing

import (
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func listmonkTestCredentials(baseURL string) string {
	return `{"apiKey":"lm-token","apiUser":"api-bot","baseUrl":"` + baseURL + `"}`
}

func newListmonkTestExecutor(t *testing.T, handler http.HandlerFunc) (*listmonkExecutor, string) {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewListmonkExecutor()
	executor.client = server.Client()
	executor.AllowPrivateNetwork = true
	return executor, server.URL
}

func TestListmonkActions(t *testing.T) {
	t.Parallel()

	executor, baseURL := newListmonkTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		wantAuth := "token api-bot:lm-token"
		if r.Header.Get("authorization") != wantAuth {
			t.Errorf("authorization=%q want %q", r.Header.Get("authorization"), wantAuth)
		}
		switch {
		case r.URL.Path == "/api/profile":
			_, _ = io.WriteString(w, `{"data":{"id":1,"username":"api-bot"}}`)
		case r.URL.Path == "/api/subscribers" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"data":{"results":[{"id":1}],"total":1,"page":1,"per_page":20}}`)
		case r.URL.Path == "/api/subscribers" && r.Method == http.MethodPost:
			_, _ = io.WriteString(w, `{"data":{"id":2,"email":"a@example.com"}}`)
		case r.URL.Path == "/api/subscribers/1" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"data":{"id":1,"email":"a@example.com","lists":[]}}`)
		case r.URL.Path == "/api/subscribers/1" && r.Method == http.MethodPut:
			_, _ = io.WriteString(w, `{"data":{"id":1,"email":"a@example.com"}}`)
		case r.URL.Path == "/api/subscribers/1" && r.Method == http.MethodDelete:
			_, _ = io.WriteString(w, `{"data":true}`)
		case r.URL.Path == "/api/subscribers/lists" || r.URL.Path == "/api/subscribers/blocklist":
			_, _ = io.WriteString(w, `{"data":true}`)
		case r.URL.Path == "/api/lists" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"data":{"results":[{"id":1}],"total":1,"page":1,"per_page":20}}`)
		case r.URL.Path == "/api/lists" && r.Method == http.MethodPost:
			_, _ = io.WriteString(w, `{"data":{"id":3,"name":"News"}}`)
		case r.URL.Path == "/api/lists/1":
			_, _ = io.WriteString(w, `{"data":{"id":1,"name":"News"}}`)
		case r.URL.Path == "/api/templates" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"data":[{"id":1,"name":"Default"}]}`)
		case r.URL.Path == "/api/templates/1":
			_, _ = io.WriteString(w, `{"data":{"id":1,"name":"Default"}}`)
		case r.URL.Path == "/api/campaigns" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"data":{"results":[{"id":1}],"total":1,"page":1,"per_page":20}}`)
		case r.URL.Path == "/api/campaigns" && r.Method == http.MethodPost:
			_, _ = io.WriteString(w, `{"data":{"id":4,"name":"Launch"}}`)
		case r.URL.Path == "/api/campaigns/1":
			_, _ = io.WriteString(w, `{"data":{"id":1,"name":"Launch","status":"draft","lists":[]}}`)
		case r.URL.Path == "/api/campaigns/1/preview":
			_, _ = io.WriteString(w, `<html>preview</html>`)
		case r.URL.Path == "/api/campaigns/1/test":
			_, _ = io.WriteString(w, `{"data":true}`)
		case r.URL.Path == "/api/campaigns/1/status":
			_, _ = io.WriteString(w, `{"data":{"id":1,"status":"running"}}`)
		case r.URL.Path == "/api/campaigns/running/stats":
			_, _ = io.WriteString(w, `{"data":[{"id":1}]}`)
		case strings.HasPrefix(r.URL.Path, "/api/campaigns/analytics/"):
			_, _ = io.WriteString(w, `{"data":[{"campaign_id":1}]}`)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
	})

	for _, action := range []string{
		"listmonk.get_profile", "listmonk.list_subscribers", "listmonk.get_subscriber",
		"listmonk.create_subscriber", "listmonk.update_subscriber", "listmonk.delete_subscriber",
		"listmonk.manage_subscriber_lists", "listmonk.blocklist_subscribers",
		"listmonk.list_lists", "listmonk.get_list", "listmonk.create_list", "listmonk.update_list",
		"listmonk.list_templates", "listmonk.get_template",
		"listmonk.list_campaigns", "listmonk.get_campaign", "listmonk.create_campaign",
		"listmonk.update_campaign", "listmonk.delete_campaign", "listmonk.get_campaign_preview",
		"listmonk.send_campaign_test", "listmonk.schedule_campaign", "listmonk.unschedule_campaign",
		"listmonk.start_campaign", "listmonk.pause_campaign", "listmonk.cancel_campaign",
		"listmonk.get_running_campaign_stats", "listmonk.get_campaign_analytics",
	} {
		input := map[string]any{}
		switch action {
		case "listmonk.get_subscriber", "listmonk.update_subscriber", "listmonk.delete_subscriber",
			"listmonk.get_template", "listmonk.get_list", "listmonk.update_list":
			input["subscriberId"] = float64(1)
			input["listId"] = float64(1)
			input["templateId"] = float64(1)
		case "listmonk.create_subscriber":
			input["email"] = "a@example.com"
			input["name"] = "Ada"
		case "listmonk.manage_subscriber_lists":
			input["action"] = "add"
			input["status"] = "subscribed"
			input["subscriberIds"] = []any{float64(1)}
			input["targetListIds"] = []any{float64(1)}
		case "listmonk.blocklist_subscribers":
			input["subscriberIds"] = []any{float64(1)}
		case "listmonk.create_list":
			input["name"] = "News"
			input["type"] = "public"
			input["optin"] = "single"
		case "listmonk.create_campaign":
			input["name"] = "Launch"
			input["subject"] = "Hi"
			input["listIds"] = []any{float64(1)}
		case "listmonk.get_campaign_preview", "listmonk.unschedule_campaign",
			"listmonk.start_campaign", "listmonk.pause_campaign",
			"listmonk.cancel_campaign", "listmonk.update_campaign", "listmonk.delete_campaign", "listmonk.get_campaign":
			input["campaignId"] = float64(1)
		case "listmonk.send_campaign_test":
			input["campaignId"] = float64(1)
			input["emails"] = []any{"a@example.com"}
		case "listmonk.schedule_campaign":
			input["campaignId"] = float64(1)
			input["sendAt"] = "2026-12-30T10:00:00Z"
		case "listmonk.get_campaign_analytics":
			input["type"] = "clicks"
			input["campaignIds"] = []any{float64(1)}
			input["from"] = "2026-01-01"
			input["to"] = "2026-12-31"
		}
		if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: action, Input: input, Credentials: listmonkTestCredentials(baseURL),
		}); err != nil {
			t.Errorf("%s: %v", action, err)
		}
	}
}

func TestListmonkInputCredentialAndUpstreamErrors(t *testing.T) {
	t.Parallel()

	executor, baseURL := newListmonkTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"message":"lm-token api-bot leaked"}`)
	})

	for _, req := range []contract.ExecuteRequest{
		{ActionID: "listmonk.get_subscriber", Credentials: listmonkTestCredentials(baseURL)},
		{ActionID: "listmonk.create_subscriber", Input: map[string]any{"email": "a@example.com"}, Credentials: listmonkTestCredentials(baseURL)},
		{ActionID: "listmonk.manage_subscriber_lists", Input: map[string]any{"action": "add", "subscriberIds": []any{1}, "targetListIds": []any{1}}, Credentials: listmonkTestCredentials(baseURL)},
	} {
		_, err := executor.Execute(context.Background(), req)
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "listmonk.get_profile", Credentials: `{"apiKey":"lm-token","apiUser":"api-bot"}`,
	})
	providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "listmonk.get_profile", Credentials: listmonkTestCredentials(baseURL),
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	derived := "token api-bot:lm-token"
	for _, secret := range []string{"lm-token", derived, base64.StdEncoding.EncodeToString([]byte(derived))} {
		if strings.Contains(err.Error(), secret) {
			t.Fatalf("secret %q leaked in %v", secret, err)
		}
	}
	if !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("error not redacted: %v", err)
	}
}
