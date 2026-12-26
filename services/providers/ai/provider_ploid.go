package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const ploidAPIBaseURL = "https://api.ploid.com"

type ploidExecutor struct {
	client  *http.Client
	baseURL string
}

func NewPloidExecutor() *ploidExecutor {
	return &ploidExecutor{client: http.DefaultClient, baseURL: ploidAPIBaseURL}
}

type ploidSpec struct {
	method       string
	path         string
	pathKeys     []string
	queryKeys    []string
	required     []string
	bodyRequired []string
}

var ploidSpecs = map[string]ploidSpec{
	"ploid.search_people_candidates":       {method: "POST", path: "/v1/search/candidates", pathKeys: nil, queryKeys: nil, required: []string{"body"}, bodyRequired: []string{"name"}},
	"ploid.get_open_api_document":          {method: "GET", path: "/v1/openapi.json", pathKeys: nil, queryKeys: nil, required: nil, bodyRequired: nil},
	"ploid.get_harness_context":            {method: "POST", path: "/v1/harness/context", pathKeys: nil, queryKeys: nil, required: []string{"body"}, bodyRequired: nil},
	"ploid.create_harness_chat_completion": {method: "POST", path: "/v1/harness/chat/completions", pathKeys: nil, queryKeys: nil, required: []string{"body"}, bodyRequired: []string{"messages"}},
	"ploid.sync_people_search":             {method: "POST", path: "/v1/search", pathKeys: nil, queryKeys: nil, required: []string{"body"}, bodyRequired: nil},
	"ploid.list_company_recruiters":        {method: "POST", path: "/v1/companies/recruiters", pathKeys: nil, queryKeys: nil, required: []string{"body"}, bodyRequired: []string{"companies"}},
	"ploid.resolve_person":                 {method: "POST", path: "/v1/resolve", pathKeys: nil, queryKeys: nil, required: []string{"body"}, bodyRequired: []string{"name"}},
	"ploid.get_person":                     {method: "POST", path: "/v1/person", pathKeys: nil, queryKeys: nil, required: []string{"body"}, bodyRequired: []string{"identifier"}},
	"ploid.get_person_run":                 {method: "GET", path: "/v1/person/runs/{id}", pathKeys: []string{"id"}, queryKeys: nil, required: []string{"id"}, bodyRequired: nil},
	"ploid.cancel_person_run":              {method: "DELETE", path: "/v1/person/runs/{id}", pathKeys: []string{"id"}, queryKeys: nil, required: []string{"id"}, bodyRequired: nil},
	"ploid.compile_monitor":                {method: "POST", path: "/v1/monitors/compile", pathKeys: nil, queryKeys: nil, required: []string{"body"}, bodyRequired: []string{"query"}},
	"ploid.create_monitor":                 {method: "POST", path: "/v1/monitors", pathKeys: nil, queryKeys: nil, required: []string{"body"}, bodyRequired: []string{"query", "schedule"}},
	"ploid.list_monitors":                  {method: "GET", path: "/v1/monitors", pathKeys: nil, queryKeys: []string{"cursor", "limit"}, required: nil, bodyRequired: nil},
	"ploid.get_monitor":                    {method: "GET", path: "/v1/monitors/{id}", pathKeys: []string{"id"}, queryKeys: nil, required: []string{"id"}, bodyRequired: nil},
	"ploid.update_monitor":                 {method: "PATCH", path: "/v1/monitors/{id}", pathKeys: []string{"id"}, queryKeys: nil, required: []string{"body", "id"}, bodyRequired: nil},
	"ploid.delete_monitor":                 {method: "DELETE", path: "/v1/monitors/{id}", pathKeys: []string{"id"}, queryKeys: nil, required: []string{"id"}, bodyRequired: nil},
	"ploid.run_monitor":                    {method: "POST", path: "/v1/monitors/{id}/run", pathKeys: []string{"id"}, queryKeys: nil, required: []string{"id"}, bodyRequired: nil},
	"ploid.test_monitor":                   {method: "POST", path: "/v1/monitors/{id}/test", pathKeys: []string{"id"}, queryKeys: nil, required: []string{"id"}, bodyRequired: nil},
	"ploid.test_monitor_webhook":           {method: "POST", path: "/v1/monitors/{id}/webhook/test", pathKeys: []string{"id"}, queryKeys: nil, required: []string{"id"}, bodyRequired: nil},
	"ploid.list_monitor_runs":              {method: "GET", path: "/v1/monitors/{id}/runs", pathKeys: []string{"id"}, queryKeys: []string{"cursor", "limit"}, required: []string{"id"}, bodyRequired: nil},
	"ploid.get_monitor_run":                {method: "GET", path: "/v1/monitors/{id}/runs/{runId}", pathKeys: []string{"id", "runId"}, queryKeys: nil, required: []string{"id", "runId"}, bodyRequired: nil},
	"ploid.list_monitor_items":             {method: "GET", path: "/v1/monitors/{id}/items", pathKeys: []string{"id"}, queryKeys: []string{"run_id", "cursor", "limit"}, required: []string{"id"}, bodyRequired: nil},
	"ploid.create_dataset":                 {method: "POST", path: "/v1/datasets", pathKeys: nil, queryKeys: nil, required: []string{"body"}, bodyRequired: []string{"entity", "rows", "columns"}},
	"ploid.get_dataset":                    {method: "GET", path: "/v1/datasets/{id}", pathKeys: []string{"id"}, queryKeys: nil, required: []string{"id"}, bodyRequired: nil},
	"ploid.list_dataset_rows":              {method: "GET", path: "/v1/datasets/{id}/rows", pathKeys: []string{"id"}, queryKeys: []string{"cursor", "limit"}, required: []string{"id"}, bodyRequired: nil},
	"ploid.search_github_accounts":         {method: "POST", path: "/v1/github/search", pathKeys: nil, queryKeys: nil, required: []string{"body"}, bodyRequired: nil},
	"ploid.search_github_people":           {method: "POST", path: "/v1/github/people-search", pathKeys: nil, queryKeys: nil, required: []string{"body"}, bodyRequired: nil},
	"ploid.enrich_social_profile":          {method: "POST", path: "/v1/socials", pathKeys: nil, queryKeys: nil, required: []string{"body"}, bodyRequired: []string{"platform", "identifier"}},
	"ploid.get_linkedin_profile":           {method: "GET", path: "/v1/linkedin/profile", pathKeys: nil, queryKeys: []string{"url", "identifier"}, required: nil, bodyRequired: nil},
	"ploid.search_linkedin_people":         {method: "POST", path: "/v1/linkedin/search", pathKeys: nil, queryKeys: nil, required: []string{"body"}, bodyRequired: nil},
	"ploid.list_linkedin_posts":            {method: "GET", path: "/v1/linkedin/posts", pathKeys: nil, queryKeys: []string{"identifier", "url", "limit"}, required: nil, bodyRequired: nil},
	"ploid.list_linkedin_profile_comments": {method: "GET", path: "/v1/linkedin/profiles/comments", pathKeys: nil, queryKeys: []string{"profile", "profileId", "postedLimit", "page", "paginationToken"}, required: nil, bodyRequired: nil},
	"ploid.get_linkedin_company":           {method: "GET", path: "/v1/linkedin/companies/get", pathKeys: nil, queryKeys: []string{"url", "universalName", "search"}, required: nil, bodyRequired: nil},
	"ploid.list_linkedin_company_posts":    {method: "GET", path: "/v1/linkedin/companies/posts", pathKeys: nil, queryKeys: []string{"company", "companyId", "companyUniversalName", "postedLimit", "scrapePostedLimit", "page", "paginationToken"}, required: nil, bodyRequired: nil},
	"ploid.enrich_person":                  {method: "POST", path: "/v1/enrich", pathKeys: nil, queryKeys: nil, required: []string{"body"}, bodyRequired: nil},
	"ploid.get_credits":                    {method: "GET", path: "/v1/account/credits", pathKeys: nil, queryKeys: nil, required: nil, bodyRequired: nil},
	"ploid.get_account_usage":              {method: "GET", path: "/v1/account/usage", pathKeys: nil, queryKeys: nil, required: nil, bodyRequired: nil},
	"ploid.get_account_profile":            {method: "GET", path: "/v1/account/profile", pathKeys: nil, queryKeys: nil, required: nil, bodyRequired: nil},
	"ploid.update_account_profile":         {method: "PATCH", path: "/v1/account/profile", pathKeys: nil, queryKeys: nil, required: []string{"body"}, bodyRequired: []string{"first_name", "last_name", "image_url", "linkedin_url", "twitter_url", "github_url"}},
	"ploid.revoke_current_api_key":         {method: "DELETE", path: "/v1/account/key", pathKeys: nil, queryKeys: nil, required: nil, bodyRequired: nil},
	"ploid.create_set":                     {method: "POST", path: "/v1/sets", pathKeys: nil, queryKeys: nil, required: []string{"body"}, bodyRequired: []string{"search"}},
	"ploid.list_sets":                      {method: "GET", path: "/v1/sets", pathKeys: nil, queryKeys: nil, required: nil, bodyRequired: nil},
	"ploid.get_set":                        {method: "GET", path: "/v1/sets/{id}", pathKeys: []string{"id"}, queryKeys: nil, required: []string{"id"}, bodyRequired: nil},
	"ploid.list_set_items":                 {method: "GET", path: "/v1/sets/{id}/items", pathKeys: []string{"id"}, queryKeys: []string{"cursor", "limit", "status"}, required: []string{"id"}, bodyRequired: nil},
	"ploid.export_set":                     {method: "GET", path: "/v1/sets/{id}/export", pathKeys: []string{"id"}, queryKeys: nil, required: []string{"id"}, bodyRequired: nil},
	"ploid.cancel_set":                     {method: "POST", path: "/v1/sets/{id}/cancel", pathKeys: []string{"id"}, queryKeys: nil, required: []string{"id"}, bodyRequired: nil},
	"ploid.start_dataset":                  {method: "POST", path: "/v1/datasets", pathKeys: nil, queryKeys: nil, required: []string{"body"}, bodyRequired: []string{"entity", "rows", "columns"}},
}

