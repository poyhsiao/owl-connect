package marketing

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const dealmachineAPIBaseURL = "https://api.v2.dealmachine.com/v1"

type dealmachineExecutor struct {
	client  *http.Client
	baseURL string
}

func NewDealmachineExecutor() *dealmachineExecutor {
	return &dealmachineExecutor{client: http.DefaultClient, baseURL: dealmachineAPIBaseURL}
}

var dealmachineActionNames = map[string]bool{
	"dealmachine.get_account":       true,
	"dealmachine.list_filters":      true,
	"dealmachine.list_fields":       true,
	"dealmachine.get_property":      true,
	"dealmachine.count_properties":  true,
	"dealmachine.search_properties": true,
}

func (e *dealmachineExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !dealmachineActionNames[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "DealMachine", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	method, path := http.MethodGet, ""
	var query url.Values
	var body any
	switch req.ActionID {
	case "dealmachine.get_account":
		path = "/account"
	case "dealmachine.list_filters":
		path = "/filters"
		query = dealmachineQuery(req.Input)
	case "dealmachine.list_fields":
		path = "/fields"
		query = dealmachineQuery(req.Input)
	case "dealmachine.get_property":
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		path = "/properties/" + providers.JSEncode(id)
		query = url.Values{}
		if enrich, ok := req.Input["enrich"].(bool); ok {
			query.Set("enrich", strconv.FormatBool(enrich))
		}
		if audience := providers.ProviderOptionalString(req.Input, "contact_audience"); audience != "" {
			query.Set("contact_audience", audience)
		}
		if fields, ok := req.Input["fields"].([]any); ok {
			names := make([]string, 0, len(fields))
			for _, field := range fields {
				if text, ok := field.(string); ok {
					names = append(names, text)
				}
			}
			query.Set("fields", strings.Join(names, ","))
		}
	case "dealmachine.count_properties":
		method, path, body = http.MethodPost, "/properties/search/count", req.Input
	case "dealmachine.search_properties":
		method, path, body = http.MethodPost, "/properties/search", req.Input
	}

	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{auth.HeaderName: auth.HeaderValue}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		message := dealmachineErrorMessage(payload)
		if message == "" {
			message = strings.TrimSpace(string(raw))
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}

	if req.ActionID == "dealmachine.get_account" {
		record, _ := payload.(map[string]any)
		data, ok := record["data"].(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(
				providers.ProviderStatusError(http.StatusBadGateway, "DealMachine account data is not an object."), secret)
		}
		return data, nil
	}

	return payload, nil
}

func dealmachineQuery(input map[string]any) url.Values {
	query := url.Values{}
	for key, value := range input {
		switch typed := value.(type) {
		case string:
			if typed != "" {
				query.Set(key, typed)
			}
		case bool:
			query.Set(key, strconv.FormatBool(typed))
		case float64:
			query.Set(key, strconv.FormatFloat(typed, 'f', -1, 64))
		case int:
			query.Set(key, strconv.Itoa(typed))
		}
	}

	return query
}

func dealmachineErrorMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	if nested, ok := record["error"].(map[string]any); ok {
		if message, ok := nested["message"].(string); ok && message != "" {
			return message
		}
	}
	if message, ok := record["message"].(string); ok {
		return message
	}

	return ""
}
