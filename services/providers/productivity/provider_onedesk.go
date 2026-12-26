package productivity

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const onedeskDefaultBaseURL = "https://app.onedesk.com"

type onedeskExecutor struct {
	client  *http.Client
	baseURL string
}

func NewOnedeskExecutor() *onedeskExecutor {
	return &onedeskExecutor{client: http.DefaultClient}
}

func (e *onedeskExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "OneDesk", providers.APIKeyHeader("OD-Public-API-Key", ""))
	if err != nil {
		return nil, err
	}
	baseURL := e.baseURL
	if baseURL == "" {
		baseURL = onedeskDefaultBaseURL
	}
	input := req.Input
	method := http.MethodGet
	path := ""
	var body any
	switch req.ActionID {
	case "onedesk.get_organization_profile":
		path = "/rest/public/organization/profileAndPolicy"
	case "onedesk.filter_projects":
		method, path = http.MethodPost, "/rest/public/projects/filter"
		filter, err := onedeskFilterBody(input)
		if err != nil {
			return nil, err
		}
		body = filter
	case "onedesk.filter_items":
		method, path = http.MethodPost, "/rest/public/items/filter"
		itemTypes, ok := input["itemTypes"].([]any)
		if !ok || len(itemTypes) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "itemTypes must be a non-empty array.")
		}
		filter, err := onedeskFilterBody(input)
		if err != nil {
			return nil, err
		}
		filter["itemType"] = itemTypes
		body = filter
	case "onedesk.get_project", "onedesk.get_item":
		collection := "projects"
		if req.ActionID == "onedesk.get_item" {
			collection = "items"
		}
		if externalID := providers.ProviderOptionalString(input, "externalId"); externalID != "" {
			path = "/rest/public/" + collection + "/externalId/" + providers.JSEncode(externalID)
		} else if id, ok := input["id"]; ok && id != nil {
			text := providers.ProviderStringValue(id)
			if number, ok := id.(int); ok {
				text = strconv.Itoa(number)
			}
			if text == "" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "id must be a non-empty string or integer.")
			}
			path = "/rest/public/" + collection + "/id/" + providers.JSEncode(text)
		} else {
			return nil, contract.Errorf(contract.ErrInvalidInput, "id or externalId is required.")
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     strings.TrimRight(baseURL, "/") + path,
		Body:    body,
		Headers: map[string]string{"OD-Public-API-Key": auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	object, err := providers.ProviderJSONObject(raw, "OneDesk")
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < http.StatusOK || status >= http.StatusMultipleChoices {
		message := onedeskErrorMessage(object)
		if message == "" {
			message = "OneDesk request failed."
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}

	switch req.ActionID {
	case "onedesk.get_organization_profile":
		return map[string]any{
			"code": providers.ProviderNullableString(object["code"]),
			"data": providers.ProviderNullableObject(object["data"]),
			"raw":  object,
		}, nil
	case "onedesk.filter_projects", "onedesk.filter_items":
		return map[string]any{
			"code":                         providers.ProviderNullableString(object["code"]),
			"externalIds":                  onedeskStringArray(object["data"]),
			"totalNum":                     onedeskNullableInt(object["totalNum"]),
			"appliedPropertyFilters":       onedeskObjectArray(object["appliedPropertyFilters"]),
			"appliedCustomFieldFilters":    onedeskObjectArray(object["appliedCustomFieldFilters"]),
			"notAppliedPropertyFilters":    onedeskStringArray(object["notAppliedPropertyFilters"]),
			"notAppliedCustomFieldFilters": onedeskStringArray(object["notAppliedCustomFieldFilters"]),
			"raw":                          object,
		}, nil
	default:
		detail, ok := object["data"].(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "OneDesk detail response did not include data."), secret)
		}
		key := "project"
		if req.ActionID == "onedesk.get_item" {
			key = "item"
		}
		return map[string]any{
			"code": providers.ProviderNullableString(object["code"]),
			key:    detail,
			"raw":  object,
		}, nil
	}
}

func onedeskFilterBody(input map[string]any) (map[string]any, error) {
	body := map[string]any{}
	if limit, ok, err := providers.ProviderOptionalInt(input, "limit"); err != nil || ok && (limit < 1 || limit > 200) {
		return nil, contract.Errorf(contract.ErrInvalidInput, "limit must be between 1 and 200.")
	} else if ok {
		body["limit"] = limit
	}
	if offset, ok, err := providers.ProviderOptionalInt(input, "offset"); err != nil || ok && offset < 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "offset must be non-negative.")
	} else if ok {
		body["offset"] = offset
	}
	if properties, ok := input["properties"].([]any); ok {
		body["properties"] = properties
	}
	if customFields, ok := input["customFields"].([]any); ok {
		normalized := make([]any, 0, len(customFields))
		for _, field := range customFields {
			entry, ok := field.(map[string]any)
			if !ok {
				normalized = append(normalized, field)
				continue
			}
			converted := make(map[string]any, len(entry))
			for key, value := range entry {
				if key == "name" {
					converted["property"] = value
					continue
				}
				converted[key] = value
			}
			normalized = append(normalized, converted)
		}
		body["customFields"] = normalized
	}
	if flag, ok := input["isAsc"].(bool); ok {
		body["isAsc"] = flag
	}
	return body, nil
}

func onedeskErrorMessage(object map[string]any) string {
	for _, key := range []string{"message", "error", "detail", "code"} {
		if text := providers.ProviderOptionalString(object, key); text != "" {
			return text
		}
	}
	return ""
}

func onedeskNullableInt(value any) any {
	if number, ok := value.(float64); ok && number == float64(int(number)) {
		return int(number)
	}
	return nil
}

func onedeskStringArray(value any) []any {
	items, _ := value.([]any)
	out := make([]any, 0, len(items))
	for _, item := range items {
		if text, ok := item.(string); ok {
			out = append(out, text)
		}
	}
	return out
}

func onedeskObjectArray(value any) []any {
	items, _ := value.([]any)
	out := make([]any, 0, len(items))
	for _, item := range items {
		if object, ok := item.(map[string]any); ok {
			out = append(out, object)
		}
	}
	return out
}