func (e *ploidExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Ploid", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	spec, ok := ploidSpecs[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	for _, key := range spec.required {
		if !ploidPresent(req.Input, key) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s is required.", key)
		}
	}
	path := spec.path
	for _, key := range spec.pathKeys {
		value := providers.ProviderQueryString(req.Input[key])
		if value == "." || value == ".." {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must not be a dot path segment.", key)
		}
		path = strings.ReplaceAll(path, "{"+key+"}", providers.JSEncode(value))
	}
	query := url.Values{}
	for _, key := range spec.queryKeys {
		if value := req.Input[key]; value != nil {
			query.Set(key, providers.ProviderQueryString(value))
		}
	}
	if req.ActionID == "ploid.export_set" {
		query.Set("format", "json")
	}
	var body any
	if raw, ok := req.Input["body"].(map[string]any); ok {
		for _, key := range spec.bodyRequired {
			if !ploidPresent(raw, key) {
				return nil, contract.Errorf(contract.ErrInvalidInput, "body.%s is required.", key)
			}
		}
		fields := make(map[string]any, len(raw)+1)
		for key, value := range raw {
			fields[key] = value
		}
		if req.ActionID == "ploid.start_dataset" {
			fields["mode"] = "async"
		}
		body = fields
	}
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{
		"Authorization": auth.HeaderValue, "accept": "application/json", "user-agent": providers.ProviderUserAgent,
	}
	if body != nil {
		headers["Content-Type"] = "application/json"
	}
	if key := providers.ProviderOptionalString(req.Input, "idempotencyKey"); key != "" {
		headers["Idempotency-Key"] = key
	}
	timeout := ploidTimeout(req.ActionID)
	var responseHeader http.Header
	call := providers.ProviderCall{Method: spec.method, URL: target, Headers: headers, Body: body, Timeout: timeout, ResponseHeader: &responseHeader}
	raw, status, err := providers.ProviderRESTCall(ctx, e.client, call, "Ploid", secret, false)
	if err != nil {
		return nil, err
	}
	if req.ActionID == "ploid.enrich_person" {
		if bodyRecord, ok := body.(map[string]any); ok && bodyRecord["response_format"] == "markdown" {
			if strings.Contains(strings.ToLower(providers.ProviderStringOrEmpty(responseHeader.Get("Content-Type"))), "text/markdown") {
				return map[string]any{"markdown": string(raw)}, nil
			}
		}
	}
	if req.ActionID == "ploid.delete_monitor" && strings.TrimSpace(string(raw)) == "" {
		return map[string]any{"success": true}, nil
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		if status < 200 || status >= 300 {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, ploidErrorMessage(raw)), secret)
		}
		return nil, providers.ProviderRedactError(err, secret)
	}
	if req.ActionID == "ploid.export_set" {
		if items, ok := value.([]any); ok {
			return map[string]any{"items": items}, nil
		}
	}
	object, ok := value.(map[string]any)
	if !ok {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "Ploid response must be an object")
	}
	if req.ActionID == "ploid.get_person" || req.ActionID == "ploid.get_person_run" {
		data, ok := object["data"].(map[string]any)
		if !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "Ploid person response is missing data")
		}
		runID := providers.ProviderOptionalString(data, "run_id")
		pending := providers.ProviderOptionalString(data, "status")
		if runID != "" && pending == "" {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "Ploid person run is missing status")
		}
		if runID != "" {
			object["status"] = pending
			object["run_id"] = runID
		} else {
			object["status"] = "completed"
			if req.ActionID == "ploid.get_person_run" {
				object["run_id"] = providers.ProviderQueryString(req.Input["id"])
			}
		}
	}
	return object, nil
}

func ploidTimeout(action string) time.Duration {
	switch action {
	case "ploid.sync_people_search":
		return 150 * time.Second
	case "ploid.create_harness_chat_completion":
		return 100 * time.Second
	case "ploid.enrich_person":
		return 90 * time.Second
	case "ploid.create_dataset", "ploid.start_dataset":
		return 70 * time.Second
	default:
		return 0
	}
}

func ploidPresent(input map[string]any, key string) bool {
	value, ok := input[key]
	if !ok || value == nil {
		return false
	}
	if text, ok := value.(string); ok {
		return strings.TrimSpace(text) != ""
	}
	return true
}

func ploidErrorMessage(raw []byte) string {
	var value map[string]any
	if err := json.Unmarshal(raw, &value); err != nil {
		return "Ploid request failed"
	}
	object, _ := value["error"].(map[string]any)
	parts := []string{}
	for _, key := range []string{"code", "message"} {
		if text, ok := object[key].(string); ok && text != "" {
			parts = append(parts, text)
		}
	}
	if id, ok := object["request_id"].(string); ok && id != "" {
		parts = append(parts, "request_id="+id)
	}
	if len(parts) == 0 {
		return providers.ProviderErrorMessage(value)
	}
	return strings.Join(parts, ": ")
}
