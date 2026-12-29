package devtools

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const searchAPIBaseURL = "https://www.searchapi.io/api/v1"

type searchAPIExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSearchAPIExecutor() *searchAPIExecutor {
	return &searchAPIExecutor{client: http.DefaultClient, baseURL: searchAPIBaseURL}
}

func (e *searchAPIExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "SearchApi", providers.APIKeyQuery("api_key"))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	query := url.Values{}
	query.Set(auth.QueryName, auth.QueryValue)
	var path string
	switch req.ActionID {
	case "search_api.get_account_info":
		path = "/me"
	case "search_api.search":
		path = "/search"
		if err := searchAPIBuildSearchQuery(query, input); err != nil {
			return nil, err
		}
	case "search_api.get_locations":
		path = "/locations"
		location, err := providers.ProviderInputString(input, "q")
		if err != nil {
			return nil, err
		}
		query.Set("q", location)
		if value, ok, err := providers.ProviderOptionalNumber(input, "limit"); err != nil {
			return nil, err
		} else if ok {
			query.Set("limit", strconv.FormatFloat(value, 'f', -1, 64))
		}
		if value, ok, err := providers.OptionalBool(input, "zeroRetention"); err != nil {
			return nil, err
		} else if ok {
			query.Set("zero_retention", sanityBoolString(value))
		}
	case "search_api.get_cached_search_json":
		searchID, err := searchAPIRequiredSearchID(input)
		if err != nil {
			return nil, err
		}
		raw, status, err := e.callRaw(ctx, "/searches/"+providers.JSEncode(searchID), query, secret)
		if err != nil {
			return nil, err
		}
		if status == http.StatusForbidden || status == http.StatusNotFound {
			raw, status, err = e.callRaw(ctx, "/public_search/"+providers.JSEncode(searchID)+".json", url.Values{}, "")
			if err != nil {
				return nil, err
			}
		}
		if err := searchAPICheckStatus(raw, status, secret); err != nil {
			return nil, err
		}
		payload, err := providers.ProviderJSONObject(raw, "SearchApi")
		if err != nil {
			return nil, providers.ProviderRedactError(err, secret)
		}
		return searchAPINormalizeSearch(payload), nil
	case "search_api.get_cached_search_html":
		searchID, err := searchAPIRequiredSearchID(input)
		if err != nil {
			return nil, err
		}
		raw, status, err := e.callRaw(ctx, "/searches/"+providers.JSEncode(searchID)+".html", query, secret)
		if err != nil {
			return nil, err
		}
		if status == http.StatusForbidden || status == http.StatusNotFound {
			raw, status, err = e.callRaw(ctx, "/public_search/"+providers.JSEncode(searchID)+".html", url.Values{}, "")
			if err != nil {
				return nil, err
			}
		}
		if err := searchAPICheckStatus(raw, status, secret); err != nil {
			return nil, err
		}
		return map[string]any{"search_id": searchID, "html_content": string(raw)}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	raw, _, err := e.call(ctx, path, query, secret)
	if err != nil {
		return nil, err
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	object, ok := payload.(map[string]any)
	if !ok {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "SearchApi returned an invalid response."), secret)
	}
	switch req.ActionID {
	case "search_api.search":
		return searchAPINormalizeSearch(object), nil
	case "search_api.get_locations":
		locations, _ := object["locations"].([]any)
		if locations == nil {
			locations = []any{}
		}
		return map[string]any{"locations": locations}, nil
	default:
		return object, nil
	}
}

func (e *searchAPIExecutor) call(ctx context.Context, path string, query url.Values, secret string) ([]byte, int, error) {
	raw, status, err := e.callRaw(ctx, path, query, secret)
	if err != nil {
		return nil, status, err
	}
	return raw, status, searchAPICheckStatus(raw, status, secret)
}

func (e *searchAPIExecutor) callRaw(ctx context.Context, path string, query url.Values, secret string) ([]byte, int, error) {
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"accept": "application/json"},
	})
	if err != nil {
		return nil, 0, providers.ProviderRedactError(err, secret)
	}
	return raw, status, nil
}

func searchAPICheckStatus(raw []byte, status int, secret string) error {
	if status < 200 || status >= 300 {
		return providers.ProviderRedactError(searchAPIUpstreamError(raw, status, secret), secret)
	}
	return nil
}

func searchAPIBuildSearchQuery(query url.Values, input map[string]any) error {
	engine, err := providers.ProviderInputString(input, "engine")
	if err != nil {
		return err
	}
	q, err := providers.ProviderInputString(input, "q")
	if err != nil {
		return err
	}
	location := providers.ProviderOptionalString(input, "location")
	uule := providers.ProviderOptionalString(input, "uule")
	if location != "" && uule != "" {
		return contract.Errorf(contract.ErrInvalidInput, "location and uule cannot be used together.")
	}
	query.Set("engine", engine)
	query.Set("q", q)
	for _, key := range []string{"location", "gl", "hl", "lr", "cr", "safe", "uule", "kgmid", "device", "googleDomain", "timePeriod", "timePeriodMin", "timePeriodMax", "optimizationStrategy"} {
		if value := providers.ProviderOptionalString(input, key); value != "" {
			query.Set(searchAPIQueryKey(key), value)
		}
	}
	for _, key := range []string{"num", "page", "filter", "nfpr"} {
		if value, ok, err := providers.ProviderOptionalNumber(input, key); err != nil {
			return err
		} else if ok {
			query.Set(searchAPIQueryKey(key), strconv.FormatFloat(value, 'f', -1, 64))
		}
	}
	if value, ok, err := providers.OptionalBool(input, "zeroRetention"); err != nil {
		return err
	} else if ok {
		query.Set("zero_retention", sanityBoolString(value))
	}
	return nil
}

func searchAPIQueryKey(key string) string {
	switch key {
	case "googleDomain":
		return "google_domain"
	case "timePeriod":
		return "time_period"
	case "timePeriodMin":
		return "time_period_min"
	case "timePeriodMax":
		return "time_period_max"
	case "optimizationStrategy":
		return "optimization_strategy"
	case "zeroRetention":
		return "zero_retention"
	default:
		return key
	}
}

func searchAPIRequiredSearchID(input map[string]any) (string, error) {
	id, err := providers.ProviderInputString(input, "searchId")
	if err != nil {
		return "", err
	}
	if !strings.HasPrefix(id, "search_") {
		return "", contract.Errorf(contract.ErrInvalidInput, "searchId must start with search_.")
	}
	return id, nil
}

func searchAPINormalizeSearch(payload map[string]any) map[string]any {
	metadata := map[string]any{}
	if value, ok := payload["search_metadata"].(map[string]any); ok {
		metadata = value
	}
	parameters := map[string]any{}
	if value, ok := payload["search_parameters"].(map[string]any); ok {
		parameters = value
	}
	data := map[string]any{}
	for key, value := range payload {
		switch key {
		case "search_metadata", "search_parameters", "search_information":
		default:
			data[key] = value
		}
	}
	out := map[string]any{"search_metadata": metadata, "search_parameters": parameters, "data": data}
	if information, ok := payload["search_information"]; ok {
		out["search_information"] = information
	}
	return out
}

func searchAPIUpstreamError(raw []byte, status int, secret string) error {
	message := providers.ProviderExtractErrorMessage(raw)
	if message == "" {
		message = "SearchApi request failed"
	}
	return providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
}
