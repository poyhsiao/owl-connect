package marketing

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const spyfuTestCredentials = `{"apiKey":"spyfu-secret"}`

func newSpyfuTestExecutor(t *testing.T, handler http.HandlerFunc) *spyfuExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSpyfuExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestSpyfuActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action, method, path, query, response string
		input                                 map[string]any
	}{
		{"spyfu.get_monthly_usage", http.MethodGet, "/apis/accounts_api/v2/usage/month/2024-05", "api_key=spyfu-secret", `[{"calls":10}]`, map[string]any{"usageMonth": "2024-05"}},
		{"spyfu.get_usage_breakdown", http.MethodGet, "/apis/accounts_api/v2/usage/month/2024-05/daily", "", `[{"calls":2}]`, map[string]any{"usageMonth": "2024-05", "breakdownType": "daily"}},
		{"spyfu.get_latest_domain_stats", http.MethodGet, "/apis/domain_stats_api/v2/getLatestDomainStats", "domain=example.com", `{"results":[{"domain":"example.com"}]}`, map[string]any{"domain": "example.com"}},
		{"spyfu.get_bulk_domain_stats", http.MethodGet, "/apis/domain_stats_api/v2/getBulkDomainStats", "domains=a.com%2Cb.com", `{"results":[]}`, map[string]any{"domains": []any{"a.com", "b.com"}, "showOnlyLatest": true}},
		{"spyfu.find_matching_domains", http.MethodGet, "/apis/domain_stats_api/v2/getMatchingDomains", "query=shoes", `{"results":[]}`, map[string]any{"query": "shoes"}},
		{"spyfu.get_seo_keywords", http.MethodGet, "/apis/serp_api/v2/seo/getSeoKeywords", "query=shoes", `{"results":[]}`, map[string]any{"query": "shoes", "searchType": "domain"}},
		{"spyfu.get_top_pages", http.MethodGet, "/apis/serp_api/v2/seo/getTopPages", "query=example.com", `{"results":[]}`, map[string]any{"query": "example.com", "searchType": "domain"}},
		{"spyfu.get_serp_analysis", http.MethodGet, "/apis/serp_api/v2/seo/getSerpAnalysisKeywords", "keyword=shoes", `{"results":[]}`, map[string]any{"keyword": "shoes"}},
		{"spyfu.get_live_seo_stats", http.MethodGet, "/apis/serp_api/v2/seo/getLiveSeoStats", "query=example.com", `{"domain":"example.com","totalOrganicResults":5}`, map[string]any{"query": "example.com"}},
		{"spyfu.get_domain_ranking_history", http.MethodGet, "/apis/organic_history_api/v2/historic/getHistoricRankingsForDomain", "domain=example.com", `{"results":[],"totalVolume":9}`, map[string]any{"domain": "example.com", "startMonth": "2024-01", "endMonth": "2024-05"}},
		{"spyfu.get_keyword_domain_rankings", http.MethodGet, "/apis/organic_history_api/v2/historic/getHistoricRankingsForKeywordOnDomains", "keyword=shoes", `{"results":[]}`, map[string]any{"keyword": "shoes", "domains": []any{"a.com"}}},
		{"spyfu.get_domain_keyword_rankings", http.MethodGet, "/apis/organic_history_api/v2/historic/getHistoricRankingsForDomainOnKeywords", "domain=example.com", `{"results":[]}`, map[string]any{"domain": "example.com", "keywords": []any{"shoes"}}},
		{"spyfu.get_competitors", http.MethodGet, "/apis/competitors_api/v2/seo/getTopCompetitors", "domain=example.com", `{"results":[]}`, map[string]any{"domain": "example.com", "competitorType": "seo"}},
		{"spyfu.get_competing_keywords", http.MethodGet, "/apis/keyword_api/v2/kombat/getCompetingSeoKeywords", "isIntersection=true", `{"results":[]}`, map[string]any{"keywordType": "seo", "includedDomains": []any{"a.com"}, "isIntersection": true}},
		{"spyfu.get_keyword_information", http.MethodPost, "/apis/keyword_api/v2/related/getKeywordInformation", "", `{"results":[]}`, map[string]any{"keywords": []any{"shoes"}}},
		{"spyfu.get_keyword_expansions", http.MethodGet, "/apis/keyword_api/v2/related/getKeywordExpansions", "query=shoes", `{"results":[]}`, map[string]any{"query": "shoes", "keywordSearchType": "broad"}},
		{"spyfu.get_ppc_keywords", http.MethodGet, "/apis/serp_api/v2/ppc/getPaidSerps", "query=shoes", `{"results":[]}`, map[string]any{"query": "shoes", "searchType": "current_ads"}},
		{"spyfu.get_domain_ad_history", http.MethodGet, "/apis/cloud_ad_history_api/v2/domain/getDomainAdHistoryByDate", "domain=example.com", `{"results":[],"hasMoreResults":false}`, map[string]any{"domain": "example.com"}},
		{"spyfu.get_keyword_ad_history", http.MethodGet, "/apis/cloud_ad_history_api/v2/term/getTermAdHistory", "term=shoes", `{"results":[]}`, map[string]any{"term": "shoes"}},
		{"spyfu.get_keyword_ad_history_with_stats", http.MethodGet, "/apis/cloud_ad_history_api/v2/term/getTermAdHistoryWithStats", "term=shoes", `{"domains":[],"topAds":[]}`, map[string]any{"term": "shoes"}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newSpyfuTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.Path != tc.path {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, tc.method, tc.path)
				}
				if !strings.Contains(r.URL.RawQuery, "api_key=spyfu-secret") {
					t.Errorf("query = %q, missing api_key", r.URL.RawQuery)
				}
				if tc.query != "" && !strings.Contains(r.URL.RawQuery, tc.query) {
					t.Errorf("query = %q, want %q", r.URL.RawQuery, tc.query)
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: spyfuTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if out == nil {
				t.Fatalf("output = nil")
			}
		})
	}
}

func TestSpyfuCombinedCompetitorsAndValidation(t *testing.T) {
	t.Parallel()
	executor := newSpyfuTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("api_key") != "spyfu-secret" {
			t.Errorf("api_key = %q", r.URL.Query().Get("api_key"))
		}
		_, _ = w.Write([]byte(`{"combinedCompetitors":[{"domain":"a.com"}],"ppcCompetitors":[],"seoCompetitors":[],"resultCount":1}`))
	})
	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "spyfu.get_competitors", Credentials: spyfuTestCredentials,
		Input: map[string]any{"domain": "example.com", "competitorType": "combined"},
	})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if out.(map[string]any)["competitorType"] != "combined" {
		t.Fatalf("output = %v", out)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "spyfu.get_seo_keywords", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "spyfu.get_seo_keywords", Credentials: spyfuTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "spyfu.unknown", Credentials: spyfuTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}

func TestSpyfuUpstreamErrorRedaction(t *testing.T) {
	t.Parallel()
	executor := newSpyfuTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"AuthenticationFailed":["spyfu-secret rejected"]}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "spyfu.get_monthly_usage", Credentials: spyfuTestCredentials,
		Input: map[string]any{"usageMonth": "2024-05"},
	})
	if err == nil || strings.Contains(err.Error(), "spyfu-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("expected redacted upstream error, got %v", err)
	}
}
