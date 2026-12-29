package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const finerworksDefaultBaseURL = "https://v2.api.finerworks.com"

type finerworksExecutor struct {
	client  *http.Client
	baseURL string
}

func NewFinerworksExecutor() *finerworksExecutor {
	return &finerworksExecutor{client: http.DefaultClient, baseURL: finerworksDefaultBaseURL}
}

func (e *finerworksExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var credential struct {
		APIKey string `json:"apiKey"`
		AppKey string `json:"appKey"`
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil ||
		strings.TrimSpace(credential.APIKey) == "" || strings.TrimSpace(credential.AppKey) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The FinerWorks Connection credential needs apiKey and appKey.")
	}

	path := ""
	switch req.ActionID {
	case "finerworks.list_product_types":
		path = "/v3/list_product_types"
	case "finerworks.list_media_types":
		path = "/v3/list_media_types"
	case "finerworks.list_style_types":
		path = "/v3/list_style_types"
	case "finerworks.get_prices":
		path = "/v3/get_prices"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	body := map[string]any{}
	for key, value := range req.Input {
		if value != nil {
			body[key] = value
		}
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodPost,
		URL:    strings.TrimRight(e.baseURL, "/") + path,
		Headers: map[string]string{
			"web_api_key": credential.APIKey,
			"app_key":     credential.AppKey,
		},
		Body: body,
	})
	if err != nil {
		return nil, finerworksRedact(err, credential.APIKey, credential.AppKey)
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, finerworksRedact(err, credential.APIKey, credential.AppKey)
	}
	if status < 200 || status >= 300 {
		return nil, finerworksRedact(providers.ProviderStatusError(status, ""), credential.APIKey, credential.AppKey)
	}

	return value, nil
}

func finerworksRedact(err error, secrets ...string) error {
	for _, secret := range secrets {
		err = providers.ProviderRedactError(err, secret)
	}

	return err
}
