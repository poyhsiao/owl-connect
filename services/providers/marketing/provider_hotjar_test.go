package marketing

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"testing"

	"app/services/contract"
	"app/services/providers"
	"app/services/providers/providertest"
)

const hotjarTestCredentials = `{"clientId":"client","clientSecret":"secret"}`

// newHotjarTestExecutor serves the token endpoint itself and delegates every
// other path to api, so each action test also exercises the real token form.
func newHotjarTestExecutor(t *testing.T, tokenStatus int, api http.HandlerFunc) *hotjarExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == hotjarTokenPath {
			if r.Method != http.MethodPost {
				t.Errorf("token method = %s", r.Method)
			}
			if err := r.ParseForm(); err != nil {
				t.Errorf("token form: %v", err)
			}
			if got := r.PostForm.Encode(); got != "client_id=client&client_secret=secret&grant_type=client_credentials" {
				t.Errorf("token form = %q", got)
			}
			if r.Header.Get("content-type") != "application/x-www-form-urlencoded" {
				t.Errorf("token content-type = %q", r.Header.Get("content-type"))
			}
			if tokenStatus != http.StatusOK {
				w.WriteHeader(tokenStatus)
				_, _ = io.WriteString(w, `{"error":"invalid_client","error_description":"bad client"}`)
				return
			}
			_, _ = io.WriteString(w, `{"access_token":"token"}`)
			return
		}
		api(w, r)
	})

	return &hotjarExecutor{client: server.Client(), apiURL: server.URL, tokenURL: server.URL + hotjarTokenPath}
}

func TestHotjarListSurveys(t *testing.T) {
	t.Parallel()
	executor := newHotjarTestExecutor(t, http.StatusOK, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("method = %s", r.Method)
		}
		if r.URL.Path != "/v1/sites/site-1/surveys" {
			t.Errorf("path = %q", r.URL.Path)
		}
		query := r.URL.Query()
		if query.Get("limit") != "100" || query.Get("cursor") != "c1" || query.Get("with_questions") != "true" {
			t.Errorf("query = %v", query)
		}
		if r.Header.Get("authorization") != "Bearer token" || r.Header.Get("accept") != "application/json" {
			t.Errorf("headers = %v", r.Header)
		}
		_, _ = io.WriteString(w, `{"results":[{"id":"s1","name":"One"}],"next_cursor":"c2"}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "hotjar.list_surveys",
		Input:       map[string]any{"siteId": "site-1", "limit": float64(100), "cursor": "c1", "withQuestions": true},
		Credentials: hotjarTestCredentials,
	})
	if err != nil {
		t.Fatalf("list surveys: %v", err)
	}
	result := out.(map[string]any)
	surveys := result["surveys"].([]any)
	if surveys[0].(map[string]any)["name"] != "One" || result["nextCursor"] != "c2" {
		t.Fatalf("output = %#v", out)
	}
}

func TestHotjarGetSurvey(t *testing.T) {
	t.Parallel()
	executor := newHotjarTestExecutor(t, http.StatusOK, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/v1/sites/site-1/surveys/survey-1" || r.URL.RawQuery != "" {
			t.Errorf("request = %s %s?%s", r.Method, r.URL.Path, r.URL.RawQuery)
		}
		_, _ = io.WriteString(w, `{"id":"survey-1","name":"Satisfaction","questions":[{"id":"q1"}]}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "hotjar.get_survey",
		Input:       map[string]any{"siteId": "site-1", "surveyId": "survey-1"},
		Credentials: hotjarTestCredentials,
	})
	if err != nil {
		t.Fatalf("get survey: %v", err)
	}
	survey := out.(map[string]any)["survey"].(map[string]any)
	if survey["name"] != "Satisfaction" {
		t.Fatalf("output = %#v", out)
	}
}

