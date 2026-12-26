package devtools

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const runscopeAPIBaseURL = "https://api.runscope.com"

type runscopeExecutor struct {
	client  *http.Client
	baseURL string
}

func NewRunscopeExecutor() *runscopeExecutor {
	return &runscopeExecutor{client: http.DefaultClient, baseURL: runscopeAPIBaseURL}
}

type runscopeRoute struct {
	path     string
	output   string
	list     bool
	required []string
	query    []string
}

var runscopeRoutes = map[string]runscopeRoute{
	"runscope.get_account":       {path: "/account", output: "account", query: []string{"include_owner"}},
	"runscope.list_buckets":      {path: "/buckets", output: "buckets", list: true, query: []string{"limit", "offset"}},
	"runscope.get_bucket":        {path: "/buckets/{bucketKey}", output: "bucket", required: []string{"bucketKey"}},
	"runscope.list_tests":        {path: "/buckets/{bucketKey}/tests", output: "tests", list: true, required: []string{"bucketKey"}, query: []string{"limit", "offset"}},
	"runscope.get_test":          {path: "/buckets/{bucketKey}/tests/{testId}", output: "test", required: []string{"bucketKey", "testId"}},
	"runscope.list_environments": {path: "/buckets/{bucketKey}/environments", output: "environments", list: true, required: []string{"bucketKey"}},
	"runscope.list_test_results": {path: "/buckets/{bucketKey}/tests/{testId}/results", output: "results", list: true, required: []string{"bucketKey", "testId"}, query: []string{"count", "before", "since"}},
}

func (e *runscopeExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := runscopeRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Runscope", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	path := route.path
	for _, key := range route.required {
		value, err := providers.ProviderInputString(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.Replace(path, "{"+key+"}", url.PathEscape(value), 1)
	}
	query := url.Values{}
	if req.ActionID == "runscope.get_account" {
		query.Set("include_owner", "true")
	}
	for _, key := range route.query {
		if req.ActionID == "runscope.get_account" {
			continue
		}
		if value, ok := input[key]; ok && value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     providers.ProviderURL(e.baseURL, path, query),
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderUpstreamError(raw, status, secret, "Runscope"), secret)
	}
	object, err := providers.ProviderJSONObject(raw, "Runscope")
	if err != nil {
		return nil, err
	}
	result := object["data"]
	if result == nil && !route.list {
		result = object[route.output]
	}
	if route.list {
		items, ok := result.([]any)
		if !ok {
			if fallback, ok := object[route.output].([]any); ok {
				items = fallback
			} else {
				items = []any{}
			}
		}
		return map[string]any{route.output: items, "raw": object}, nil
	}
	record, ok := result.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Runscope returned an invalid %s payload.", route.output)
	}
	return map[string]any{route.output: record, "raw": object}, nil
}
