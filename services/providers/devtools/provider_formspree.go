package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const formspreeDefaultBaseURL = "https://formspree.io/api/0"

type formspreeExecutor struct {
	client  *http.Client
	baseURL string
}

func NewFormspreeExecutor() *formspreeExecutor {
	return &formspreeExecutor{client: http.DefaultClient, baseURL: formspreeDefaultBaseURL}
}

func (e *formspreeExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var credential struct {
		FormID string `json:"formId"`
	}
	spec := providers.RESTSpec{
		Label:   "Formspree",
		BaseURL: e.baseURL,
		Auth:    providers.APIKeyHeader("Authorization", "Bearer "),
		Resolver: func(credentials string) (string, providers.APIKeyAuth, string, error) {
			auth, secret, err := providers.ResolveAPIKeySecret(credentials, "Formspree", providers.APIKeyHeader("Authorization", "Bearer "))
			if err != nil {
				return "", providers.APIKeyAuth{}, "", err
			}
			credential.FormID = ""
			if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
				return "", providers.APIKeyAuth{}, "", contract.Errorf(contract.ErrCredentialInvalid, "The Formspree Connection credential must be JSON with an apiKey.")
			}
			return e.baseURL, auth, secret, nil
		},
		Validate: func(action string, input map[string]any) error {
			if action != "formspree.list_submissions" {
				return nil
			}
			if providers.ProviderOptionalString(input, "form_id") == "" && strings.TrimSpace(credential.FormID) == "" {
				return contract.Errorf(contract.ErrInvalidInput, "form_id is required (or set formId in the Connection credential).")
			}
			return nil
		},
		Prepare: func(_ string, input map[string]any) (map[string]any, error) {
			copied := make(map[string]any, len(input)+1)
			for key, value := range input {
				copied[key] = value
			}
			if providers.ProviderOptionalString(copied, "form_id") == "" {
				copied["form_id"] = strings.TrimSpace(credential.FormID)
			}
			return copied, nil
		},
		Routes: map[string]providers.RESTRoute{
			"formspree.list_submissions": {
				Path:       "/forms/{form_id}/submissions",
				PathParams: map[string]string{"form_id": "form_id"},
				Query:      []string{"limit", "offset", "since", "order", "spam"},
			},
		},
		Message: formspreeErrorMessage,
		Transform: func(_ string, payload any, _ http.Header, _ map[string]any) (any, error) {
			record, ok := payload.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Formspree submissions response must be an object.")
			}
			fields := []any{}
			if list, ok := record["fields"].([]any); ok {
				for _, item := range list {
					fields = append(fields, providers.ProviderStringValue(item))
				}
			}
			submissions := []any{}
			if list, ok := record["submissions"].([]any); ok {
				for _, item := range list {
					entry, ok := item.(map[string]any)
					if !ok {
						continue
					}
					data := map[string]any{}
					for key, value := range entry {
						if key != "_date" && key != "_status" {
							data[key] = value
						}
					}
					status := formspreeNullableString(entry, "_status", "status")
					submittedAt := formspreeNullableString(entry, "_date", "submitted_at", "submittedAt")
					submissions = append(submissions, map[string]any{
						"email":        formspreeNullableString(entry, "email"),
						"name":         formspreeNullableString(entry, "name"),
						"message":      formspreeNullableString(entry, "message"),
						"status":       status,
						"submitted_at": submittedAt,
						"data":         data,
						"raw":          entry,
					})
				}
			}
			return map[string]any{
				"fields":      fields,
				"submissions": submissions,
				"page": map[string]any{
					"count":  formspreeNullableInt(record["count"]),
					"limit":  formspreeNullableInt(record["limit"]),
					"offset": formspreeNullableInt(record["offset"]),
				},
				"raw": record,
			}, nil
		},
	}

	return providers.ExecuteREST(ctx, e.client, spec, req)
}

func formspreeNullableString(record map[string]any, keys ...string) any {
	for _, key := range keys {
		if value, ok := record[key].(string); ok {
			return value
		}
		if _, present := record[key]; present {
			return nil
		}
	}
	return nil
}

func formspreeNullableInt(value any) any {
	number, ok := value.(float64)
	if !ok || number != float64(int(number)) {
		return nil
	}
	return int(number)
}

func formspreeErrorMessage(payload any, status int) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"message", "error", "detail"} {
		if value, ok := record[key].(string); ok && value != "" {
			return value
		}
	}
	return "Formspree request failed with HTTP " + strconv.Itoa(status)
}
