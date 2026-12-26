package productivity

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const issueBadgeDefaultBaseURL = "https://app.issuebadge.com/api/v1"

type issueBadgeExecutor struct {
	client  *http.Client
	baseURL string
}

func NewIssueBadgeExecutor() *issueBadgeExecutor {
	return &issueBadgeExecutor{client: http.DefaultClient, baseURL: issueBadgeDefaultBaseURL}
}

func (e *issueBadgeExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, apiKey, err := providers.ResolveAPIKeySecret(req.Credentials, "IssueBadge", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	method, path := http.MethodGet, ""
	var body any
	query := url.Values{}
	switch action := strings.TrimPrefix(req.ActionID, "issue_badge."); action {
	case "list_badges":
		path = "/badge/getall"
	case "issue_badge":
		if _, err := providers.ProviderInputString(req.Input, "badge_id"); err != nil {
			return nil, err
		}
		if _, err := providers.ProviderInputString(req.Input, "name"); err != nil {
			return nil, err
		}
		method, path, body = http.MethodPost, "/issue/create", req.Input
	case "list_issued_badges":
		path = "/issue/get"
		for key, value := range req.Input {
			switch typed := value.(type) {
			case string:
				if typed != "" {
					query.Set(key, typed)
				}
			case float64:
				query.Set(key, providers.ProviderStringValue(typed))
			case bool:
				query.Set(key, providers.ProviderStringValue(typed))
			}
		}
	case "get_issued_badge":
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		if id == "." || id == ".." {
			return nil, contract.Errorf(contract.ErrInvalidInput, "id cannot be a dot path segment.")
		}
		path = "/issue/get/" + providers.JSEncode(id)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	requestURL := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		requestURL += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: requestURL, Headers: map[string]string{"authorization": auth.HeaderValue}, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	payload, err := providers.ProviderJSONObject(raw, "IssueBadge")
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	message := strings.Join([]string{
		providers.ProviderStringOrEmpty(payload["message"]),
		providers.ProviderStringOrEmpty(payload["error"]),
	}, ": ")
	message = strings.Trim(message, ": ")
	if status < 200 || status >= 300 {
		if message == "" {
			message = http.StatusText(status)
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), apiKey)
	}
	if success, ok := payload["success"].(bool); ok && !success {
		if message == "" {
			message = "IssueBadge request failed."
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, message), apiKey)
	}

	return payload, nil
}
