package productivity

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

var docusealBaseURLs = map[string]string{
	"com": "https://api.docuseal.com", "us": "https://api.docuseal.com", "eu": "https://api.docuseal.eu",
}

// DocusealExecutor implements DocuSeal template and submission actions.
type DocusealExecutor struct {
	Client   *http.Client
	BaseURLs map[string]string
}

func NewDocusealExecutor() *DocusealExecutor { return &DocusealExecutor{} }

func (e *DocusealExecutor) baseURL(region string) string {
	if e.BaseURLs != nil {
		if base, ok := e.BaseURLs[region]; ok {
			return base
		}
	}

	return docusealBaseURLs[region]
}

func (e *DocusealExecutor) client() *http.Client {
	if e.Client != nil {
		return e.Client
	}

	return http.DefaultClient
}

func (e *DocusealExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "docuseal.list_templates", "docuseal.get_template", "docuseal.create_submission":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	var credential struct {
		APIKey string `json:"apiKey"`
		Region string `json:"region"`
	}
	if strings.TrimSpace(req.Credentials) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The DocuSeal Connection has no api_key credential.")
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The DocuSeal Connection credential must be JSON with an apiKey.")
	}
	apiKey := strings.TrimSpace(credential.APIKey)
	if apiKey == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The DocuSeal Connection credential needs an apiKey.")
	}
	region := strings.ToLower(strings.TrimSpace(credential.Region))
	if region == "" {
		region = "com"
	}
	baseURL := e.baseURL(region)
	if baseURL == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The DocuSeal Connection region must be com or eu.")
	}
	headers := map[string]string{"X-Auth-Token": apiKey}

	switch req.ActionID {
	case "docuseal.list_templates":
		query, err := docusealListQuery(req.Input)
		if err != nil {
			return nil, err
		}
		endpoint := baseURL + "/templates"
		if encoded := query.Encode(); encoded != "" {
			endpoint += "?" + encoded
		}
		payload, err := e.request(ctx, headers, apiKey, endpoint, http.MethodGet, nil)
		if err != nil {
			return nil, err
		}
		object, err := docusealObject(payload, "template list response")
		if err != nil {
			return nil, err
		}
		items := docusealArray(object["data"])
		data := make([]any, 0, len(items))
		for _, item := range items {
			record, err := docusealObject(item, "template response")
			if err != nil {
				return nil, err
			}
			data = append(data, docusealTemplate(record))
		}
		pagination, _ := object["pagination"].(map[string]any)
		if pagination == nil {
			pagination = map[string]any{}
		}
		count, ok, err := providers.ProviderOptionalInt(map[string]any{"v": pagination["count"]}, "v")
		if err != nil || !ok {
			count = len(data)
		}
		next, _, _ := providers.ProviderOptionalInt(map[string]any{"v": pagination["next"]}, "v")
		prev, _, _ := providers.ProviderOptionalInt(map[string]any{"v": pagination["prev"]}, "v")

		return map[string]any{
			"data": data,
			"pagination": map[string]any{
				"count": count, "next": docusealNullableInt(pagination["next"], next),
				"prev": docusealNullableInt(pagination["prev"], prev),
			},
			"raw": object,
		}, nil
	case "docuseal.get_template":
		id, ok, err := providers.ProviderOptionalInt(req.Input, "id")
		if err != nil || !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "id is required and must be an integer.")
		}
		payload, err := e.request(ctx, headers, apiKey, baseURL+"/templates/"+strconv.Itoa(id), http.MethodGet, nil)
		if err != nil {
			return nil, err
		}
		record, err := docusealObject(payload, "template response")
		if err != nil {
			return nil, err
		}

		return docusealTemplate(record), nil
	default:
		if _, ok := req.Input["template_id"].(float64); !ok {
			if _, ok := req.Input["template_id"].(int); !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "template_id is required and must be an integer.")
			}
		}
		if _, ok := req.Input["submitters"].([]any); !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "submitters is required and must be an array.")
		}
		payload, err := e.request(ctx, headers, apiKey, baseURL+"/submissions", http.MethodPost, req.Input)
		if err != nil {
			return nil, err
		}
		items, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "invalid DocuSeal submission response")
		}
		submitters := make([]any, 0, len(items))
		for _, item := range items {
			record, err := docusealObject(item, "submitter response")
			if err != nil {
				return nil, err
			}
			submitters = append(submitters, docusealSubmitter(record))
		}

		return map[string]any{"submitters": submitters, "raw": payload}, nil
	}
}

