package marketing

import (
	"context"
	"net/http"
	"net/url"

	"app/services/contract"
	"app/services/providers"
)

const mailerliteBaseURL = "https://connect.mailerlite.com/api"

type mailerliteExecutor struct {
	client  *http.Client
	baseURL string
}

func NewMailerliteExecutor() *mailerliteExecutor {
	return &mailerliteExecutor{client: http.DefaultClient, baseURL: mailerliteBaseURL}
}

func (e *mailerliteExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "MailerLite", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	call := providers.ProviderCall{
		Headers: map[string]string{"Authorization": auth.HeaderValue},
	}
	var query url.Values
	var noContent bool
	switch req.ActionID {
	case "mailerlite.list_subscribers":
		call.Method, call.URL = http.MethodGet, e.baseURL+"/subscribers"
		query = url.Values{}
		setOptionalQuery(query, req.Input, map[string]string{
			"status": "filter[status]", "limit": "limit", "cursor": "cursor",
		})
		if include, ok, err := providers.ProviderOptionalBool(req.Input, "include_groups"); err != nil {
			return nil, err
		} else if ok && include {
			query.Set("include", "groups")
		}
	case "mailerlite.get_subscriber":
		id, err := providers.ProviderInputString(req.Input, "subscriber_id_or_email")
		if err != nil {
			return nil, err
		}
		call.Method, call.URL = http.MethodGet, e.baseURL+"/subscribers/"+providers.JSEncode(id)
	case "mailerlite.upsert_subscriber":
		email, err := providers.ProviderInputString(req.Input, "email")
		if err != nil {
			return nil, err
		}
		body := providers.ProviderPickMap(req.Input, "fields", "groups", "status", "subscribed_at", "ip_address",
			"opted_in_at", "optin_ip", "unsubscribed_at")
		body["email"] = email
		if resubscribe, ok, err := providers.ProviderOptionalBool(req.Input, "resubscribe"); err != nil {
			return nil, err
		} else if ok && resubscribe {
			body["resubscribe"] = true
		}
		call.Method, call.URL, call.Body = http.MethodPost, e.baseURL+"/subscribers", providers.ProviderCompactMap(body)
	case "mailerlite.update_subscriber":
		id, err := providers.ProviderInputString(req.Input, "subscriber_id")
		if err != nil {
			return nil, err
		}
		call.Method, call.URL = http.MethodPut, e.baseURL+"/subscribers/"+providers.JSEncode(id)
		call.Body = providers.ProviderPickMap(req.Input, "fields", "groups", "status", "subscribed_at", "ip_address",
			"opted_in_at", "optin_ip", "unsubscribed_at")
	case "mailerlite.delete_subscriber":
		id, err := providers.ProviderInputString(req.Input, "subscriber_id")
		if err != nil {
			return nil, err
		}
		call.Method, call.URL, noContent = http.MethodDelete, e.baseURL+"/subscribers/"+providers.JSEncode(id), true
	case "mailerlite.list_groups":
		call.Method, call.URL = http.MethodGet, e.baseURL+"/groups"
		query = url.Values{}
		setOptionalQuery(query, req.Input, map[string]string{
			"limit": "limit", "page": "page", "name": "filter[name]", "sort": "sort",
		})
	case "mailerlite.create_group":
		name, err := providers.ProviderInputString(req.Input, "name")
		if err != nil {
			return nil, err
		}
		call.Method, call.URL, call.Body = http.MethodPost, e.baseURL+"/groups", map[string]any{"name": name}
	case "mailerlite.update_group":
		id, err := providers.ProviderInputString(req.Input, "group_id")
		if err != nil {
			return nil, err
		}
		name, err := providers.ProviderInputString(req.Input, "name")
		if err != nil {
			return nil, err
		}
		call.Method, call.URL, call.Body = http.MethodPut, e.baseURL+"/groups/"+providers.JSEncode(id), map[string]any{"name": name}
	case "mailerlite.delete_group":
		id, err := providers.ProviderInputString(req.Input, "group_id")
		if err != nil {
			return nil, err
		}
		call.Method, call.URL, noContent = http.MethodDelete, e.baseURL+"/groups/"+providers.JSEncode(id), true
	case "mailerlite.list_group_subscribers":
		id, err := providers.ProviderInputString(req.Input, "group_id")
		if err != nil {
			return nil, err
		}
		call.Method, call.URL = http.MethodGet, e.baseURL+"/groups/"+providers.JSEncode(id)+"/subscribers"
		query = url.Values{}
		setOptionalQuery(query, req.Input, map[string]string{
			"status": "filter[status]", "limit": "limit", "cursor": "cursor",
		})
		if include, ok, err := providers.ProviderOptionalBool(req.Input, "include_groups"); err != nil {
			return nil, err
		} else if ok && include {
			query.Set("include", "groups")
		}
	case "mailerlite.add_subscriber_to_group":
		subscriberID, groupID, err := mailerliteSubscriberGroupIDs(req.Input)
		if err != nil {
			return nil, err
		}
		call.Method, call.URL = http.MethodPost, e.baseURL+"/subscribers/"+providers.JSEncode(subscriberID)+"/groups/"+providers.JSEncode(groupID)
	case "mailerlite.remove_subscriber_from_group":
		subscriberID, groupID, err := mailerliteSubscriberGroupIDs(req.Input)
		if err != nil {
			return nil, err
		}
		call.Method, call.URL, noContent = http.MethodDelete, e.baseURL+"/subscribers/"+providers.JSEncode(subscriberID)+"/groups/"+providers.JSEncode(groupID), true
	case "mailerlite.list_fields":
		call.Method, call.URL = http.MethodGet, e.baseURL+"/fields"
		query = url.Values{}
		setOptionalQuery(query, req.Input, map[string]string{
			"limit": "limit", "page": "page", "keyword": "filter[keyword]", "type": "filter[type]", "sort": "sort",
		})
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if len(query) > 0 {
		call.URL += "?" + query.Encode()
	}

	raw, _, err := providers.ProviderRESTCall(ctx, e.client, call, "MailerLite", secret, false)
	if err != nil {
		return nil, err
	}
	if noContent {
		return map[string]any{"success": true}, nil
	}

	return providers.ProviderJSONObject(raw, "MailerLite response")
}

func mailerliteSubscriberGroupIDs(input map[string]any) (string, string, error) {
	subscriberID, err := providers.ProviderInputString(input, "subscriber_id")
	if err != nil {
		return "", "", err
	}
	groupID, err := providers.ProviderInputString(input, "group_id")
	if err != nil {
		return "", "", err
	}

	return subscriberID, groupID, nil
}

func setOptionalQuery(query url.Values, input map[string]any, mapping map[string]string) {
	for inputKey, queryKey := range mapping {
		if value := input[inputKey]; value != nil {
			query.Set(queryKey, providers.ProviderQueryString(value))
		}
	}
}
