package marketing

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const sendlaneAPIBaseURL = "https://api.sendlane.com/v2"

type sendlaneRoute struct {
	method      string
	path        string
	pathField   string
	queryFields []string
	bodyFields  []string
}

var sendlaneRoutes = map[string]sendlaneRoute{
	"sendlane.list_lists":          {path: "/lists", queryFields: []string{"limit", "page"}},
	"sendlane.get_list":            {path: "/lists", pathField: "listId"},
	"sendlane.create_list":         {method: http.MethodPost, path: "/lists", bodyFields: []string{"name", "description"}},
	"sendlane.update_list":         {method: http.MethodPut, path: "/lists", pathField: "listId", bodyFields: []string{"name", "description"}},
	"sendlane.delete_list":         {method: http.MethodDelete, path: "/lists", pathField: "listId"},
	"sendlane.list_tags":           {path: "/tags"},
	"sendlane.get_tag":             {path: "/tags", pathField: "tagId"},
	"sendlane.create_tag":          {method: http.MethodPost, path: "/tags", bodyFields: []string{"name"}},
	"sendlane.update_tag":          {method: http.MethodPatch, path: "/tags", pathField: "tagId", bodyFields: []string{"name"}},
	"sendlane.delete_tag":          {method: http.MethodDelete, path: "/tags", pathField: "tagId"},
	"sendlane.list_campaigns":      {path: "/campaigns"},
	"sendlane.get_campaign":        {path: "/campaigns", pathField: "campaignId"},
	"sendlane.list_custom_fields":  {path: "/custom-fields", queryFields: []string{"limit", "page"}},
	"sendlane.get_custom_field":    {path: "/custom-fields", pathField: "customFieldId"},
	"sendlane.create_custom_field": {method: http.MethodPost, path: "/custom-fields", bodyFields: []string{"name", "type"}},
	"sendlane.update_custom_field": {method: http.MethodPatch, path: "/custom-fields", pathField: "customFieldId", bodyFields: []string{"name", "type"}},
}

type sendlaneExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSendlaneExecutor() *sendlaneExecutor {
	return &sendlaneExecutor{client: http.DefaultClient, baseURL: sendlaneAPIBaseURL}
}

func (e *sendlaneExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := sendlaneRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, err := providers.ProviderAPIKey(req.Credentials, "Sendlane", true)
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	path := route.path
	if route.pathField != "" {
		id, err := providers.ProviderInputString(input, route.pathField)
		if err != nil {
			return nil, err
		}
		path += "/" + providers.JSEncode(id)
	}
	query := url.Values{}
	for _, key := range route.queryFields {
		if value, ok := input[key]; ok && value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	method := route.method
	if method == "" {
		method = http.MethodGet
	}
	headers := map[string]string{"Authorization": "Bearer " + secret, "accept": "application/json"}
	var body any
	if len(route.bodyFields) > 0 {
		payload := map[string]any{}
		for _, key := range route.bodyFields {
			if value, ok := input[key]; ok && value != nil {
				payload[key] = value
			}
		}
		if len(payload) > 0 {
			body = payload
			headers["content-type"] = "application/json"
		}
	}
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := sendlaneErrorMessage(payload)
		if message == "" {
			message = "Sendlane request failed."
		}
		return nil, providers.ProviderRedactError(sendlaneStatusError(status, message), secret)
	}
	if parseErr != nil {
		if strings.TrimSpace(string(raw)) == "" {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Sendlane returned invalid JSON."), secret)
	}
	return payload, nil
}

func sendlaneErrorMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"message", "error"} {
		if text := providers.ProviderStringOrEmpty(record[key]); text != "" {
			return text
		}
	}
	if data, ok := record["data"].(map[string]any); ok {
		return providers.ProviderStringOrEmpty(data["message"])
	}
	return ""
}

func sendlaneStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	return providers.ProviderStatusError(status, message)
}
