package marketing

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const validemailAPIBaseURL = "https://api.validemail.net"

type validemailExecutor struct {
	client  *http.Client
	baseURL string
}

func NewValidemailExecutor() *validemailExecutor {
	return &validemailExecutor{client: http.DefaultClient, baseURL: validemailAPIBaseURL}
}

func (e *validemailExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "ValidEmail", providers.APIKeyQuery("token"))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}

	var path string
	query := url.Values{}
	var timeout time.Duration
	switch strings.TrimPrefix(req.ActionID, "validemail.") {
	case "get_balance":
		path = "/balance"
	case "verify_email":
		email, err := providers.ProviderInputString(input, "email")
		if err != nil {
			return nil, err
		}
		path = "/"
		query.Set("email", email)
		timeout = 90 * time.Second
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	query.Set(auth.QueryName, auth.QueryValue)
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     providers.ProviderURL(e.baseURL, path, query),
		Timeout: timeout,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderRedactKey(providers.ProviderRESTMessage(raw), secret)
		if message == "" {
			message = "ValidEmail request failed"
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	record, err := providers.ProviderJSONObject(raw, "ValidEmail")
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	return record, nil
}
