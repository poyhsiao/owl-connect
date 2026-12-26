package productivity

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const smartrecruitersAPIBaseURL = "https://api.smartrecruiters.com"

type smartrecruitersExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSmartrecruitersExecutor() *smartrecruitersExecutor {
	return &smartrecruitersExecutor{client: http.DefaultClient, baseURL: smartrecruitersAPIBaseURL}
}

func (e *smartrecruitersExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "SmartRecruiters", providers.APIKeyHeader("X-SmartToken", ""))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}

	var path string
	query := url.Values{}
	var key string
	switch strings.TrimPrefix(req.ActionID, "smartrecruiters.") {
	case "list_jobs":
		path, key = "/jobs", "jobs"
		smartrecruitersSetQuery(query, input, "q", "limit", "pageId", "language", "updatedAfter", "lastActivityAfter")
		smartrecruitersSetArrayQuery(query, input, "city", "department")
		if input["pageId"] != nil {
			query.Set("sort", "job_id")
		}
	case "get_job":
		id, err := providers.ProviderInputString(input, "jobId")
		if err != nil {
			return nil, err
		}
		path, key = "/jobs/"+providers.JSEncode(id), "job"
		smartrecruitersSetQuery(query, input, "language")
	case "search_candidates":
		path, key = "/candidates", "candidates"
		smartrecruitersSetQuery(query, input, "q", "limit", "pageId", "updatedAfter", "subStatus")
		smartrecruitersSetArrayQuery(query, input, "jobId", "location", "status", "tag")
	case "get_candidate":
		id, err := providers.ProviderInputString(input, "candidateId")
		if err != nil {
			return nil, err
		}
		path, key = "/candidates/"+providers.JSEncode(id), "candidate"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	payload, err := providers.DoJSONAPIRequest(ctx, e.client, auth, secret, "SmartRecruiters", providers.JSONAPIRequest{
		Method:             http.MethodGet,
		BaseURL:            e.baseURL,
		Path:               path,
		Query:              query,
		ErrorMessageFields: []string{"message", "errors"},
	})
	if err != nil {
		return nil, err
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "SmartRecruiters returned a non-object JSON response.")
	}
	if key == "job" || key == "candidate" {
		return map[string]any{key: record}, nil
	}
	content, ok := record["content"].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "SmartRecruiters returned a list payload without content.")
	}
	return map[string]any{
		key:          content,
		"limit":      record["limit"],
		"nextPageId": record["nextPageId"],
		"raw":        record,
	}, nil
}

func smartrecruitersSetQuery(query url.Values, input map[string]any, names ...string) {
	for _, name := range names {
		value := input[name]
		switch typed := value.(type) {
		case string:
			if strings.TrimSpace(typed) != "" {
				query.Set(name, typed)
			}
		case int, float64:
			query.Set(name, providers.ProviderStringValue(typed))
		}
	}
}

func smartrecruitersSetArrayQuery(query url.Values, input map[string]any, names ...string) {
	for _, name := range names {
		items, ok, err := providers.ProviderStringList(input, name)
		if err != nil || !ok {
			continue
		}
		for _, item := range items {
			query.Add(name, item)
		}
	}
}
