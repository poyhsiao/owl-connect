package marketing

import (
	"context"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const fullenrichDefaultBaseURL = "https://app.fullenrich.com/api/v2"

type fullenrichExecutor struct {
	client  *http.Client
	baseURL string
}

func NewFullenrichExecutor() *fullenrichExecutor {
	return &fullenrichExecutor{client: http.DefaultClient, baseURL: fullenrichDefaultBaseURL}
}

func (e *fullenrichExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	spec := providers.RESTSpec{
		Label:   "FullEnrich",
		BaseURL: e.baseURL,
		Auth:    providers.APIKeyHeader("Authorization", "Bearer "),
		Routes: map[string]providers.RESTRoute{
			"fullenrich.get_credit_balance": {Path: "/account/credits"},
			"fullenrich.lookup_person":      {Method: http.MethodPost, Path: "/people/lookup", ForwardInput: true},
			"fullenrich.lookup_company":     {Method: http.MethodPost, Path: "/company/lookup", ForwardInput: true},
		},
		Validate: func(action string, input map[string]any) error {
			switch action {
			case "fullenrich.lookup_person":
				personID := providers.ProviderOptionalString(input, "person_professional_network_url") != "" ||
					providers.ProviderOptionalString(input, "person_professional_network_id") != ""
				companyID := providers.ProviderOptionalString(input, "company_professional_network_url") != "" ||
					providers.ProviderOptionalString(input, "company_professional_network_id") != "" ||
					providers.ProviderOptionalString(input, "company_domain") != ""
				if !personID && !(providers.ProviderOptionalString(input, "person_name") != "" && companyID) {
					return contract.Errorf(contract.ErrInvalidInput, "Provide a person professional-network identifier, or person_name with a company identifier.")
				}
			case "fullenrich.lookup_company":
				if providers.ProviderOptionalString(input, "domain") == "" &&
					providers.ProviderOptionalString(input, "professional_network_url") == "" &&
					providers.ProviderOptionalString(input, "professional_network_id") == "" {
					return contract.Errorf(contract.ErrInvalidInput, "Provide domain, professional_network_url, or professional_network_id.")
				}
			}
			return nil
		},
		Message: func(payload any, _ int) string {
			record, ok := payload.(map[string]any)
			if !ok {
				return ""
			}
			if message := providers.ProviderOptionalString(record, "message"); message != "" {
				return message
			}
			return providers.ProviderOptionalString(record, "code")
		},
		StatusError: fullenrichStatusError,
		Transform: func(action string, payload any, _ http.Header, _ map[string]any) (any, error) {
			record, ok := payload.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "FullEnrich returned invalid JSON.")
			}
			switch action {
			case "fullenrich.get_credit_balance":
				balance, ok := record["balance"].(float64)
				if !ok {
					return nil, contract.Errorf(contract.ErrProviderRequest, "FullEnrich returned an invalid credit balance.")
				}
				return map[string]any{"balance": balance}, nil
			case "fullenrich.lookup_person":
				return map[string]any{
					"people":   fullenrichObjectArray(record["people"]),
					"metadata": record["metadata"],
					"raw":      record,
				}, nil
			case "fullenrich.lookup_company":
				return map[string]any{
					"companies": fullenrichObjectArray(record["companies"]),
					"metadata":  record["metadata"],
					"raw":       record,
				}, nil
			default:
				return record, nil
			}
		},
	}

	return providers.ExecuteREST(ctx, e.client, spec, req)
}

func fullenrichObjectArray(value any) []any {
	items, ok := value.([]any)
	if !ok {
		return []any{}
	}
	out := make([]any, 0, len(items))
	for _, item := range items {
		if _, ok := item.(map[string]any); ok {
			out = append(out, item)
		}
	}
	return out
}

func fullenrichStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound {
		return providers.ProviderStatusError(status, message)
	}
	if strings.TrimSpace(message) == "" {
		message = "FullEnrich request failed."
	}
	return providers.ProviderStatusError(http.StatusBadGateway, message)
}
