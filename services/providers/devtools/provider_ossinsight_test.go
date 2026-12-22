package devtools

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestOssinsightExecutorCoversEveryAction(t *testing.T) {
	t.Parallel()
	actions := catalogActionIDs(t, "ossinsight")
	if len(actions) != len(ossinsightActionTable) {
		t.Fatalf(
			"actions = %d, table entries = %d",
			len(actions),
			len(ossinsightActionTable),
		)
	}
	for _, id := range actions {
		if _, ok := ossinsightActionTable[id]; !ok {
			t.Fatalf("action %s has no table entry", id)
		}
	}
}

// catalogActionIDs reads the generated metadata next to services/catalog
// without importing the services package, which would cycle back here.
func catalogActionIDs(t *testing.T, service string) []string {
	t.Helper()

	raw, err := os.ReadFile(filepath.Join("..", "..", "catalog", service+".json"))
	if err != nil {
		t.Fatalf("read %s metadata: %v", service, err)
	}
	var metadata struct {
		Actions []struct {
			ID string `json:"id"`
		} `json:"actions"`
	}
	if err := json.Unmarshal(raw, &metadata); err != nil {
		t.Fatalf("parse %s metadata: %v", service, err)
	}
	ids := make([]string, 0, len(metadata.Actions))
	for _, action := range metadata.Actions {
		ids = append(ids, action.ID)
	}

	return ids
}

