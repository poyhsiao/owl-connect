package productivity

import (
	"context"
	"fmt"
	"net/http"

	"app/services/contract"
	"app/services/providers"
)

const formstackDefaultBaseURL = "https://www.formstack.com/api/v2025"

type formstackExecutor struct {
	client  *http.Client
	baseURL string
}

func NewFormstackExecutor() *formstackExecutor {
	return &formstackExecutor{client: http.DefaultClient, baseURL: formstackDefaultBaseURL}
}

func (e *formstackExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	spec := providers.RESTSpec{
		Label:   "Formstack",
		BaseURL: e.baseURL,
		Auth:    providers.APIKeyHeader("Authorization", "Bearer "),
		Routes: map[string]providers.RESTRoute{
			"formstack.list_forms": {
				Path:  "/forms",
				Query: []string{"pageNumber", "pageSize", "search", "orderBy", "order"},
			},
			"formstack.get_form": {
				Path:       "/forms/{formId}",
				PathParams: map[string]string{"formId": "formId"},
			},
			"formstack.list_form_fields": {
				Path:       "/forms/{formId}/fields",
				PathParams: map[string]string{"formId": "formId"},
			},
			"formstack.list_submissions": {
				Path:       "/forms/{formId}/submissions",
				PathParams: map[string]string{"formId": "formId"},
				Query:      []string{"pageNumber", "pageSize", "order", "keyword", "minTime", "maxTime", "dataFormat"},
			},
			"formstack.get_submission": {
				Path:       "/submissions/{submissionId}",
				PathParams: map[string]string{"submissionId": "submissionId"},
			},
			"formstack.create_submission": {
				Method:       http.MethodPost,
				Path:         "/forms/{formId}/submissions",
				PathParams:   map[string]string{"formId": "formId"},
				ForwardInput: true,
			},
			"formstack.update_submission": {
				Method:       http.MethodPut,
				Path:         "/submissions/{submissionId}",
				PathParams:   map[string]string{"submissionId": "submissionId"},
				ForwardInput: true,
			},
			"formstack.delete_submission": {
				Method:     http.MethodDelete,
				Path:       "/submissions/{submissionId}",
				PathParams: map[string]string{"submissionId": "submissionId"},
			},
		},
		Validate: func(action string, input map[string]any) error {
			if formstackHas(action, "get_form", "list_form_fields", "create_submission", "list_submissions") {
				if err := formstackPositiveInt(input, "formId"); err != nil {
					return err
				}
			}
			if action == "formstack.create_submission" && input["fields"] == nil {
				return contract.Errorf(contract.ErrInvalidInput, "fields is required.")
			}
			if formstackHas(action, "get_submission", "update_submission", "delete_submission") {
				if err := formstackPositiveInt(input, "submissionId"); err != nil {
					return err
				}
			}
			return nil
		},
		ExtraQuery: func(action string, input map[string]any) map[string]string {
			query := map[string]string{}
			switch action {
			case "formstack.list_forms":
				formstackQuery(query, "folder", input["folderId"])
			case "formstack.get_form":
				if input["includeFields"] != nil {
					if yes, _, _ := providers.ProviderOptionalBool(input, "includeFields"); yes {
						query["withFields"] = "true"
					} else {
						query["withFields"] = "false"
					}
				}
			case "formstack.list_submissions":
				for key, source := range map[string]string{
					"data": "includeData", "expandData": "expandData", "prettyName": "prettyName",
				} {
					if yes, ok, _ := providers.ProviderOptionalBool(input, source); ok {
						query[key] = fmt.Sprintf("%t", yes)
					}
				}
				if criteria, ok := input["search"].([]any); ok {
					for index, item := range criteria {
						entry, ok := item.(map[string]any)
						if !ok {
							continue
						}
						query[fmt.Sprintf("search[%d][fieldId]", index)] = providers.ProviderOptionalString(entry, "fieldId")
						query[fmt.Sprintf("search[%d][value]", index)] = providers.ProviderOptionalString(entry, "value")
					}
				}
			}
			return query
		},
		ExtraHeaders: func(_ string, input map[string]any) map[string]string {
			if password := providers.ProviderOptionalString(input, "encryptionPassword"); password != "" {
				return map[string]string{"X-FS-Encryption-Password": password}
			}
			return nil
		},
		Prepare: func(action string, input map[string]any) (map[string]any, error) {
			switch action {
			case "formstack.create_submission":
				body := formstackPrepareBody(input, []string{"fields", "userAgent", "remoteAddress", "read", "longitude", "latitude", "deviceId"},
					map[string]string{"remoteAddress": "remoteAddr"})
				body["formId"] = input["formId"]
				return body, nil
			case "formstack.update_submission":
				body := formstackPrepareBody(input, []string{"fields", "userAgent", "remoteAddress", "paymentStatus", "read", "timestamp"},
					map[string]string{"remoteAddress": "remoteAddr"})
				body["submissionId"] = input["submissionId"]
				return body, nil
			default:
				return input, nil
			}
		},
		Message:     formstackAPIMessage,
		StatusError: formstackStatusError,
		Transform: func(action string, payload any, _ http.Header, input map[string]any) (any, error) {
			record, ok := payload.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Formstack response must be an object.")
			}
			switch action {
			case "formstack.list_forms":
				return map[string]any{"page": record["page"], "forms": formstackNullableArray(record["forms"])}, nil
			case "formstack.get_form":
				return map[string]any{"form": record}, nil
			case "formstack.list_form_fields":
				return map[string]any{"fields": formstackNullableArray(record["fields"])}, nil
			case "formstack.list_submissions":
				return map[string]any{"page": record["page"], "submissions": formstackNullableArray(record["submissions"])}, nil
			case "formstack.delete_submission":
				id, ok, err := providers.ProviderOptionalInt(record, "id")
				if err != nil || !ok {
					return nil, contract.Errorf(contract.ErrProviderRequest, "Formstack delete response is missing its id.")
				}
				submissionID, _, _ := providers.ProviderOptionalInt(input, "submissionId")
				return map[string]any{"deleted": id == submissionID, "submissionId": id}, nil
			default:
				return map[string]any{"submission": record}, nil
			}
		},
	}

	return providers.ExecuteREST(ctx, e.client, spec, req)
}

