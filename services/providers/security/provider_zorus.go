package security

import (
	"context"
	"net/http"

	"app/services/contract"
	"app/services/providers"
)

const zorusBaseURL = "https://developer.zorustech.com"

type zorusExecutor struct {
	client  *http.Client
	baseURL string
}

func NewZorusExecutor() *zorusExecutor {
	return &zorusExecutor{client: http.DefaultClient, baseURL: zorusBaseURL}
}

var zorusRoutes = map[string]string{
	"zorus.search_customers":               "/api/customers/search",
	"zorus.search_endpoints":               "/api/endpoints/search",
	"zorus.search_groups":                  "/api/groups/search",
	"zorus.search_policies":                "/api/policies/search",
	"zorus.search_active_unblock_requests": "/api/unblock-requests/active/search",
}

func (e *zorusExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	path, ok := zorusRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	spec := providers.RESTSpec{
		Label:   "Zorus",
		BaseURL: e.baseURL,
		Auth:    providers.APIKeyHeader("Authorization", "Impersonation "),
		Headers: map[string]string{"Zorus-Api-Version": "1.0"},
		Routes: map[string]providers.RESTRoute{
			req.ActionID: {Method: http.MethodPost, Path: path, ForwardInput: true},
		},
		Validate: func(_ string, input map[string]any) error {
			for _, name := range []string{"page", "pageSize"} {
				value, present, err := providers.ProviderOptionalInt(input, name)
				if err != nil {
					return err
				}
				if present && value < 1 {
					return contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", name)
				}
			}
			if _, _, err := providers.ProviderOptionalBool(input, "sortAscending"); err != nil {
				return err
			}
			return nil
		},
		StatusError: func(status int, message string) error {
			if status >= 400 && status < 500 && status != http.StatusUnauthorized && status != http.StatusForbidden && status != http.StatusTooManyRequests {
				return contract.Errorf(contract.ErrInvalidInput, "%s", message)
			}
			return providers.ProviderStatusError(status, message)
		},
		Message: func(payload any, status int) string {
			if message := providers.ProviderRESTPayloadMessage(payload); message != "" {
				return message
			}
			return "Zorus request failed with HTTP " + http.StatusText(status)
		},
		Transform: func(_ string, payload any, _ http.Header, _ map[string]any) (any, error) {
			items, ok := payload.([]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Zorus search results are not an array.")
			}
			return map[string]any{"items": items}, nil
		},
	}

	return providers.ExecuteREST(ctx, e.client, spec, req)
}