func TestOssinsightExecutorRequestsAndNormalizes(t *testing.T) {
	t.Parallel()
	type request struct {
		path  string
		query string
	}
	var requests []request
	status := http.StatusOK
	body := ""
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, request{path: r.URL.EscapedPath(), query: r.URL.RawQuery})
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})

	executor := NewOssinsightExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	ctx := context.Background()

	sqlResponse := func(rows string) string {
		return `{"type":"sql_endpoint","data":{"columns":[{"col":"id","data_type":"varchar","nullable":false}],"rows":` + rows + `,"result":{"code":0,"message":"ok","start_ms":1000,"end_ms":1500,"latency":"0.5s","row_count":1,"row_affect":0,"limit":100}}}`
	}

	cases := []struct {
		action  string
		input   map[string]any
		rows    string
		key     string
		rowKey  string
		rowWant any
		query   string
		path    string
	}{
		{
			"ossinsight.list_collections",
			nil,
			`[{"id":"1","name":"AI"}]`,
			"collections",
			"name",
			"AI",
			"",
			"/collections/",
		},
		{
			"ossinsight.list_hot_collections",
			nil,
			`[{"id":"1","name":"AI","repos":10,"repo_id":"2","repo_name":"o/r","repo_current_period_rank":1,"repo_past_period_rank":2,"repo_rank_changes":-1}]`,
			"collections",
			"repo_name",
			"o/r",
			"",
			"/collections/hot/",
		},
		{
			"ossinsight.list_collection_repos",
			map[string]any{"collection_id": float64(42)},
			`[{"repo_id":"2","repo_name":"o/r"}]`,
			"repositories",
			"repo_name",
			"o/r",
			"",
			"/collections/42/repos/",
		},
		{
			"ossinsight.rank_collection_repos_by_stars",
			map[string]any{"collection_id": "a b", "period": "past_7_days"},
			`[{"repo_id":"2","repo_name":"o/r","current_period_growth":1,"current_period_rank":2,"past_period_growth":3,"past_period_rank":4,"growth_pop":5.5,"rank_pop":6,"total":7}]`,
			"rankings",
			"total",
			7,
			"period=past_7_days",
			"/collections/a%20b/ranking_by_stars/",
		},
		{
			"ossinsight.rank_collection_repos_by_pull_requests",
			map[string]any{"collection_id": "1"},
			`[{"repo_id":"2","repo_name":"o/r","current_period_growth":1,"current_period_rank":2,"past_period_growth":3,"past_period_rank":4,"growth_pop":5.5,"rank_pop":6,"total":7}]`,
			"rankings",
			"rank_pop",
			6,
			"period=past_28_days",
			"/collections/1/ranking_by_prs/",
		},
		{
			"ossinsight.rank_collection_repos_by_issues",
			map[string]any{"collection_id": "1"},
			`[{"repo_id":"2","repo_name":"o/r","current_period_growth":1,"current_period_rank":2,"past_period_growth":3,"past_period_rank":4,"growth_pop":5.5,"rank_pop":6,"total":7}]`,
			"rankings",
			"growth_pop",
			5.5,
			"period=past_28_days",
			"/collections/1/ranking_by_issues/",
		},
		{
			"ossinsight.list_trending_repos",
			map[string]any{"period": "past_week", "language": "Go"},
			`[{"repo_id":"2","repo_name":"o/r","primary_language":"Go","description":null,"stars":5,"forks":1,"pull_requests":2,"pushes":3,"total_score":9.5,"contributor_logins":"a, b","collection_names":"X"}]`,
			"repositories",
			"contributor_logins",
			[]string{"a", "b"},
			"language=Go&period=past_week",
			"/trends/repos/",
		},
		{
			"ossinsight.list_issue_creators",
			map[string]any{"owner": "o", "repo": "r"},
			`[{"id":"1","login":"l","name":null,"issues":2,"first_issue_opened_at":null}]`,
			"creators",
			"login",
			"l",
			"exclude_bots=true&page=1&page_size=30&sort=issues-desc",
			"/repos/o/r/issue_creators/",
		},
		{
			"ossinsight.list_issue_creator_countries",
			map[string]any{
				"owner":           "o",
				"repo":            "r",
				"exclude_unknown": false,
				"from":            "2024-01-01",
				"to":              "2024-02-01",
			},
			`[{"country_code":"TW","issue_creators":3,"percentage":0.5}]`,
			"countries",
			"issue_creators",
			3,
			"exclude_unknown=false&from=2024-01-01&to=2024-02-01",
			"/repos/o/r/issue_creators/countries/",
		},
		{
			"ossinsight.list_issue_creator_organizations",
			map[string]any{"owner": "o", "repo": "r"},
			`[{"org_name":"acme","issue_creators":3,"percentage":0.5}]`,
			"organizations",
			"org_name",
			"acme",
			"exclude_unknown=true&from=2000-01-01&to=2099-01-01",
			"/repos/o/r/issue_creators/organizations/",
		},
		{
			"ossinsight.get_issue_creators_history",
			map[string]any{"owner": "o", "repo": "r", "per": "week"},
			`[{"date":"2024-01-01","issue_creators":3}]`,
			"history",
			"issue_creators",
			3,
			"from=2000-01-01&per=week&to=2099-01-01",
			"/repos/o/r/issue_creators/history/",
		},
		{
			"ossinsight.list_pull_request_creators",
			map[string]any{
				"owner":        "o",
				"repo":         "r",
				"sort":         "prs-asc",
				"exclude_bots": false,
				"page":         float64(2),
				"page_size":    float64(10),
			},
			`[{"id":"1","login":"l","name":null,"prs":2,"first_pr_opened_at":null,"first_pr_merged_at":null}]`,
			"creators",
			"prs",
			2,
			"exclude_bots=false&page=2&page_size=10&sort=prs-asc",
			"/repos/o/r/pull_request_creators/",
		},
		{
			"ossinsight.list_pull_request_creator_countries",
			map[string]any{"owner": "o", "repo": "r"},
			`[{"country_code":"TW","pull_request_creators":2,"percentage":0.4}]`,
			"countries",
			"pull_request_creators",
			2,
			"exclude_unknown=true&from=2000-01-01&to=2099-01-01",
			"/repos/o/r/pull_request_creators/countries/",
		},
		{
			"ossinsight.list_pull_request_creator_organizations",
			map[string]any{"owner": "o", "repo": "r"},
			`[{"org_name":"acme","pull_request_creators":2,"percentage":0.4}]`,
			"organizations",
			"percentage",
			0.4,
			"exclude_unknown=true&from=2000-01-01&to=2099-01-01",
			"/repos/o/r/pull_request_creators/organizations/",
		},
		{
			"ossinsight.get_pull_request_creators_history",
			map[string]any{"owner": "o", "repo": "r"},
			`[{"date":"2024-01-01","pull_request_creators":3}]`,
			"history",
			"pull_request_creators",
			3,
			"from=2000-01-01&per=month&to=2099-01-01",
			"/repos/o/r/pull_request_creators/history/",
		},
		{
			"ossinsight.list_stargazer_countries",
			map[string]any{"owner": "o", "repo": "r"},
			`[{"country_code":"TW","stargazers":4,"percentage":0.6}]`,
			"countries",
			"stargazers",
			4,
			"exclude_unknown=true&from=2000-01-01&to=2099-01-01",
			"/repos/o/r/stargazers/countries/",
		},
		{
			"ossinsight.list_stargazer_organizations",
			map[string]any{"owner": "o", "repo": "r"},
			`[{"org_name":"acme","stargazers":4,"percentage":0.6}]`,
			"organizations",
			"stargazers",
			4,
			"exclude_unknown=true&from=2000-01-01&to=2099-01-01",
			"/repos/o/r/stargazers/organizations/",
		},
		{
			"ossinsight.get_stargazers_history",
			map[string]any{"owner": "o", "repo": "r"},
			`[{"date":"2024-01-01","stargazers":4}]`,
			"history",
			"stargazers",
			4,
			"from=2000-01-01&per=month&to=2099-01-01",
			"/repos/o/r/stargazers/history/",
		},
	}
	for _, tc := range cases {
		requests = nil
		status, body = http.StatusOK, sqlResponse(tc.rows)
		out, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: tc.action, Input: tc.input})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		result := out.(map[string]any)
		rows := result[tc.key].([]any)
		if len(rows) != 1 {
			t.Fatalf("%s rows = %#v", tc.action, result[tc.key])
		}
		if got := rows[0].(map[string]any)[tc.rowKey]; !reflect.DeepEqual(got, tc.rowWant) {
			t.Fatalf("%s %s = %#v, want %#v", tc.action, tc.rowKey, got, tc.rowWant)
		}
		metadata := result["metadata"].(map[string]any)
		if metadata["result"] == nil || metadata["columns"] == nil {
			t.Fatalf("%s metadata = %#v", tc.action, metadata)
		}
		if len(requests) != 1 || requests[0].path != tc.path || requests[0].query != tc.query {
			t.Fatalf("%s request = %#v, want %s?%s", tc.action, requests, tc.path, tc.query)
		}
	}

	// Errors: unknown action, invalid input, and upstream status mapping.
	_, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "ossinsight.missing"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
	for _, input := range []map[string]any{
		{"repo": "r"},
		{"owner": "o", "repo": "r", "page": float64(0)},
		{"owner": "o", "repo": "r", "page": 1.5},
		{"owner": "o", "repo": "r", "exclude_bots": "yes"},
		{"collection_id": true},
	} {
		action := "ossinsight.list_issue_creators"
		if _, ok := input["collection_id"]; ok {
			action = "ossinsight.list_collection_repos"
		}
		_, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: action, Input: input})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	for _, tc := range []struct {
		status int
		body   string
		code   string
	}{
		{http.StatusTooManyRequests, `{"message":"slow down"}`, "rate_limited"},
		{http.StatusUnauthorized, `{"error":"nope"}`, "provider_error"},
		{http.StatusForbidden, `{"errorMessage":"nope"}`, "provider_error"},
		{http.StatusNotFound, `{"message":"missing"}`, "provider_error"},
		{http.StatusInternalServerError, `boom`, "provider_error"},
	} {
		status, body = tc.status, tc.body
		_, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "ossinsight.list_collections"})
		providertest.AssertRuntimeCode(t, err, tc.code)
		var runtimeError *contract.RuntimeError
		if !errors.As(err, &runtimeError) {
			t.Fatalf("status %d error = %v", tc.status, err)
		}
		wantStatus := tc.status
		switch {
		case tc.status == http.StatusUnauthorized || tc.status == http.StatusForbidden || tc.status >= 500:
			wantStatus = http.StatusBadGateway
		case tc.status == http.StatusNotFound:
			wantStatus = http.StatusBadRequest
		case tc.status == http.StatusTooManyRequests:
			wantStatus = http.StatusTooManyRequests
		}
		if runtimeError.Status != wantStatus {
			t.Fatalf("status %d mapped to %d, want %d", tc.status, runtimeError.Status, wantStatus)
		}
	}

	status, body = http.StatusOK, `{"type":"other","data":{}}`
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "ossinsight.list_collections"})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	status, body = http.StatusOK, `{"type":"sql_endpoint","data":{"columns":[],"rows":[],"result":{}}}`
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "ossinsight.list_collections"})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	status, body = http.StatusOK, sqlResponse(
		`[{"country_code":"TW","stargazers":"many","percentage":0.5}]`,
	)
	_, err = executor.Execute(
		ctx,
		contract.ExecuteRequest{
			ActionID: "ossinsight.list_stargazer_countries",
			Input:    map[string]any{"owner": "o", "repo": "r"},
		},
	)
	providertest.AssertRuntimeCode(t, err, "provider_error")

	status, body = http.StatusOK, "not json"
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "ossinsight.list_collections"})
	providertest.AssertRuntimeCode(t, err, "provider_error")
}
