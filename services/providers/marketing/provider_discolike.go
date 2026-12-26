package marketing

import (
	"context"
	"net/http"
	"net/url"

	"app/services/contract"
	"app/services/providers"
)

const discolikeBaseURL = "https://api.discolike.com/v1"

type discolikeExecutor struct {
	client  *http.Client
	baseURL string
}

func NewDiscolikeExecutor() *discolikeExecutor {
	return &discolikeExecutor{}
}

var discolikePaths = map[string]struct {
	path   string
	output string
	domain bool
}{
	"discolike.discover_companies":          {"/discover", "results", false},
	"discolike.count_matching_domains":      {"/count", "count", false},
	"discolike.get_business_profile":        {"/bizdata", "company", true},
	"discolike.get_digital_footprint_score": {"/score", "score", true},
	"discolike.get_growth_metrics":          {"/growth", "growth", true},
	"discolike.get_certificate_metrics":     {"/metrics", "metrics", true},
	"discolike.get_usage":                   {"/usage", "usage", false},
}

func (e *discolikeExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := discolikePaths[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "DiscoLike", providers.APIKeyHeader("X-API-Key", ""))
	if err != nil {
		return nil, err
	}
	input := req.Input
	query := url.Values{}
	if route.domain {
		domain, err := providers.ProviderInputString(input, "domain")
		if err != nil {
			return nil, err
		}
		query.Set("domain", domain)
	} else {
		discolikeSharedQuery(query, input)
		switch req.ActionID {
		case "discolike.discover_companies":
			if prompt := providers.ProviderOptionalString(input, "icpPrompt"); prompt != "" {
				query.Set("icp_prompt", prompt)
			}
			discolikeAppendStrings(query, "domain", input["domains"])
			discolikeSetNumber(query, "max_records", input["maxRecords"])
			discolikeSetNumber(query, "offset", input["offset"])
		}
	}

	client := e.client
	if client == nil {
		client = http.DefaultClient
	}
	base := e.baseURL
	if base == "" {
		base = discolikeBaseURL
	}
	payload, err := providers.ProviderCallJSON(ctx, client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     providers.ProviderURL(base, route.path, query),
		Headers: providers.ProviderRequestHeaders(auth, nil),
	}, "DiscoLike", secret)
	if err != nil {
		return nil, err
	}
	switch req.ActionID {
	case "discolike.discover_companies":
		items, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "DiscoLike discover response is invalid.")
		}
		return map[string]any{"results": items}, nil
	case "discolike.count_matching_domains":
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "DiscoLike count response is invalid.")
		}
		return map[string]any{"count": record["count"]}, nil
	default:
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "DiscoLike %s response is invalid.", route.output)
		}
		return map[string]any{route.output: record}, nil
	}
}

func discolikeSharedQuery(query url.Values, input map[string]any) {
	discolikeAppendStrings(query, "country", input["countries"])
	discolikeAppendStrings(query, "category", input["categories"])
	discolikeAppendStrings(query, "business_model", input["businessModels"])
	if value := providers.ProviderOptionalString(input, "employeeRange"); value != "" {
		query.Set("employee_range", value)
	}
	if value := providers.ProviderOptionalString(input, "revenueRange"); value != "" {
		query.Set("revenue_range", value)
	}
	discolikeSetNumber(query, "min_digital_footprint", input["minDigitalFootprint"])
	discolikeSetNumber(query, "max_digital_footprint", input["maxDigitalFootprint"])
	if _, ok, err := providers.ProviderOptionalBool(input, "excludeLeadgen"); err == nil && ok {
		query.Set("exclude_leadgen", "true")
	}
}

func discolikeAppendStrings(query url.Values, key string, value any) {
	items, ok := value.([]any)
	if !ok {
		return
	}
	for _, item := range items {
		if text, ok := item.(string); ok && text != "" {
			query.Add(key, text)
		}
	}
}

func discolikeSetNumber(query url.Values, key string, value any) {
	switch number := value.(type) {
	case float64:
		query.Set(key, providers.ProviderStringValue(number))
	case int:
		query.Set(key, providers.ProviderStringValue(float64(number)))
	}
}

func NewDiscolikeProxy() *providers.PinnedProxy {
	return providers.NewPinnedProxy("DiscoLike", discolikeBaseURL, func(apiKey string) (string, string) {
		return "X-API-Key", apiKey
	})
}
