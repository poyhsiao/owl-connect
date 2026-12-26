package devtools

import (
	"context"
	"net/http"

	"app/services/contract"
	"app/services/providers"
)

const spiderAPIBaseURL = "https://api.spider.cloud"

type spiderExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSpiderExecutor() *spiderExecutor {
	return &spiderExecutor{client: http.DefaultClient, baseURL: spiderAPIBaseURL}
}

func (e *spiderExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	apiKey, err := providers.ProviderAPIKey(req.Credentials, "Spider Cloud", true)
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	method := http.MethodGet
	path := ""
	var body any
	switch req.ActionID {
	case "spider.get_credits":
		path = "/data/credits"
	case "spider.scrape":
		method, path, body = http.MethodPost, "/scrape", spiderCompact(input)
	case "spider.get_links":
		method, path, body = http.MethodPost, "/links", spiderCompact(input)
	case "spider.search":
		method, path = http.MethodPost, "/search"
		base := spiderCompact(map[string]any{"request": input["request"], "return_format": input["return_format"]})
		search := spiderCompact(input)
		for _, key := range []string{"request", "return_format"} {
			delete(search, key)
		}
		if len(base) > 0 {
			search["base"] = base
		}
		body = search
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     e.baseURL + path,
		Headers: map[string]string{"authorization": "Bearer " + apiKey},
		Body:    body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(spiderStatusError(raw, status), apiKey)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Spider Cloud returned invalid JSON."), apiKey)
	}
	return map[string]any{"data": payload}, nil
}

func spiderCompact(input map[string]any) map[string]any {
	result := map[string]any{}
	for key, value := range input {
		if value != nil && value != "" {
			result[key] = value
		}
	}
	return result
}

func spiderStatusError(raw []byte, status int) error {
	message := providers.ProviderExtractErrorMessage(raw)
	if message == "" {
		message = "Spider Cloud request failed"
	}
	if status == http.StatusBadRequest || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s.", message)
	}
	return providers.ProviderStatusError(status, message)
}
