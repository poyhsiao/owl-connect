package knowledge

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const newsdataIOAPIBaseURL = "https://newsdata.io"

type newsdataIOExecutor struct {
	client  *http.Client
	baseURL string
}

func NewNewsdataIOExecutor() *newsdataIOExecutor {
	return &newsdataIOExecutor{client: http.DefaultClient, baseURL: newsdataIOAPIBaseURL}
}

var newsdataIOPaths = map[string]string{
	"newsdata_io.get_latest_news":     "/api/1/latest",
	"newsdata_io.search_news_archive": "/api/1/archive",
	"newsdata_io.list_crypto_news":    "/api/1/crypto",
	"newsdata_io.list_news_sources":   "/api/1/sources",
}

func (e *newsdataIOExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	path, ok := newsdataIOPaths[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "NewsData.io", providers.APIKeyQuery("apikey"))
	if err != nil {
		return nil, err
	}

	query := url.Values{}
	query.Set(auth.QueryName, auth.QueryValue)
	for key, value := range req.Input {
		text := newsdataIOString(value)
		if text != "" {
			query.Set(key, text)
		}
	}
	call := providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     e.baseURL + path + "?" + query.Encode(),
		Headers: map[string]string{"accept": "application/json"},
	}
	value, err := providers.ProviderRequestJSON(ctx, e.client, call, secret)
	if err != nil {
		return nil, err
	}
	if object, ok := value.(map[string]any); ok && strings.EqualFold(providers.ProviderOptionalString(object, "status"), "error") {
		message := providers.ProviderOptionalString(object, "message")
		if message == "" {
			message = providers.ProviderOptionalString(object, "results")
		}
		if message == "" {
			message = "NewsData.io request failed."
		}
		return nil, providers.ProviderRedactError(
			providers.ProviderStatusError(http.StatusBadRequest, providers.ProviderRedactKey(message, secret)),
			secret,
		)
	}

	return value, nil
}

func newsdataIOString(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(typed)
	case int:
		return strconv.Itoa(typed)
	default:
		return ""
	}
}
