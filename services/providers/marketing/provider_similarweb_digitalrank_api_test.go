package marketing

import (
	"app/services/contract"
	"app/services/providers/providertest"
	"context"
	"io"
	"net/http"
	"testing"
)

func similarwebTestExecutor(t *testing.T, handler http.HandlerFunc) *similarwebExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSimilarwebExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestSimilarwebExecutorSubscriptionStatus(t *testing.T) {
	t.Parallel()
	executor := similarwebTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/user-capabilities" {
			t.Errorf("path = %s", r.URL.Path)
		}
		_, _ = io.WriteString(w, `{"data":{"allowance":1000,"user_remaining":900}}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "similarweb_digitalrank_api.get_subscription_status",
		Credentials: `{"apiKey":"secret"}`,
	})
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if out.(map[string]any)["allowance"] != 1000 || out.(map[string]any)["userRemaining"] != 900 {
		t.Fatalf("output = %#v", out)
	}
}

func TestSimilarwebExecutorTopSites(t *testing.T) {
	t.Parallel()
	executor := similarwebTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.EscapedPath() != "/v4/website/%24All/topsites/total" {
			t.Errorf("path = %s", r.URL.Path)
		}
		query := r.URL.Query()
		if query.Get("country") != "tw" || query.Get("limit") != "5" || query.Get("format") != "json" {
			t.Errorf("query = %#v", query)
		}
		if query.Get("start_date") != "2026-01" || query.Get("end_date") != "2026-01" {
			t.Errorf("dates = %#v", query)
		}
		_, _ = io.WriteString(w, `{"top_sites":[{"rank":1,"domain":"example.com"}],"meta":{"status":"ok"}}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "similarweb_digitalrank_api.get_similar_rank_top_sites",
		Input:       map[string]any{"country": "TW", "limit": float64(5), "startDate": "2026-01"},
		Credentials: `{"apiKey":"secret"}`,
	})
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	site := out.(map[string]any)["topSites"].([]any)[0].(map[string]any)
	if site["rank"] != 1 || site["domain"] != "example.com" {
		t.Fatalf("site = %#v", site)
	}
}

func TestSimilarwebExecutorRankTracker(t *testing.T) {
	t.Parallel()
	executor := similarwebTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"campaigns":[{"campaign_id":"c1","campaign_name":"Main","main_domain":"example.com","tags":["a"],"competitors":["other.com"],"scraping_configurations":[{"id":"s1","device":"desktop","search_engine":"google"}]}]}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "similarweb_digitalrank_api.get_rank_tracker_describe",
		Credentials: `{"apiKey":"secret"}`,
	})
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	campaign := out.(map[string]any)["campaigns"].([]any)[0].(map[string]any)
	if campaign["campaignId"] != "c1" || campaign["mainDomain"] != "example.com" {
		t.Fatalf("campaign = %#v", campaign)
	}
}

func TestSimilarwebExecutorInputValidation(t *testing.T) {
	t.Parallel()
	executor := similarwebTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, input := range []map[string]any{
		{"limit": float64(0)},
		{"offset": float64(-1)},
		{"startDate": "2026/01"},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "similarweb_digitalrank_api.get_similar_rank_top_sites",
			Input:       input,
			Credentials: `{"apiKey":"secret"}`,
		})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "similarweb_digitalrank_api.unknown", Credentials: `{"apiKey":"secret"}`})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestSimilarwebExecutorUpstreamErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		status int
		body   string
		code   string
	}{
		{"rate limited", http.StatusTooManyRequests, `{"error":"quota"}`, "rate_limited"},
		{"unauthorized", http.StatusUnauthorized, `{"error":"bad key"}`, "provider_error"},
		{"bad request", http.StatusBadRequest, `{"meta":{"error":"bad params"}}`, "provider_error"},
		{"server error", http.StatusInternalServerError, `boom`, "provider_error"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := similarwebTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})

			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "similarweb_digitalrank_api.get_subscription_status",
				Credentials: `{"apiKey":"secret"}`,
			})
			providertest.AssertRuntimeCode(t, err, test.code)
		})
	}
}

func TestSimilarwebExecutorCredentialValidation(t *testing.T) {
	t.Parallel()
	executor := similarwebTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "similarweb_digitalrank_api.get_subscription_status",
			Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}
