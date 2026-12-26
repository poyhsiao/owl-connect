package social

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const socialFetchAPIBaseURL = "https://api.socialfetch.dev"

type socialFetchExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSocialFetchExecutor() *socialFetchExecutor {
	return &socialFetchExecutor{client: http.DefaultClient, baseURL: socialFetchAPIBaseURL}
}

func (e *socialFetchExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	_, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Social Fetch", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	var path string
	transform := func(data, meta map[string]any) (any, error) {
		out := map[string]any{}
		for key, value := range data {
			out[key] = value
		}
		out["meta"] = meta
		return out, nil
	}
	switch strings.TrimPrefix(req.ActionID, "social_fetch.") {
	case "get_account":
		path = "/v1/whoami"
	case "get_balance":
		path = "/v1/balance"
	case "get_profile":
		platform, err := providers.ProviderInputString(input, "platform")
		if err != nil {
			return nil, err
		}
		handle, err := providers.ProviderInputString(input, "handle")
		if err != nil {
			return nil, err
		}
		handle = strings.TrimPrefix(handle, "@")
		if platform == "telegram" {
			path = "/v1/telegram/channels/" + providers.JSEncode(handle)
		} else {
			path = "/v1/" + providers.JSEncode(platform) + "/profiles/" + providers.JSEncode(handle)
		}
		transform = func(data, meta map[string]any) (any, error) {
			profile := data["profile"]
			if profile == nil {
				for _, key := range []string{"channel", "entity", "user"} {
					if value, ok := data[key].(map[string]any); ok {
						profile = value
						break
					}
				}
			}
			if profile == nil {
				profile = map[string]any{}
			}
			metrics := data["metrics"]
			if metrics == nil {
				metrics = map[string]any{}
			}
			return map[string]any{
				"lookupStatus": data["lookupStatus"],
				"profile":      profile,
				"metrics":      metrics,
				"raw":          data,
				"meta":         meta,
			}, nil
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"x-api-key": secret},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status >= 400 || parseErr != nil {
		message := providers.ProviderJSONErrorMessage(raw, "error", "message")
		if message == "" {
			message = "Social Fetch request failed with HTTP " + strconv.Itoa(status)
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	envelope, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Social Fetch response did not include an object")
	}
	data, ok := envelope["data"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Social Fetch response did not include an object at data")
	}
	meta, ok := envelope["meta"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Social Fetch response did not include an object at meta")
	}
	return transform(data, meta)
}
