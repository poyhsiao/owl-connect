package marketing

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	"app/services/contract"
	"app/services/providers"
)

const podscribeAPIBaseURL = "https://backend.podscribe.ai"

type podscribeExecutor struct {
	client  *http.Client
	baseURL string
}

func NewPodscribeExecutor() *podscribeExecutor {
	return &podscribeExecutor{client: http.DefaultClient, baseURL: podscribeAPIBaseURL}
}

func (e *podscribeExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Podscribe", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	headers := map[string]string{"Authorization": auth.HeaderValue, "accept": "application/json", "user-agent": providers.ProviderUserAgent}

	var method, path string
	var body any
	switch req.ActionID {
	case "podscribe.get_integration_health":
		withPixels, hasWithPixels, err := providers.OptionalBool(req.Input, "withPixels")
		if err != nil {
			return nil, err
		}
		advertiser := providers.ProviderOptionalString(req.Input, "advertiserName")
		if hasWithPixels && withPixels && advertiser == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "advertiserName is required when withPixels is true.")
		}
		method, path, body = http.MethodPost, "/api/public/integration-health", providers.ProviderCompactMap(map[string]any{
			"advertiserName": advertiser,
			"withPixels":     boolPointerIfPresent(withPixels, hasWithPixels),
		})
		headers["Content-Type"] = "application/json"
	case "podscribe.search_episodes":
		search, err := providers.ProviderInputString(req.Input, "search")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		query.Set("search", search)
		if value, ok, err := providers.ProviderOptionalInt(req.Input, "timeFrame"); err != nil {
			return nil, err
		} else if ok {
			query.Set("timeFrame", strconv.Itoa(value))
		}
		for _, key := range []string{"exact", "transcriptOnly", "excludeAds"} {
			if value, ok, err := providers.OptionalBool(req.Input, key); err != nil {
				return nil, err
			} else if ok {
				query.Set(key, strconv.FormatBool(value))
			}
		}
		if items, ok, err := providers.ProviderOptionalList(req.Input, "showFilterIds"); err != nil {
			return nil, err
		} else if ok {
			for _, item := range items {
				if value, ok := providers.ProviderInteger(item); ok {
					query.Add("showFilterIds", strconv.Itoa(value))
				}
			}
		}
		if items, ok, err := providers.ProviderOptionalStrings(req.Input, "mediaType"); err != nil {
			return nil, err
		} else if ok {
			for _, item := range items {
				query.Add("mediaType", item)
			}
		}
		method, path = http.MethodGet, "/api/public/episode/search?"+query.Encode()
	case "podscribe.get_show_info":
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodGet, "/api/public/series/episodes/"+providers.JSEncode(id)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	call := providers.ProviderCall{Method: method, URL: e.baseURL + path, Headers: headers, Body: body}
	raw, _, err := providers.ProviderRESTCall(ctx, e.client, call, "Podscribe", secret, false)
	if err != nil {
		return nil, err
	}
	return providers.ProviderJSONValue(raw)
}

func boolPointerIfPresent(value, present bool) any {
	if !present {
		return nil
	}
	return value
}
