package marketing

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const moosendAPIBaseURL = "https://api.moosend.com/v3"

var (
	moosendActionNames = map[string]bool{
		"moosend.add_subscriber":          true,
		"moosend.get_subscriber_by_email": true,
		"moosend.list_mailing_lists":      true,
		"moosend.list_subscribers":        true,
	}
	moosendSortBy   = map[string]bool{"Name": true, "Subject": true, "Status": true, "DeliveredOn": true, "CreatedOn": true}
	moosendSortMode = map[string]bool{"ASC": true, "DESC": true}
	moosendStatuses = map[string]bool{"Subscribed": true, "Unsubscribed": true, "Bounced": true, "Removed": true}
)

type moosendExecutor struct {
	client  *http.Client
	baseURL string
}

func NewMoosendExecutor() *moosendExecutor {
	return &moosendExecutor{client: http.DefaultClient, baseURL: moosendAPIBaseURL}
}

func (e *moosendExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !moosendActionNames[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Moosend", providers.APIKeyQuery("apikey"))
	if err != nil {
		return nil, err
	}

	method, path := http.MethodGet, ""
	query := url.Values{}
	var body map[string]any
	switch req.ActionID {
	case "moosend.list_mailing_lists":
		path = "/lists.json"
		if _, ok := req.Input["WithStatistics"].(bool); ok {
			query.Set("WithStatistics", "true")
		}
		if sortBy := providers.ProviderOptionalString(req.Input, "SortBy"); sortBy != "" {
			if !moosendSortBy[sortBy] {
				return nil, contract.Errorf(contract.ErrInvalidInput, "SortBy must be one of Name, Subject, Status, DeliveredOn, CreatedOn.")
			}
			query.Set("SortBy", sortBy)
		}
		if mode := providers.ProviderOptionalString(req.Input, "SortMethod"); mode != "" {
			if !moosendSortMode[mode] {
				return nil, contract.Errorf(contract.ErrInvalidInput, "SortMethod must be ASC or DESC.")
			}
			query.Set("SortMethod", mode)
		}
	case "moosend.list_subscribers":
		listID, err := providers.ProviderInputString(req.Input, "MailingListID")
		if err != nil {
			return nil, err
		}
		status, err := providers.ProviderInputString(req.Input, "Status")
		if err != nil {
			return nil, err
		}
		if !moosendStatuses[status] {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Status must be Subscribed, Unsubscribed, Bounced, or Removed.")
		}
		path = "/lists/" + providers.JSEncode(listID) + "/subscribers/" + providers.JSEncode(status) + ".json"
		if n, ok, err := providers.ProviderOptionalNumber(req.Input, "Page"); err != nil {
			return nil, err
		} else if ok {
			query.Set("Page", providers.ProviderStringValue(n))
		}
		if n, ok, err := providers.ProviderOptionalNumber(req.Input, "PageSize"); err != nil {
			return nil, err
		} else if ok {
			query.Set("PageSize", providers.ProviderStringValue(n))
		}
	case "moosend.get_subscriber_by_email":
		listID, err := providers.ProviderInputString(req.Input, "MailingListID")
		if err != nil {
			return nil, err
		}
		email, err := providers.ProviderInputString(req.Input, "Email")
		if err != nil {
			return nil, err
		}
		path = "/subscribers/" + providers.JSEncode(listID) + "/view.json"
		query.Set("Email", email)
	case "moosend.add_subscriber":
		listID, err := providers.ProviderInputString(req.Input, "MailingListID")
		if err != nil {
			return nil, err
		}
		email, err := providers.ProviderInputString(req.Input, "Email")
		if err != nil {
			return nil, err
		}
		body = map[string]any{"Email": email}
		if format := providers.ProviderOptionalString(req.Input, "Format"); format != "" && format != "json" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Format must be json.")
		}
		for _, key := range []string{"Name", "HasExternalDoubleOptIn", "CustomFields", "Tags", "Preferences"} {
			value, ok := req.Input[key]
			if !ok || value == nil {
				continue
			}
			if strings.HasSuffix(key, "Fields") || key == "Tags" || key == "Preferences" {
				list, ok := value.([]any)
				if !ok {
					return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a string array.", key)
				}
				for _, item := range list {
					if _, ok := item.(string); !ok {
						return nil, contract.Errorf(contract.ErrInvalidInput, "%s items must be strings.", key)
					}
				}
			}
			body[key] = value
		}
		method, path = http.MethodPost, "/subscribers/"+providers.JSEncode(listID)+"/subscribe.json"
	}

	query.Set(auth.QueryName, auth.QueryValue)
	headers := map[string]string{"accept": "application/json"}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	target := e.baseURL + path + "?" + query.Encode()
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONObject(raw, "Moosend")
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if code, ok := payload["Code"].(float64); ok && code != 0 {
		message := providers.ProviderOptionalString(payload, "Error")
		if message == "" {
			message = "Moosend request failed."
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, providers.ProviderRedactKey(message, secret)), secret)
	}
	if message := providers.ProviderOptionalString(payload, "Error"); message != "" {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, providers.ProviderRedactKey(message, secret)), secret)
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderRedactKey(strings.TrimSpace(string(raw)), secret)
		if len(message) > 200 {
			message = message[:200]
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}

	return payload, nil
}
