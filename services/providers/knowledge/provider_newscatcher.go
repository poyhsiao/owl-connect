package knowledge

import (
	"context"
	"net/http"

	"app/services/contract"
	"app/services/providers"
)

const newscatcherAPIBaseURL = "https://v3-api.newscatcherapi.com"

type newscatcherExecutor struct {
	client  *http.Client
	baseURL string
}

func NewNewscatcherExecutor() *newscatcherExecutor {
	return &newscatcherExecutor{client: http.DefaultClient, baseURL: newscatcherAPIBaseURL}
}

var newscatcherPaths = map[string]string{
	"newscatcher.search_articles":      "/api/search",
	"newscatcher.get_latest_headlines": "/api/latest_headlines",
	"newscatcher.list_sources":         "/api/sources",
	"newscatcher.get_subscription":     "/api/subscription",
}

func (e *newscatcherExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	path, ok := newscatcherPaths[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "NewsCatcher", providers.APIKeyHeader("x-api-token", ""))
	if err != nil {
		return nil, err
	}

	body := map[string]any{}
	for key, value := range req.Input {
		body[key] = value
	}
	call := providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     e.baseURL + path,
		Body:    body,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue, "accept": "application/json", "content-type": "application/json"},
	}
	payload, err := providers.ProviderRequestJSON(ctx, e.client, call, secret)
	if err != nil {
		return nil, err
	}
	if _, ok := payload.(map[string]any); !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "NewsCatcher returned a non-object JSON response.")
	}

	return payload, nil
}
