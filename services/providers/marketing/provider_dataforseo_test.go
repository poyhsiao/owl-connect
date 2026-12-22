package marketing

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestDataForSeoActions(t *testing.T) {
	t.Parallel()
	errorStatus := false
	invalidJSON := false
	var lastMethod, lastPath, lastAuth string
	var lastBody any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastMethod, lastPath, lastAuth = r.Method, r.URL.Path, r.Header.Get("authorization")
		raw, _ := io.ReadAll(r.Body)
		lastBody = nil
		if len(raw) > 0 {
			_ = json.Unmarshal(raw, &lastBody)
		}
		if invalidJSON {
			_, _ = io.WriteString(w, `not json`)
			return
		}
		if errorStatus {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"status_code":40100,"status_message":"auth failed"}`)
			return
		}
		switch r.URL.Path {
		case "/v3/appendix/user_data":
			_, _ = io.WriteString(w, `{"status_code":20000,"tasks":[{"status_code":20000,"result":[{"login":"user@example.com","money":{"balance":10}}]}]}`)
		case "/v3/serp/google/organic/live/advanced":
			_, _ = io.WriteString(w, `{"status_code":20000,"tasks":[{"id":"t1","status_code":20000,"result":[{"keyword":"x"}],"cost":0.1}]}`)
		case "/v3/merchant/amazon/products/task_post":
			_, _ = io.WriteString(w, `{"status_code":20000,"cost":0.2,"tasks":[{"id":"t2","status_code":20100,"result":[],"path":["a","b"]}]}`)
		case "/v3/merchant/tasks_ready":
			_, _ = io.WriteString(w, `{"status_code":20000,"tasks":[{"status_code":20000,"result":[{"se":"amazon","se_type":"products"},{"se":"google","se_type":"organic"}]}]}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	executor := &dataForSeoExecutor{client: server.Client(), apiURL: server.URL + "/v3"}
	credentials := `{"login":"login","password":"password"}`
	ctx := context.Background()

	out, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "dataforseo.get_user_data", Input: map[string]any{}, Credentials: credentials})
	if err != nil {
		t.Fatalf("user data: %v", err)
	}
	if lastMethod != http.MethodGet || lastPath != "/v3/appendix/user_data" || lastAuth != "Basic bG9naW46cGFzc3dvcmQ=" {
		t.Fatalf("request = %s %s auth=%q", lastMethod, lastPath, lastAuth)
	}
	if out.(map[string]any)["login"] != "user@example.com" {
		t.Fatalf("out = %#v", out)
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "dataforseo.google_organic_live_advanced",
		Input:       map[string]any{"keyword": "golang", "locationCode": float64(2840), "depth": float64(10)},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("organic: %v", err)
	}
	if lastMethod != http.MethodPost {
		t.Fatalf("method = %s", lastMethod)
	}
	body := lastBody.([]any)[0].(map[string]any)
	if body["keyword"] != "golang" || body["location_code"] != float64(2840) || body["depth"] != float64(10) {
		t.Fatalf("body = %#v", body)
	}
	if out.(map[string]any)["task"].(map[string]any)["id"] != "t1" {
		t.Fatalf("out = %#v", out)
	}

	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "dataforseo.google_organic_live_advanced", Input: map[string]any{}, Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "dataforseo.google_organic_live_advanced", Input: map[string]any{"keyword": "x", "depth": "deep"}, Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "dataforseo.submit_amazon_products_task",
		Input:       map[string]any{"keyword": "shoes"},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("amazon products: %v", err)
	}
	task := out.(map[string]any)["task"].(map[string]any)
	if task["state"] != "running" || task["path"].([]any)[1] != "b" || out.(map[string]any)["cost"] != 0.2 {
		t.Fatalf("task = %#v out=%#v", task, out)
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "dataforseo.list_amazon_tasks_ready", Input: map[string]any{}, Credentials: credentials})
	if err != nil {
		t.Fatalf("tasks ready: %v", err)
	}
	if results := out.(map[string]any)["results"].([]any); len(results) != 1 {
		t.Fatalf("results = %#v", results)
	}

	errorStatus = true
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "dataforseo.get_user_data", Input: map[string]any{}, Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	errorStatus = false
	invalidJSON = true
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "dataforseo.get_user_data", Input: map[string]any{}, Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")
}

