package productivity

import (
	"context"
	"net/http"

	"app/services/contract"
	"app/services/providers"
)

const taveBaseURL = "https://workspace.vsco.co/api/v2"

type taveExecutor struct {
	client  *http.Client
	baseURL string
}

func NewTaveExecutor() *taveExecutor {
	return &taveExecutor{client: http.DefaultClient, baseURL: taveBaseURL}
}

func (e *taveExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	spec := providers.RESTSpec{
		Label:   "Táve",
		BaseURL: e.baseURL,
		Auth:    providers.APIKeyHeader("X-Api-Key", ""),
		StatusError: func(status int, message string) error {
			if status == http.StatusUnauthorized || status == http.StatusForbidden {
				return contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
			}
			if status == http.StatusTooManyRequests {
				return providers.ProviderStatusError(status, message)
			}
			if status >= 400 && status < 500 {
				return contract.Errorf(contract.ErrInvalidInput, "%s", message)
			}
			return providers.ProviderStatusError(http.StatusBadGateway, message)
		},
		Message: func(payload any, status int) string {
			if message := providers.ProviderRESTPayloadMessage(payload); message != "" {
				return message
			}
			return "Táve request failed with HTTP " + http.StatusText(status)
		},
		Validate: func(action string, input map[string]any) error {
			if action == "tave.get_contact" {
				_, err := providers.ProviderInputString(input, "id")
				return err
			}
			return nil
		},
		Transform: func(action string, payload any, _ http.Header, _ map[string]any) (any, error) {
			record, ok := payload.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Táve response must be an object.")
			}
			if action == "tave.list_contacts" {
				items, _ := record["items"].([]any)
				meta, _ := record["meta"].(map[string]any)
				return map[string]any{"pagination": meta, "contacts": items}, nil
			}
			if action == "tave.get_contact" {
				return map[string]any{"contact": record}, nil
			}
			return map[string]any{"studio": record}, nil
		},
		Routes: map[string]providers.RESTRoute{
			"tave.list_contacts": {
				Path:  "/address-book",
				Query: []string{"page", "pageSize", "includeHidden", "email", "sortBy"},
			},
			"tave.get_contact": {
				Path: "/address-book/{id}", PathParams: map[string]string{"id": "id"},
			},
			"tave.get_my_studio": {Path: "/studio/me"},
		},
	}
	return providers.ExecuteREST(ctx, e.client, spec, req)
}
