package productivity

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const formbricksBaseURL = "https://app.formbricks.com/api/v2"

type formbricksExecutor struct {
	client  *http.Client
	baseURL string
}

func NewFormbricksExecutor() *formbricksExecutor {
	return &formbricksExecutor{client: http.DefaultClient, baseURL: formbricksBaseURL}
}

func (e *formbricksExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Formbricks", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}

	var method, path string
	var body any
	query := url.Values{}
	switch req.ActionID {
	case "formbricks.get_me":
		path = "/me"
	case "formbricks.list_contact_attribute_keys":
		path = "/management/contact-attribute-keys"
		if value, ok, err := providers.ProviderOptionalInt(req.Input, "limit"); err != nil || (ok && (value < 1 || value > 250)) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "limit must be between 1 and 250.")
		}
		if value, ok, err := providers.ProviderOptionalInt(req.Input, "skip"); err != nil || (ok && value < 0) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "skip must be a non-negative integer.")
		}
		if value := providers.ProviderOptionalString(req.Input, "sortBy"); value != "" && value != "createdAt" && value != "updatedAt" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "sortBy must be createdAt or updatedAt.")
		}
		if value := providers.ProviderOptionalString(req.Input, "order"); value != "" && value != "asc" && value != "desc" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "order must be asc or desc.")
		}
		if value := providers.ProviderOptionalString(req.Input, "filterDateField"); value != "" && value != "createdAt" && value != "updatedAt" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "filterDateField must be createdAt or updatedAt.")
		}
		for _, key := range []string{"workspaceId", "environmentId", "limit", "skip", "sortBy", "order", "startDate", "endDate", "filterDateField"} {
			if value := req.Input[key]; value != nil {
				query.Set(key, fmt.Sprint(value))
			}
		}
	case "formbricks.get_contact_attribute_key", "formbricks.update_contact_attribute_key", "formbricks.delete_contact_attribute_key":
		id, err := providers.ProviderInputString(req.Input, "contactAttributeKeyId")
		if err != nil {
			return nil, err
		}
		path = "/management/contact-attribute-keys/" + providers.JSEncode(id)
		switch req.ActionID {
		case "formbricks.update_contact_attribute_key":
			method = http.MethodPut
			body = map[string]any{}
			if key := providers.ProviderOptionalString(req.Input, "key"); key != "" {
				body.(map[string]any)["key"] = key
			}
			for _, field := range []string{"name", "description"} {
				if value, ok := req.Input[field]; ok {
					body.(map[string]any)[field] = value
				}
			}
		case "formbricks.delete_contact_attribute_key":
			method = http.MethodDelete
		}
	case "formbricks.create_contact_attribute_key":
		workspace, err := providers.ProviderInputString(req.Input, "workspaceId")
		if err != nil {
			return nil, err
		}
		key, err := providers.ProviderInputString(req.Input, "key")
		if err != nil {
			return nil, err
		}
		if _, ok := req.Input["name"].(string); !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "name must be a string.")
		}
		if _, ok := req.Input["description"].(string); !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "description must be a string.")
		}
		method, path = http.MethodPost, "/management/contact-attribute-keys"
		body = map[string]any{
			"workspaceId": workspace, "key": key, "name": req.Input["name"], "description": req.Input["description"],
		}
		if env := providers.ProviderOptionalString(req.Input, "environmentId"); env != "" {
			body.(map[string]any)["environmentId"] = env
		}
	case "formbricks.create_contact":
		workspace, err := providers.ProviderInputString(req.Input, "workspaceId")
		if err != nil {
			return nil, err
		}
		attributes, ok := req.Input["attributes"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "attributes must be an object.")
		}
		method, path = http.MethodPost, "/management/contacts"
		body = map[string]any{"workspaceId": workspace, "attributes": attributes}
		if env := providers.ProviderOptionalString(req.Input, "environmentId"); env != "" {
			body.(map[string]any)["environmentId"] = env
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if method == "" {
		method = http.MethodGet
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Headers: map[string]string{"x-api-key": auth.HeaderValue},
		Body:    body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, decodeErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := formbricksErrorMessage(payload)
		if message == "" {
			message = "formbricks request failed with status " + strconv.Itoa(status)
		}
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(message, secret))
	}
	if decodeErr != nil {
		return nil, providers.ProviderRedactError(decodeErr, secret)
	}
	object, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "formbricks returned invalid JSON.")
	}

	switch req.ActionID {
	case "formbricks.get_me":
		orgID, _ := object["organizationId"].(string)
		if orgID == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "formbricks me payload is missing organizationId.")
		}
		access, _ := object["organizationAccess"].(map[string]any)
		control, _ := access["accessControl"].(map[string]any)
		read, okRead := control["read"].(bool)
		write, okWrite := control["write"].(bool)
		if !okRead || !okWrite {
			return nil, contract.Errorf(contract.ErrProviderRequest, "formbricks me payload is missing organizationAccess.accessControl.")
		}
		return map[string]any{
			"organizationId": orgID,
			"organizationAccess": map[string]any{
				"accessControl": map[string]any{"read": read, "write": write},
			},
			"workspaces":   formbricksWorkspaceList(object["workspaces"]),
			"environments": formbricksWorkspaceList(object["environments"]),
		}, nil
	case "formbricks.list_contact_attribute_keys":
		data, _ := object["data"].([]any)
		meta, _ := object["meta"].(map[string]any)
		keys := make([]any, 0, len(data))
		for _, item := range data {
			if record, ok := item.(map[string]any); ok {
				keys = append(keys, formbricksNormalizeKey(record))
			}
		}
		return map[string]any{
			"contactAttributeKeys": keys,
			"meta": map[string]any{
				"total":  formbricksMetaInt(meta, "total"),
				"limit":  formbricksMetaInt(meta, "limit"),
				"offset": formbricksMetaInt(meta, "offset"),
			},
		}, nil
	case "formbricks.create_contact":
		return map[string]any{"contact": formbricksNormalizeContact(object)}, nil
	default:
		return map[string]any{"contactAttributeKey": formbricksNormalizeKey(object)}, nil
	}
}

