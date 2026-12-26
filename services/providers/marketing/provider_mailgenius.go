package marketing

import (
	"context"
	"net/http"
	"net/url"

	"app/services/contract"
	"app/services/providers"
)

const mailgeniusBaseURL = "https://app.mailgenius.com"

type mailgeniusExecutor struct {
	client  *http.Client
	baseURL string
}

func NewMailgeniusExecutor() *mailgeniusExecutor {
	return &mailgeniusExecutor{client: http.DefaultClient, baseURL: mailgeniusBaseURL}
}

func (e *mailgeniusExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "MailGenius", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	var path string
	var query url.Values
	switch req.ActionID {
	case "mailgenius.get_daily_limit":
		path = "/external/api/daily_limit"
	case "mailgenius.create_email_audit":
		path = "/external/api/email-audit"
	case "mailgenius.get_email_result":
		slug, err := providers.ProviderInputString(req.Input, "slug")
		if err != nil {
			return nil, err
		}
		path = "/external/api/email-result/" + providers.JSEncode(slug)
	case "mailgenius.list_email_audits":
		path = "/external/api/audits"
		query = url.Values{}
		for field, name := range map[string]string{
			"fromTimestamp": "from", "toTimestamp": "to", "page": "page", "perPage": "per_page",
		} {
			if value, ok, err := providers.ProviderOptionalNumber(req.Input, field); err != nil {
				return nil, err
			} else if ok {
				query.Set(name, providers.ProviderStringValue(value))
			}
		}
		if used, ok, err := providers.ProviderOptionalBool(req.Input, "used"); err != nil {
			return nil, err
		} else if ok {
			query.Set("used", providers.ProviderStringValue(used))
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, _, err := providers.ProviderRESTCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"Authorization": auth.HeaderValue},
	}, "MailGenius", secret, false)
	if err != nil {
		return nil, err
	}
	record, err := providers.ProviderJSONObject(raw, "MailGenius response")
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	switch req.ActionID {
	case "mailgenius.get_daily_limit":
		return map[string]any{"dailyLimit": record}, nil
	case "mailgenius.create_email_audit":
		return map[string]any{"audit": record}, nil
	case "mailgenius.get_email_result":
		return map[string]any{"result": record}, nil
	default:
		tests, _ := record["test_emails"].([]any)
		emails := make([]any, 0, len(tests))
		for _, item := range tests {
			if object, ok := item.(map[string]any); ok {
				emails = append(emails, object)
			}
		}
		return map[string]any{"testEmails": emails, "raw": record}, nil
	}
}