func TestHotjarListSurveyResponses(t *testing.T) {
	t.Parallel()
	executor := newHotjarTestExecutor(t, http.StatusOK, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/v1/sites/site-1/surveys/survey-1/responses" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		query := r.URL.Query()
		if query.Get("limit") != "10" || query.Get("cursor") != "c1" {
			t.Errorf("query = %v", query)
		}
		_, _ = io.WriteString(w, `{"results":[{"id":"r1","is_complete":true}]}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "hotjar.list_survey_responses",
		Input:       map[string]any{"siteId": "site-1", "surveyId": "survey-1", "limit": float64(10), "cursor": "c1"},
		Credentials: hotjarTestCredentials,
	})
	if err != nil {
		t.Fatalf("list survey responses: %v", err)
	}
	result := out.(map[string]any)
	responses := result["responses"].([]any)
	if responses[0].(map[string]any)["id"] != "r1" || result["nextCursor"] != nil {
		t.Fatalf("output = %#v", out)
	}
}

func TestHotjarSubmitUserLookup(t *testing.T) {
	t.Parallel()
	var lastMethod, lastPath, lastContentType string
	var lastBody map[string]any
	executor := newHotjarTestExecutor(t, http.StatusOK, func(w http.ResponseWriter, r *http.Request) {
		lastMethod, lastPath, lastContentType = r.Method, r.URL.Path, r.Header.Get("content-type")
		raw, _ := io.ReadAll(r.Body)
		lastBody = map[string]any{}
		if err := json.Unmarshal(raw, &lastBody); err != nil {
			t.Errorf("body: %v", err)
		}
		_, _ = io.WriteString(w, `{}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "hotjar.submit_user_lookup",
		Input: map[string]any{
			"organizationId":               "org-1",
			"dataSubjectEmail":             "person@example.com",
			"dataSubjectSiteIdToUserIdMap": map[string]any{"123": "user-1"},
			"deleteAllHits":                true,
		},
		Credentials: hotjarTestCredentials,
	})
	if err != nil {
		t.Fatalf("submit user lookup: %v", err)
	}
	if lastMethod != http.MethodPost || lastPath != "/v1/organizations/org-1/user-lookup" || lastContentType != "application/json" {
		t.Fatalf("request = %s %s (%s)", lastMethod, lastPath, lastContentType)
	}
	if lastBody["data_subject_email"] != "person@example.com" || lastBody["delete_all_hits"] != true {
		t.Fatalf("body = %#v", lastBody)
	}
	if mapping := lastBody["data_subject_site_id_to_user_id_map"].(map[string]any); mapping["123"] != "user-1" {
		t.Fatalf("body = %#v", lastBody)
	}
	if out.(map[string]any)["accepted"] != true {
		t.Fatalf("output = %#v", out)
	}

	if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "hotjar.submit_user_lookup",
		Input:       map[string]any{"organizationId": "org-1", "dataSubjectSiteIdToUserIdMap": map[string]any{"123": "user-1"}, "deleteAllHits": false},
		Credentials: hotjarTestCredentials,
	}); err != nil {
		t.Fatalf("submit user lookup without email: %v", err)
	}
	if _, ok := lastBody["data_subject_email"]; ok {
		t.Fatalf("body = %#v", lastBody)
	}
}

