package marketing

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestHeyreachActionsAndValidation(t *testing.T) {
	t.Parallel()
	const secret = "heyreach-secret"
	seen := map[string]bool{}
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("X-API-KEY"); got != secret {
			t.Errorf("x-api-key = %q", got)
		}
		seen[r.URL.Path] = true
		switch r.URL.Path {
		case "/campaign/GetById":
			_, _ = w.Write([]byte(`{"id":12,"name":"Campaign"}`))
		case "/lead/GetLead":
			_, _ = w.Write([]byte(`{"data":{"profileUrl":"https://linkedin.com/in/a"}}`))
		case "/lead/GetTags":
			_, _ = w.Write([]byte(`{"data":["vip","lead"]}`))
		case "/auth/CheckApiKey":
			_, _ = w.Write([]byte(`{}`))
		default:
			_, _ = w.Write([]byte(`{"data":{"items":[{"id":1}],"totalCount":1}}`))
		}
	})
	executor := NewHeyreachExecutor()
	executor.baseURL = server.URL
	creds := `{"apiKey":"` + secret + `"}`

	cases := []struct {
		action string
		input  map[string]any
		path   string
	}{
		{"heyreach.list_campaigns", map[string]any{"offset": 0, "limit": 10, "statuses": []any{"ACTIVE"}}, "/campaign/GetAll"},
		{"heyreach.get_campaign", map[string]any{"campaignId": 12}, "/campaign/GetById"},
		{"heyreach.list_lists", map[string]any{}, "/list/GetAll"},
		{"heyreach.create_empty_list", map[string]any{"name": "Prospects"}, "/list/CreateEmptyList"},
		{"heyreach.list_leads", map[string]any{"listId": 3}, "/list/GetLeadsFromList"},
		{"heyreach.get_lead", map[string]any{"profileUrl": "https://linkedin.com/in/a"}, "/lead/GetLead"},
		{"heyreach.get_lead_tags", map[string]any{"profileUrl": "https://linkedin.com/in/a"}, "/lead/GetTags"},
		{"heyreach.list_linkedin_accounts", map[string]any{}, "/li_account/GetAll"},
		{"heyreach.get_overall_stats", map[string]any{"campaignIds": []any{1}}, "/stats/GetOverallStats"},
		{"heyreach.get_overall_stats_by_campaign", map[string]any{}, "/stats/GetOverallStatsByCampaign"},
	}
	for _, tc := range cases {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: creds, Input: tc.input,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if out == nil || !seen[tc.path] {
			t.Errorf("%s did not reach %s", tc.action, tc.path)
		}
	}
	if len(seen) != len(cases) {
		t.Fatalf("seen = %v", seen)
	}

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"heyreach.get_campaign", map[string]any{"campaignId": "bad"}},
		{"heyreach.list_leads", map[string]any{}},
		{"heyreach.get_lead", map[string]any{"profileUrl": ""}},
		{"heyreach.get_lead_tags", map[string]any{}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: creds, Input: tc.input,
		})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "heyreach.list_lists"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "heyreach.unknown", Credentials: creds})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestHeyreachErrorMappingAndRedaction(t *testing.T) {
	t.Parallel()
	const secret = "heyreach-echo-key"
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"message":"Invalid key ` + secret + `"}`))
	})
	executor := NewHeyreachExecutor()
	executor.baseURL = server.URL
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "heyreach.list_lists", Credentials: `{"apiKey":"` + secret + `"}`,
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
		ActionID: "heyreach.list_lists", Credentials: `{"apiKey":"` + secret + `"}`,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
