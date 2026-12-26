package marketing

import (
	"context"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func apolloTestExecutor(t *testing.T, handler http.HandlerFunc) *apolloExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewApolloExecutor()
	executor.client = server.Client()
	executor.baseURL = server.URL

	return executor
}

func apolloExecute(t *testing.T, executor *apolloExecutor, action string, input map[string]any, credentials string) (any, error) {
	t.Helper()

	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestApolloGetAPIUsageStats(t *testing.T) {
	t.Parallel()
	executor := apolloTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/usage_stats/api_usage_stats" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("x-api-key"); got != "secret" {
			t.Errorf("x-api-key = %q", got)
		}
		_, _ = io.WriteString(w, `{"team_id":"team-1","credits":{"used":5,"limit":100,"remaining":95},"endpoints":[{"name":"people"}],"usage_period_start":"2026-01-01","usage_period_end":"2026-02-01"}`)
	})

	out, err := apolloExecute(t, executor, "apollo.get_api_usage_stats", nil, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	usage := out.(map[string]any)["usage"].(map[string]any)
	if usage["teamId"] != "team-1" || usage["usagePeriodStart"] != "2026-01-01" {
		t.Fatalf("usage = %#v", usage)
	}
	credits := usage["credits"].(map[string]any)
	if credits["used"] != float64(5) || credits["limit"] != float64(100) || credits["remaining"] != float64(95) {
		t.Fatalf("credits = %#v", credits)
	}
	if endpoints := usage["endpoints"].([]any); len(endpoints) != 1 {
		t.Fatalf("endpoints = %#v", endpoints)
	}
}

func TestApolloSearchOrganizations(t *testing.T) {
	t.Parallel()
	executor := apolloTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/mixed_companies/search" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		query := r.URL.Query()
		if query.Get("page") != "2" || query.Get("per_page") != "25" {
			t.Errorf("paging = %v", query)
		}
		if query.Get("q_organization_name") != "Acme" {
			t.Errorf("name = %q", query.Get("q_organization_name"))
		}
		if ids := query["organization_ids[]"]; len(ids) != 2 || ids[0] != "o1" || ids[1] != "o2" {
			t.Errorf("ids = %v", ids)
		}
		if query.Get("revenue_range[min]") != "1000" {
			t.Errorf("revenue = %q", query.Get("revenue_range[min]"))
		}
		if _, has := query["organization_locations[]"]; has {
			t.Errorf("unexpected empty list: %v", query)
		}
		_, _ = io.WriteString(w, `{"organizations":[{"id":"o1"}],"pagination":{"page":2},"breadcrumbs":[{"label":"Acme"}]}`)
	})

	out, err := apolloExecute(t, executor, "apollo.search_organizations", map[string]any{
		"page": 2, "perPage": 25, "organizationName": "Acme",
		"organizationIds": []any{"o1", "o2"}, "organizationLocations": []any{},
		"organizationRevenueMin": 1000,
	}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	record := out.(map[string]any)
	if organizations := record["organizations"].([]any); len(organizations) != 1 {
		t.Fatalf("organizations = %#v", organizations)
	}
	if record["pagination"] == nil || record["breadcrumbs"] == nil {
		t.Fatalf("output = %#v", record)
	}
}

func TestApolloSearchPeople(t *testing.T) {
	t.Parallel()
	executor := apolloTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/mixed_people/api_search" {
			t.Errorf("path = %s", r.URL.Path)
		}
		query := r.URL.Query()
		if query.Get("include_similar_titles") != "true" || query.Get("q_keywords") != "engineer" {
			t.Errorf("query = %v", query)
		}
		if titles := query["person_titles[]"]; len(titles) != 2 {
			t.Errorf("titles = %v", titles)
		}
		_, _ = io.WriteString(w, `{"people":[{"id":"p1"}],"pagination":{"total":1}}`)
	})

	out, err := apolloExecute(t, executor, "apollo.search_people", map[string]any{
		"keywords": "engineer", "personTitles": []any{"CTO", "", "VP"}, "includeSimilarTitles": true,
	}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	record := out.(map[string]any)
	if people := record["people"].([]any); len(people) != 1 {
		t.Fatalf("people = %#v", people)
	}
	if record["pagination"] == nil {
		t.Fatalf("pagination missing: %#v", record)
	}
}

func TestApolloEnrich(t *testing.T) {
	t.Parallel()
	executor := apolloTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/organizations/enrich":
			if r.Method != http.MethodGet || r.URL.Query().Get("domain") != "example.com" {
				t.Errorf("request = %s %s", r.Method, r.URL)
			}
			_, _ = io.WriteString(w, `{"organization":{"id":"o1"}}`)
		case "/api/v1/people/match":
			if r.Method != http.MethodPost {
				t.Errorf("method = %s", r.Method)
			}
			query := r.URL.Query()
			if query.Get("email") != "ada@example.com" || query.Get("reveal_personal_emails") != "true" {
				t.Errorf("query = %v", query)
			}
			_, _ = io.WriteString(w, `{"person":{"id":"p1"}}`)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	})

	out, err := apolloExecute(t, executor, "apollo.enrich_organization", map[string]any{"domain": "example.com"}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("enrich_organization: %v", err)
	}
	if out.(map[string]any)["organization"].(map[string]any)["id"] != "o1" {
		t.Fatalf("output = %#v", out)
	}

	out, err = apolloExecute(t, executor, "apollo.enrich_person", map[string]any{
		"email": "ada@example.com", "revealPersonalEmails": true,
	}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("enrich_person: %v", err)
	}
	if out.(map[string]any)["person"].(map[string]any)["id"] != "p1" {
		t.Fatalf("output = %#v", out)
	}
}

func TestApolloInputErrors(t *testing.T) {
	t.Parallel()
	executor := apolloTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"apollo.enrich_organization", map[string]any{}},
		{"apollo.enrich_organization", map[string]any{"domain": " "}},
		{"apollo.search_organizations", map[string]any{"page": "two"}},
		{"apollo.search_people", map[string]any{"perPage": "many"}},
	} {
		_, err := apolloExecute(t, executor, test.action, test.input, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "apollo.unknown", Credentials: `{"apiKey":"secret"}`})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestApolloUpstreamErrors(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name   string
		status int
		body   string
		code   string
	}{
		{"rate limited", http.StatusTooManyRequests, `{"error":"slow down"}`, "rate_limited"},
		{"unauthorized", http.StatusUnauthorized, `{"error":"bad key"}`, "provider_error"},
		{"bad request", http.StatusBadRequest, `{"message":"bad filter"}`, "provider_error"},
		{"server error", http.StatusInternalServerError, ``, "provider_error"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := apolloTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})

			_, err := apolloExecute(t, executor, "apollo.search_people", nil, `{"apiKey":"secret"}`)
			providertest.AssertRuntimeCode(t, err, test.code)
		})
	}

	t.Run("non-object payload", func(t *testing.T) {
		t.Parallel()
		executor := apolloTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, `[]`)
		})

		_, err := apolloExecute(t, executor, "apollo.search_people", nil, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, "provider_error")
	})
}

func TestApolloCredentialErrors(t *testing.T) {
	t.Parallel()
	executor := apolloTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":"  "}`} {
		_, err := apolloExecute(t, executor, "apollo.get_api_usage_stats", nil, credentials)
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}
