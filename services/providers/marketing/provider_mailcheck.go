package marketing

import (
	"context"
	"net/http"

	"app/services/contract"
	"app/services/providers"
)

const mailcheckBaseURL = "https://api.usercheck.com"

type mailcheckExecutor struct {
	client  *http.Client
	baseURL string
}

func NewMailcheckExecutor() *mailcheckExecutor {
	return &mailcheckExecutor{client: http.DefaultClient, baseURL: mailcheckBaseURL}
}

func (e *mailcheckExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Mailcheck", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	var path, key string
	switch req.ActionID {
	case "mailcheck.get_status":
		path, key = "/status", "status"
	case "mailcheck.verify_email":
		email, err := providers.ProviderInputString(req.Input, "email")
		if err != nil {
			return nil, err
		}
		path, key = "/email/"+providers.JSEncode(email), "email"
	case "mailcheck.validate_domain":
		domain, err := providers.ProviderInputString(req.Input, "domain")
		if err != nil {
			return nil, err
		}
		path, key = "/domain/"+providers.JSEncode(domain), "domain"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	raw, _, err := providers.ProviderRESTCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     e.baseURL + path,
		Headers: map[string]string{"Authorization": auth.HeaderValue},
	}, "Mailcheck", secret, false)
	if err != nil {
		return nil, err
	}
	record, err := providers.ProviderJSONObject(raw, "Mailcheck response")
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	return map[string]any{key: record}, nil
}
