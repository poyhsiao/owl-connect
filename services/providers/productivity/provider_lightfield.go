package productivity

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	lightfieldAPIBaseURL = "https://api.lightfield.app"
	lightfieldAPIVersion = "2025-01-01"
)

type lightfieldExecutor struct {
	client  *http.Client
	baseURL string
}

func NewLightfieldExecutor() *lightfieldExecutor {
	return &lightfieldExecutor{client: http.DefaultClient, baseURL: lightfieldAPIBaseURL}
}

func (e *lightfieldExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "lightfield.get_api_key_metadata", "lightfield.list_object_definitions",
		"lightfield.list_custom_object_records", "lightfield.get_custom_object_record",
		"lightfield.list_accounts", "lightfield.get_account", "lightfield.list_contacts",
		"lightfield.get_contact", "lightfield.list_opportunities", "lightfield.get_opportunity":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Lightfield", providers.APIKeyHeader("authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	path := ""
	query := url.Values{}
	switch req.ActionID {
	case "lightfield.get_api_key_metadata":
		path = "/v1/auth/validate"
	case "lightfield.list_object_definitions":
		path = "/v1/objects"
	case "lightfield.list_accounts", "lightfield.list_contacts", "lightfield.list_opportunities":
		path = lightfieldCollectionPath(req.ActionID)
		lightfieldListQuery(query, req.Input)
	case "lightfield.get_account", "lightfield.get_contact", "lightfield.get_opportunity":
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		path = lightfieldCollectionPath(req.ActionID) + "/" + providers.JSEncode(id)
	case "lightfield.list_custom_object_records":
		slug, err := providers.ProviderInputString(req.Input, "entitySlug")
		if err != nil {
			return nil, err
		}
		path = "/v1/objects/" + providers.JSEncode(slug)
		lightfieldListQuery(query, req.Input)
	case "lightfield.get_custom_object_record":
		slug, err := providers.ProviderInputString(req.Input, "entitySlug")
		if err != nil {
			return nil, err
		}
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		path = "/v1/objects/" + providers.JSEncode(slug) + "/values/" + providers.JSEncode(id)
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet, URL: target,
		Headers: map[string]string{
			auth.HeaderName:      auth.HeaderValue,
			"lightfield-version": lightfieldAPIVersion,
		},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if parseErr != nil {
		if status < 200 || status >= 300 {
			payload = strings.TrimSpace(string(raw))
		} else {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Lightfield response was not valid JSON.")
		}
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderRedactKey(lightfieldErrorMessage(payload, status), secret)
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	switch req.ActionID {
	case "lightfield.get_api_key_metadata":
		record, ok := payload.(map[string]any)
		if !ok || record["active"] != true || (record["subjectType"] != "user" && record["subjectType"] != "workspace") ||
			record["tokenType"] != "api_key" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Lightfield returned invalid API key metadata.")
		}
		return map[string]any{
			"active": true, "subjectType": record["subjectType"], "tokenType": record["tokenType"],
			"scopes": record["scopes"],
		}, nil
	case "lightfield.list_object_definitions":
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Lightfield object definitions must be an object.")
		}
		data, _ := record["data"].([]any)
		if data == nil {
			data = []any{}
		}
		return map[string]any{"definitions": data}, nil
	case "lightfield.list_accounts", "lightfield.list_contacts", "lightfield.list_opportunities",
		"lightfield.list_custom_object_records":
		return lightfieldNormalizeList(payload)
	default:
		return map[string]any{"record": payload}, nil
	}
}

func lightfieldCollectionPath(action string) string {
	switch action {
	case "lightfield.list_accounts":
		return "/v1/accounts"
	case "lightfield.get_account":
		return "/v1/accounts"
	case "lightfield.list_contacts":
		return "/v1/contacts"
	case "lightfield.get_contact":
		return "/v1/contacts"
	case "lightfield.list_opportunities":
		return "/v1/opportunities"
	case "lightfield.get_opportunity":
		return "/v1/opportunities"
	default:
		return ""
	}
}

func lightfieldNormalizeList(payload any) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Lightfield list response must be an object.")
	}
	data, _ := record["data"].([]any)
	if data == nil {
		data = []any{}
	}
	object, _ := record["object"].(string)
	total, _ := record["totalCount"].(float64)
	return map[string]any{"records": data, "object": object, "totalCount": total}, nil
}

func lightfieldListQuery(query url.Values, input map[string]any) {
	for _, field := range []string{"limit", "offset"} {
		if value, ok := input[field]; ok && value != nil {
			query.Set(field, providers.ProviderStringValue(value))
		}
	}
	if filters, ok := input["filters"].(map[string]any); ok {
		for key, value := range filters {
			if value != nil {
				query.Set(key, providers.ProviderStringValue(value))
			}
		}
	}
}

func lightfieldErrorMessage(payload any, status int) string {
	if record, ok := payload.(map[string]any); ok {
		for _, key := range []string{"message", "error", "detail"} {
			if value := providers.ProviderOptionalString(record, key); value != "" {
				return value
			}
		}
	}
	if text, ok := payload.(string); ok {
		return text
	}
	return ""
}
