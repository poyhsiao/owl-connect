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

const lemlistTestCredentials = `{"apiKey":"lemlist-secret"}`

func newLemlistTestExecutor(t *testing.T, handler http.HandlerFunc) *lemlistExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewLemlistExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestLemlistGetTeamAndCampaigns(t *testing.T) {
	t.Parallel()

	executor := newLemlistTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if got, want := r.Header.Get("authorization"), "Basic "+lemlistBasic("lemlist-secret"); got != want {
			t.Errorf("authorization=%q want %q", got, want)
		}
		switch r.URL.Path {
		case "/team":
			_, _ = io.WriteString(w, `{"_id":"team-1","name":"Growth"}`)
		case "/campaigns":
			if r.URL.Query().Get("version") != "v2" || r.URL.Query().Get("limit") != "10" {
				t.Errorf("query=%v", r.URL.Query())
			}
			_, _ = io.WriteString(w, `[{"_id":"camp-1","name":"Outbound"}]`)
		case "/campaigns/camp-1":
			_, _ = io.WriteString(w, `{"_id":"camp-1","name":"Outbound"}`)
		case "/campaigns/camp-1/leads/":
			if r.URL.Query().Get("state") != "sent" {
				t.Errorf("query=%v", r.URL.Query())
			}
			_, _ = io.WriteString(w, `[{"_id":"lead-1","email":"a@example.com"}]`)
		default:
			t.Errorf("unexpected path %q", r.URL.Path)
		}
	})

	for _, action := range []string{"lemlist.get_team", "lemlist.list_campaigns", "lemlist.get_campaign", "lemlist.list_campaign_leads"} {
		input := map[string]any{}
		switch action {
		case "lemlist.list_campaigns":
			input["limit"] = float64(10)
		case "lemlist.get_campaign", "lemlist.list_campaign_leads":
			input["campaignId"] = "camp-1"
		}
		if action == "lemlist.list_campaign_leads" {
			input["state"] = "sent"
		}
		if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: action, Input: input, Credentials: lemlistTestCredentials,
		}); err != nil {
			t.Errorf("%s: %v", action, err)
		}
	}
}

func TestLemlistValidationCredentialAndUpstreamErrors(t *testing.T) {
	t.Parallel()

	executor := newLemlistTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"message":"bad key lemlist-secret"}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "lemlist.get_campaign", Input: map[string]any{}, Credentials: lemlistTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "lemlist.list_campaigns", Credentials: `{}`,
	})
	providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "lemlist.list_campaigns", Credentials: lemlistTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "lemlist-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("error not redacted: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "lemlist.unknown", Credentials: lemlistTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}
