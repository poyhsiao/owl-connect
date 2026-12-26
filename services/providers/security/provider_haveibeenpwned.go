package security

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const haveibeenpwnedAPIBaseURL = "https://haveibeenpwned.com/api/v3"

type haveibeenpwnedExecutor struct {
	client  *http.Client
	baseURL string
}

func NewHaveibeenpwnedExecutor() *haveibeenpwnedExecutor {
	return &haveibeenpwnedExecutor{client: http.DefaultClient, baseURL: haveibeenpwnedAPIBaseURL}
}

func (e *haveibeenpwnedExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	_, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Have I Been Pwned", providers.APIKeyHeader("hibp-api-key", ""))
	if err != nil {
		return nil, err
	}

	path, query := "", url.Values{}
	switch req.ActionID {
	case "haveibeenpwned.list_breaches":
		path = "/breaches"
		haveibeenpwnedSet(query, "Domain", req.Input["domain"])
		haveibeenpwnedSet(query, "IsSpamList", req.Input["isSpamList"])
	case "haveibeenpwned.get_breach":
		name, err := providers.ProviderInputString(req.Input, "name")
		if err != nil {
			return nil, err
		}
		path = "/breach/" + providers.JSEncode(name)
	case "haveibeenpwned.get_latest_breach":
		path = "/latestBreach"
	case "haveibeenpwned.list_data_classes":
		path = "/dataClasses"
	case "haveibeenpwned.search_breached_account":
		email, err := providers.ProviderInputString(req.Input, "emailAddress")
		if err != nil {
			return nil, err
		}
		path = "/breachedAccount/" + providers.JSEncode(email)
		query.Set("truncateResponse", "false")
		haveibeenpwnedSet(query, "Domain", req.Input["domain"])
		haveibeenpwnedSet(query, "IncludeUnverified", req.Input["includeUnverified"])
	case "haveibeenpwned.list_pastes_for_account":
		email, err := providers.ProviderInputString(req.Input, "emailAddress")
		if err != nil {
			return nil, err
		}
		path = "/pasteAccount/" + providers.JSEncode(email)
	case "haveibeenpwned.get_subscription_status":
		path = "/subscription/status"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	responseHeaders := http.Header{}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet, URL: target,
		Headers:        map[string]string{"hibp-api-key": secret, "accept": "application/json"},
		ResponseHeader: &responseHeaders,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	emptyNotFound := req.ActionID == "haveibeenpwned.search_breached_account" ||
		req.ActionID == "haveibeenpwned.list_pastes_for_account"
	if status == http.StatusNotFound && emptyNotFound {
		if req.ActionID == "haveibeenpwned.search_breached_account" {
			return map[string]any{"breaches": []any{}}, nil
		}
		return map[string]any{"pastes": []any{}}, nil
	}
	if status < 200 || status >= 300 {
		message := haveibeenpwnedErrorMessage(payload, status)
		if status == http.StatusTooManyRequests {
			message += " Retry after " + responseHeaders.Get("Retry-After") + " seconds."
		}
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(message, secret))
	}
	if parseErr != nil {
		return nil, parseErr
	}

	switch req.ActionID {
	case "haveibeenpwned.list_breaches", "haveibeenpwned.search_breached_account":
		items, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "HIBP breach response must be an array.")
		}
		return map[string]any{"breaches": items}, nil
	case "haveibeenpwned.get_breach", "haveibeenpwned.get_latest_breach":
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "HIBP breach response must be an object.")
		}
		return map[string]any{"breach": record}, nil
	case "haveibeenpwned.list_data_classes":
		items, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "HIBP dataClasses response must be an array.")
		}
		return map[string]any{"dataClasses": items}, nil
	case "haveibeenpwned.list_pastes_for_account":
		items, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "HIBP paste response must be an array.")
		}
		return map[string]any{"pastes": items}, nil
	case "haveibeenpwned.get_subscription_status":
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "HIBP subscription response must be an object.")
		}
		return map[string]any{"subscription": record}, nil
	default:
		return payload, nil
	}
}

func haveibeenpwnedSet(query url.Values, key string, value any) {
	switch typed := value.(type) {
	case nil:
		return
	case string:
		if strings.TrimSpace(typed) != "" {
			query.Set(key, typed)
		}
	case bool:
		query.Set(key, fmt.Sprint(typed))
	case int:
		query.Set(key, fmt.Sprint(typed))
	case float64:
		query.Set(key, fmt.Sprint(int64(typed)))
	}
}

func haveibeenpwnedErrorMessage(payload any, status int) string {
	if record, ok := payload.(map[string]any); ok {
		for _, key := range []string{"message", "error"} {
			if text, ok := record[key].(string); ok && text != "" {
				return text
			}
		}
	}
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return text
	}

	return fmt.Sprintf("Have I Been Pwned request failed with status %d", status)
}