func formstackHas(action string, names ...string) bool {
	for _, name := range names {
		if action == "formstack."+name {
			return true
		}
	}
	return false
}

func formstackPositiveInt(input map[string]any, key string) error {
	value, ok, err := providers.ProviderOptionalInt(input, key)
	if err != nil || !ok || value <= 0 {
		return contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", key)
	}
	return nil
}

func formstackQuery(query map[string]string, key string, value any) {
	if text := providers.ProviderStringValue(value); text != "" {
		query[key] = text
	}
}

func formstackPrepareBody(input map[string]any, keys []string, renamed map[string]string) map[string]any {
	body := map[string]any{}
	for _, key := range keys {
		value, ok := input[key]
		if !ok || value == nil {
			continue
		}
		upstream := key
		if alias, ok := renamed[key]; ok {
			upstream = alias
		}
		if text, ok := value.(string); ok && text == "" {
			continue
		}
		if flag, ok, _ := providers.ProviderOptionalBool(input, key); ok {
			body[upstream] = fmt.Sprintf("%t", flag)
			continue
		}
		body[upstream] = value
	}
	return body
}

func formstackNullableArray(value any) []any {
	if value == nil {
		return []any{}
	}
	items, _ := value.([]any)
	return items
}

func formstackAPIMessage(payload any, status int) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"error", "message", "errorMessage"} {
		if value, ok := record[key].(string); ok && value != "" {
			return value
		}
	}
	return fmt.Sprintf("Formstack request failed with HTTP %d", status)
}

func formstackStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusUnprocessableEntity || status == http.StatusNotFound {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(http.StatusBadGateway, message)
}