func (e *DocusealExecutor) request(ctx context.Context, headers map[string]string, secret, endpoint, method string, body any) (any, error) {
	raw, status, err := providers.DoProviderCall(ctx, e.client(), providers.ProviderCall{
		Method: method, URL: endpoint, Body: body, Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		message := docusealErrorMessage(payload)
		if message == "" {
			message = fmt.Sprintf("DocuSeal request failed with status %d", status)
		}

		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}

	return payload, nil
}

func docusealErrorMessage(payload any) string {
	switch value := payload.(type) {
	case string:
		return strings.TrimSpace(value)
	case map[string]any:
		base := docusealOptionalString(value, "error")
		if base == "" {
			base = docusealOptionalString(value, "message")
		}
		if base == "" {
			base = docusealOptionalString(value, "error_message")
		}
		if base == "" {
			base = docusealOptionalString(value, "title")
		}
		details := docusealErrorDetails(value["errors"])
		if base != "" && details != "" && !strings.Contains(base, details) {
			return base + ": " + details
		}
		if base != "" {
			return base
		}

		return details
	}

	return ""
}

func docusealErrorDetails(value any) string {
	switch typed := value.(type) {
	case string:
		return strings.TrimSpace(typed)
	case []any:
		for _, item := range typed {
			if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
				return text
			}
		}
	case map[string]any:
		for key, item := range typed {
			if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
				return key + " " + text
			}
			if list, ok := item.([]any); ok && len(list) > 0 {
				if text, ok := list[0].(string); ok && strings.TrimSpace(text) != "" {
					return key + " " + text
				}
			}
		}
	}

	return ""
}

func docusealListQuery(input map[string]any) (url.Values, error) {
	query := url.Values{}
	for _, name := range []string{"q", "slug", "external_id", "folder"} {
		if value := providers.ProviderOptionalString(input, name); value != "" {
			query.Set(name, value)
		}
	}
	for _, name := range []string{"limit", "after", "before"} {
		value, ok, err := providers.ProviderOptionalInt(input, name)
		if err != nil {
			return nil, err
		}
		if ok {
			query.Set(name, strconv.Itoa(value))
		}
	}
	if archived, ok := input["archived"].(bool); ok {
		query.Set("archived", strconv.FormatBool(archived))
	} else if input["archived"] != nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "archived must be a boolean.")
	}

	return query, nil
}

func docusealObject(payload any, label string) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "invalid DocuSeal %s", label)
	}

	return record, nil
}

func docusealArray(value any) []any {
	items, ok := value.([]any)
	if !ok {
		return []any{}
	}

	return items
}

func docusealOptionalString(record map[string]any, key string) string {
	text, _ := record[key].(string)

	return text
}

func docusealNullableInt(raw any, number int) any {
	if raw == nil {
		return nil
	}

	return number
}

func docusealRequiredInt(record map[string]any, key string) (any, error) {
	number, ok, err := providers.ProviderOptionalInt(map[string]any{"v": record[key]}, "v")
	if err != nil || !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "invalid DocuSeal %s response", key)
	}

	return number, nil
}

func docusealRequiredString(record map[string]any, key string) (any, error) {
	text := docusealOptionalString(record, key)
	if text == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "invalid DocuSeal %s response", key)
	}

	return text, nil
}

func docusealTemplate(record map[string]any) map[string]any {
	id, _ := docusealRequiredInt(record, "id")
	slug, _ := docusealRequiredString(record, "slug")
	name, _ := docusealRequiredString(record, "name")
	createdAt, _ := docusealRequiredString(record, "created_at")
	updatedAt, _ := docusealRequiredString(record, "updated_at")

	return map[string]any{
		"id": id, "slug": slug, "name": name,
		"source": docusealOptionalString(record, "source"), "externalId": docusealOptionalString(record, "external_id"),
		"folderName": docusealOptionalString(record, "folder_name"), "archivedAt": docusealOptionalString(record, "archived_at"),
		"createdAt": createdAt, "updatedAt": updatedAt, "raw": record,
	}
}

func docusealSubmitter(record map[string]any) map[string]any {
	id, _ := docusealRequiredInt(record, "id")
	submissionID, _ := docusealRequiredInt(record, "submission_id")
	uuid, _ := docusealRequiredString(record, "uuid")

	return map[string]any{
		"id": id, "submissionId": submissionID, "uuid": uuid,
		"email": docusealOptionalString(record, "email"), "phone": docusealOptionalString(record, "phone"),
		"name": docusealOptionalString(record, "name"), "role": docusealOptionalString(record, "role"),
		"status": docusealOptionalString(record, "status"), "slug": docusealOptionalString(record, "slug"),
		"externalId": docusealOptionalString(record, "external_id"), "embedSrc": docusealOptionalString(record, "embed_src"),
		"sentAt": docusealOptionalString(record, "sent_at"), "openedAt": docusealOptionalString(record, "opened_at"),
		"completedAt": docusealOptionalString(record, "completed_at"), "declinedAt": docusealOptionalString(record, "declined_at"),
		"createdAt": docusealOptionalString(record, "created_at"), "updatedAt": docusealOptionalString(record, "updated_at"),
		"raw": record,
	}
}