func TestHotjarInputValidation(t *testing.T) {
	t.Parallel()
	executor := newHotjarTestExecutor(t, http.StatusOK, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected API call: %s", r.URL.Path)
	})

	cases := []struct {
		name   string
		action string
		input  map[string]any
	}{
		{"missing site", "hotjar.list_surveys", map[string]any{}},
		{"missing survey", "hotjar.get_survey", map[string]any{"siteId": "site-1"}},
		{"missing response survey", "hotjar.list_survey_responses", map[string]any{"siteId": "site-1"}},
		{"missing delete flag", "hotjar.submit_user_lookup", map[string]any{"organizationId": "org-1", "dataSubjectEmail": "person@example.com"}},
		{"missing identity", "hotjar.submit_user_lookup", map[string]any{"organizationId": "org-1", "deleteAllHits": true}},
		{"non-object identity map", "hotjar.submit_user_lookup", map[string]any{"organizationId": "org-1", "deleteAllHits": true, "dataSubjectSiteIdToUserIdMap": "x"}},
		{"empty identity map value", "hotjar.submit_user_lookup", map[string]any{"organizationId": "org-1", "deleteAllHits": true, "dataSubjectSiteIdToUserIdMap": map[string]any{"123": " "}}},
		{"non-integer limit", "hotjar.list_surveys", map[string]any{"siteId": "site-1", "limit": 1.5}},
	}
	for _, testCase := range cases {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: testCase.action, Input: testCase.input, Credentials: hotjarTestCredentials})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "hotjar.unknown", Credentials: hotjarTestCredentials})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestHotjarCredentialValidation(t *testing.T) {
	t.Parallel()
	executor := newHotjarTestExecutor(t, http.StatusOK, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected API call: %s", r.URL.Path)
	})

	for _, credentials := range []string{"", "not json", `{"clientId":"client"}`, `{"clientSecret":"secret"}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "hotjar.list_surveys", Input: map[string]any{"siteId": "site-1"}, Credentials: credentials})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}

func TestHotjarErrorMapping(t *testing.T) {
	t.Parallel()

	tokenFailure := newHotjarTestExecutor(t, http.StatusUnauthorized, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected API call: %s", r.URL.Path)
	})
	_, err := tokenFailure.Execute(context.Background(), contract.ExecuteRequest{ActionID: "hotjar.list_surveys", Input: map[string]any{"siteId": "site-1"}, Credentials: hotjarTestCredentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	cases := []struct {
		name    string
		status  int
		body    string
		code    string
		prepare func(*contract.ExecuteRequest)
	}{
		{"rate limited", http.StatusTooManyRequests, `{"message":"slow down"}`, "rate_limited", nil},
		{"forbidden", http.StatusForbidden, `{"message":"denied"}`, "provider_error", nil},
		{"bad request", http.StatusBadRequest, `{"message":"bad"}`, "provider_error", nil},
		{"server error", http.StatusInternalServerError, ``, "provider_error", nil},
		{"malformed success", http.StatusOK, `not json`, "provider_error", nil},
		{"missing results", http.StatusOK, `{"next_cursor":"c"}`, "provider_error", nil},
		{"invalid cursor", http.StatusOK, `{"results":[],"next_cursor":1}`, "provider_error", nil},
		{"non-object survey", http.StatusOK, `[]`, "provider_error", func(req *contract.ExecuteRequest) {
			req.ActionID = "hotjar.get_survey"
			req.Input = map[string]any{"siteId": "site-1", "surveyId": "survey-1"}
		}},
	}
	for _, testCase := range cases {
		status, body := testCase.status, testCase.body
		executor := newHotjarTestExecutor(t, http.StatusOK, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(status)
			_, _ = io.WriteString(w, body)
		})
		req := contract.ExecuteRequest{ActionID: "hotjar.list_surveys", Input: map[string]any{"siteId": "site-1"}, Credentials: hotjarTestCredentials}
		if testCase.prepare != nil {
			testCase.prepare(&req)
		}
		_, err := executor.Execute(context.Background(), req)
		if err == nil {
			t.Fatalf("%s: expected an error", testCase.name)
		}
		providertest.AssertRuntimeCode(t, err, testCase.code)
	}
}

func TestHotjarProxy(t *testing.T) {
	t.Parallel()
	executor := newHotjarTestExecutor(t, http.StatusOK, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected API call: %s", r.URL.Path)
	})
	proxy := &hotjarProxy{executor: executor, forward: &providers.HTTPProxyExecutor{MaxResponseBytes: contract.DefaultProxyMaxResponseBytes}}

	// The test API host is loopback, which the generic proxy refuses, so a
	// successful token exchange surfaces as proxy_target_blocked.
	_, err := proxy.Proxy(context.Background(), contract.ProxyRequest{
		Service:     "hotjar",
		Method:      http.MethodGet,
		Path:        "/v1/sites/site-1/surveys",
		Query:       url.Values{"limit": {"10"}},
		Credentials: hotjarTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "proxy_target_blocked")

	_, err = proxy.Proxy(context.Background(), contract.ProxyRequest{Method: http.MethodGet, Path: "/v1/sites/site-1/surveys", Credentials: ""})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
}