func formbricksWorkspaceList(value any) []any {
	list, ok := value.([]any)
	if !ok {
		return []any{}
	}
	out := make([]any, 0, len(list))
	for _, item := range list {
		if object, ok := item.(map[string]any); ok {
			out = append(out, map[string]any{
				"workspaceId":     object["workspaceId"],
				"environmentId":   formbricksNullableString(object["environmentId"]),
				"environmentType": object["environmentType"],
				"permission":      object["permission"],
				"projectId":       object["projectId"],
				"projectName":     object["projectName"],
			})
		}
	}

	return out
}

func formbricksNormalizeKey(object map[string]any) map[string]any {
	out := map[string]any{"raw": object}
	for _, key := range []string{"id", "createdAt", "updatedAt", "key", "type", "workspaceId"} {
		out[key] = object[key]
	}
	out["isUnique"] = object["isUnique"]
	out["name"] = formbricksNullableString(object["name"])
	out["description"] = formbricksNullableString(object["description"])
	out["environmentId"] = formbricksNullableString(object["environmentId"])

	return out
}

func formbricksNormalizeContact(object map[string]any) map[string]any {
	return map[string]any{
		"id":            object["id"],
		"createdAt":     object["createdAt"],
		"workspaceId":   object["workspaceId"],
		"environmentId": formbricksNullableString(object["environmentId"]),
		"attributes":    object["attributes"],
		"raw":           object,
	}
}

func formbricksNullableString(value any) any {
	if text, ok := value.(string); ok {
		return text
	}

	return nil
}

func formbricksMetaInt(object map[string]any, key string) float64 {
	value, _ := object[key].(float64)

	return value
}

func formbricksErrorMessage(payload any) string {
	if text, ok := payload.(string); ok && text != "" {
		return text
	}
	object, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"error", "message", "errorMessage"} {
		if value, ok := object[key].(string); ok && value != "" {
			return value
		}
	}

	return ""
}