func TestDataForSeoIdentity(t *testing.T) {
	t.Parallel()
	status := http.StatusOK
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if status != http.StatusOK {
			w.WriteHeader(status)
			_, _ = io.WriteString(w, `{"status_code":40100,"status_message":"auth failed"}`)
			return
		}
		_, _ = io.WriteString(w, `{"status_code":20000,"tasks":[{"status_code":20000,"result":[{"login":"user@example.com"}]}]}`)
	}))
	t.Cleanup(server.Close)
	executor := &dataForSeoExecutor{client: server.Client(), apiURL: server.URL + "/v3"}
	credentials := `{"login":"login","password":"password"}`

	identity, err := executor.QueryIdentity(context.Background(), credentials)
	if err != nil || identity != "user@example.com" {
		t.Fatalf("identity = %q, %v", identity, err)
	}

	status = http.StatusUnauthorized
	_, err = executor.QueryIdentity(context.Background(), credentials)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
}

func TestDataForSEOActionRequests(t *testing.T) {
	t.Parallel()

	const (
		liveResponse  = `{"status_code":20000,"tasks":[{"id":"task-1","status_code":20000,"status_message":"Ok.","time":"2026-01-01 00:00:00 +00:00","cost":0.002,"result_count":2,"result":[{"keyword":"golang","items":[{"type":"organic"}]},{"keyword":"go"}]}]}`
		asyncResponse = `{"status_code":20000,"cost":0.05,"tasks":[{"id":"task-2","status_code":20100,"status_message":"Task Created.","time":"2026-01-01 00:00:00 +00:00","cost":0.01,"result_count":1,"path":["v3","merchant","amazon","asin","task_post"],"data":{"api":"merchant","asin":"B001"},"result":[{"asin":"B001","se":"amazon","se_type":"asin"}]}]}`
	)

	cases := []struct {
		action   string
		input    map[string]any
		method   string
		path     string
		body     map[string]any
		response string
		async    bool
	}{
		{
			action:   "get_amazon_products_task",
			input:    map[string]any{"id": "task-1"},
			method:   http.MethodGet,
			path:     "/merchant/amazon/products/task_get/advanced/task-1",
			response: asyncResponse,
			async:    true,
		},
		{
			action: "submit_amazon_asins_task",
			input: map[string]any{
				"asin": "B001", "locationCode": float64(2840), "languageCode": "en", "priority": float64(2),
				"depth": float64(10), "seDomain": "amazon.com", "tag": "t", "priceMin": float64(10),
				"priceMax": float64(20), "sortBy": "relevance", "department": "Books",
				"searchParam": "q=1", "maxCrawlPages": float64(3),
			},
			method: http.MethodPost,
			path:   "/merchant/amazon/asin/task_post",
			body: map[string]any{
				"asin": "B001", "priority": float64(2), "location_code": float64(2840), "language_code": "en",
				"se_domain": "amazon.com", "tag": "t", "depth": float64(10), "max_crawl_pages": float64(3),
				"department": "Books", "search_param": "q=1", "price_min": float64(10),
				"price_max": float64(20), "sort_by": "relevance",
			},
			response: asyncResponse,
			async:    true,
		},
		{
			action:   "get_amazon_asins_task",
			input:    map[string]any{"id": "task-1"},
			method:   http.MethodGet,
			path:     "/merchant/amazon/asin/task_get/advanced/task-1",
			response: asyncResponse,
			async:    true,
		},
		{
			action: "submit_amazon_sellers_task",
			input: map[string]any{
				"asin": "B002", "locationName": "United States", "languageName": "English",
			},
			method: http.MethodPost,
			path:   "/merchant/amazon/sellers/task_post",
			body: map[string]any{
				"asin": "B002", "location_name": "United States", "language_name": "English",
			},
			response: asyncResponse,
			async:    true,
		},
		{
			action:   "get_amazon_sellers_task",
			input:    map[string]any{"id": "task-1"},
			method:   http.MethodGet,
			path:     "/merchant/amazon/sellers/task_get/advanced/task-1",
			response: asyncResponse,
			async:    true,
		},
		{
			action: "google_ads_search_volume_live",
			input: map[string]any{
				"keywords": []any{"golang", "go"}, "locationCode": float64(2840), "languageCode": "en", "tag": "t",
			},
			method: http.MethodPost,
			path:   "/keywords_data/google_ads/search_volume/live",
			body: map[string]any{
				"keywords": []any{"golang", "go"}, "location_code": float64(2840), "language_code": "en", "tag": "t",
			},
			response: liveResponse,
		},
		{
			action: "google_keyword_suggestions_live",
			input: map[string]any{
				"keyword": "golang", "locationCode": float64(2840), "languageCode": "en",
				"limit": float64(5), "includeSeedKeyword": true, "tag": "t",
			},
			method: http.MethodPost,
			path:   "/dataforseo_labs/google/keyword_suggestions/live",
			body: map[string]any{
				"keyword": "golang", "location_code": float64(2840), "language_code": "en",
				"limit": float64(5), "include_seed_keyword": true, "tag": "t",
			},
			response: liveResponse,
		},
		{
			action: "google_keyword_overview_live",
			input: map[string]any{
				"keywords": []any{"alpha", "beta"}, "locationCode": float64(2840),
				"includeSerpInfo": true, "includeClickstreamData": false, "tag": "t",
			},
			method: http.MethodPost,
			path:   "/dataforseo_labs/google/keyword_overview/live",
			body: map[string]any{
				"keywords": []any{"alpha", "beta"}, "location_code": float64(2840),
				"include_serp_info": true, "include_clickstream_data": false, "tag": "t",
			},
			response: liveResponse,
		},
		{
			action: "google_keyword_ideas_live",
			input: map[string]any{
				"keywords": []any{"alpha"}, "locationCode": float64(2840),
				"closelyVariants": true, "ignoreSynonyms": false, "includeSerpInfo": true,
				"includeClickstreamData": true, "limit": float64(10), "offset": float64(1),
				"filters": []any{[]any{"rank", ">", float64(10)}}, "orderBy": []any{"rank,desc"},
				"tag": "t", "offsetToken": "tok",
			},
			method: http.MethodPost,
			path:   "/dataforseo_labs/google/keyword_ideas/live",
			body: map[string]any{
				"keywords": []any{"alpha"}, "location_code": float64(2840),
				"closely_variants": true, "ignore_synonyms": false, "include_serp_info": true,
				"include_clickstream_data": true, "offset_token": "tok", "limit": float64(10),
				"offset": float64(1), "filters": []any{[]any{"rank", ">", float64(10)}},
				"order_by": []any{"rank,desc"}, "tag": "t",
			},
			response: liveResponse,
		},
		{
			action: "google_keywords_for_site_live",
			input: map[string]any{
				"target": "example.com", "locationCode": float64(2840), "includeSerpInfo": true,
				"includeSubdomains": false, "includeClickstreamData": true,
				"limit": float64(10), "offsetToken": "tok",
			},
			method: http.MethodPost,
			path:   "/dataforseo_labs/google/keywords_for_site/live",
			body: map[string]any{
				"target": "example.com", "location_code": float64(2840), "include_serp_info": true,
				"include_subdomains": false, "include_clickstream_data": true,
				"offset_token": "tok", "limit": float64(10),
			},
			response: liveResponse,
		},
		{
			action: "google_serp_competitors_live",
			input: map[string]any{
				"keywords": []any{"alpha"}, "locationName": "United States",
				"includeSubdomains": true, "itemTypes": []any{"organic", "featured_snippet"}, "limit": float64(10),
			},
			method: http.MethodPost,
			path:   "/dataforseo_labs/google/serp_competitors/live",
			body: map[string]any{
				"keywords": []any{"alpha"}, "location_name": "United States",
				"include_subdomains": true, "item_types": []any{"organic", "featured_snippet"}, "limit": float64(10),
			},
			response: liveResponse,
		},
		{
			action: "google_domain_rank_overview_live",
			input: map[string]any{
				"target": "example.com", "locationCode": float64(2840), "ignoreSynonyms": true,
				"limit": float64(5), "offset": float64(2), "tag": "t",
			},
			method: http.MethodPost,
			path:   "/dataforseo_labs/google/domain_rank_overview/live",
			body: map[string]any{
				"target": "example.com", "location_code": float64(2840), "ignore_synonyms": true,
				"limit": float64(5), "offset": float64(2), "tag": "t",
			},
			response: liveResponse,
		},
		{
			action: "google_relevant_pages_live",
			input: map[string]any{
				"target": "example.com", "ignoreSynonyms": true, "includeClickstreamData": true,
				"limit": float64(10), "itemTypes": []any{"organic"}, "historicalSerpMode": "live",
			},
			method: http.MethodPost,
			path:   "/dataforseo_labs/google/relevant_pages/live",
			body: map[string]any{
				"target": "example.com", "ignore_synonyms": true, "include_clickstream_data": true,
				"historical_serp_mode": "live", "item_types": []any{"organic"}, "limit": float64(10),
			},
			response: liveResponse,
		},
		{
			action: "backlinks_summary_live",
			input: map[string]any{
				"target": "example.com", "backlinksStatusType": "live", "includeSubdomains": true,
				"internalListLimit": float64(50), "backlinksFilters": []any{[]any{"dofollow", true}},
			},
			method: http.MethodPost,
			path:   "/backlinks/summary/live",
			body: map[string]any{
				"target": "example.com", "backlinks_status_type": "live", "include_subdomains": true,
				"internal_list_limit": float64(50), "backlinks_filters": []any{[]any{"dofollow", true}},
			},
			response: liveResponse,
		},
		{
			action: "backlinks_list_live",
			input: map[string]any{
				"target": "example.com", "mode": "as_is", "customMode": map[string]any{"groupBy": "domain"},
				"searchAfterToken": "tok", "limit": float64(10), "offset": float64(5),
				"filters": []any{"rank", ">", float64(10)}, "orderBy": []any{"rank,desc"},
			},
			method: http.MethodPost,
			path:   "/backlinks/backlinks/live",
			body: map[string]any{
				"target": "example.com", "mode": "as_is", "search_after_token": "tok",
				"custom_mode": map[string]any{"groupBy": "domain"}, "limit": float64(10),
				"offset": float64(5), "filters": []any{"rank", ">", float64(10)},
				"order_by": []any{"rank,desc"},
			},
			response: liveResponse,
		},
		{
			action: "backlinks_referring_domains_live",
			input: map[string]any{
				"target": "example.com", "internalListLimit": float64(10),
				"backlinksFilters": []any{"x"}, "limit": float64(5),
			},
			method: http.MethodPost,
			path:   "/backlinks/referring_domains/live",
			body: map[string]any{
				"target": "example.com", "internal_list_limit": float64(10),
				"backlinks_filters": []any{"x"}, "limit": float64(5),
			},
			response: liveResponse,
		},
		{
			action: "backlinks_anchors_live",
			input: map[string]any{
				"target": "example.com", "rankScale": "one_hundred", "excludeInternalBacklinks": false,
			},
			method: http.MethodPost,
			path:   "/backlinks/anchors/live",
			body: map[string]any{
				"target": "example.com", "rank_scale": "one_hundred", "exclude_internal_backlinks": false,
			},
			response: liveResponse,
		},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var method, path, query, authorization, contentType string
			var gotBody any
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				method, path, query = r.Method, r.URL.Path, r.URL.RawQuery
				authorization = r.Header.Get("authorization")
				contentType = r.Header.Get("content-type")
				raw, _ := io.ReadAll(r.Body)
				gotBody = nil
				if len(raw) > 0 {
					_ = json.Unmarshal(raw, &gotBody)
				}
				_, _ = io.WriteString(w, tc.response)
			}))
			t.Cleanup(server.Close)

			executor := &dataForSeoExecutor{client: server.Client(), apiURL: server.URL + "/v3"}
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "dataforseo." + tc.action,
				Input:       tc.input,
				Credentials: `{"login":"login","password":"password"}`,
			})
			if err != nil {
				t.Fatalf("execute: %v", err)
			}

			if method != tc.method || path != "/v3"+tc.path || query != "" {
				t.Fatalf("request = %s %s?%s, want %s %s", method, path, query, tc.method, tc.path)
			}
			if authorization != "Basic bG9naW46cGFzc3dvcmQ=" || contentType != "application/json" {
				t.Fatalf("headers authorization=%q content-type=%q", authorization, contentType)
			}
			if tc.body == nil {
				if gotBody != nil {
					t.Fatalf("body = %#v, want none", gotBody)
				}
			} else if want := jsonRoundTrip(t, []any{tc.body}); !reflect.DeepEqual(gotBody, want) {
				t.Fatalf("body = %#v, want %#v", gotBody, want)
			}

			envelope, ok := out.(map[string]any)
			if !ok {
				t.Fatalf("out = %#v", out)
			}
			task, ok := envelope["task"].(map[string]any)
			if !ok {
				t.Fatalf("task = %#v", envelope["task"])
			}
			results, ok := envelope["results"].([]any)
			if !ok {
				t.Fatalf("results = %#v", envelope["results"])
			}
			if tc.async {
				if task["id"] != "task-2" || task["state"] != "running" || task["status_code"] != int64(20100) {
					t.Fatalf("task = %#v", task)
				}
				if len(task["path"].([]any)) != 5 || task["data"].(map[string]any)["asin"] != "B001" {
					t.Fatalf("task path/data = %#v", task)
				}
				if envelope["cost"] != float64(0.05) || len(envelope["errors"].([]any)) != 0 {
					t.Fatalf("cost/errors = %#v / %#v", envelope["cost"], envelope["errors"])
				}
				if len(results) != 1 || results[0].(map[string]any)["asin"] != "B001" {
					t.Fatalf("results = %#v", results)
				}
				return
			}
			if task["id"] != "task-1" || task["status_code"] != int64(20000) || task["result_count"] != int64(2) {
				t.Fatalf("task = %#v", task)
			}
			if len(results) != 2 || results[0].(map[string]any)["keyword"] != "golang" || results[1].(map[string]any)["keyword"] != "go" {
				t.Fatalf("results = %#v", results)
			}
		})
	}
}

func jsonRoundTrip(t *testing.T, value any) any {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var out any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	return out
}
