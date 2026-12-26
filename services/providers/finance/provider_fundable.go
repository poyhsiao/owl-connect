package finance

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const fundableDefaultBaseURL = "https://www.tryfundable.ai/api/v1"

type fundableRoute struct {
	method string
	path   string
}

var fundableRoutes = map[string]fundableRoute{
	"fundable.search_deals":               {http.MethodPost, "/deals"},
	"fundable.get_deal_by_id":             {http.MethodGet, "/deals/{id}"},
	"fundable.get_deal_investors":         {http.MethodGet, "/deals/{id}/investors"},
	"fundable.get_company":                {http.MethodGet, "/company"},
	"fundable.get_company_deals":          {http.MethodGet, "/company/deals"},
	"fundable.search_company":             {http.MethodGet, "/company/search"},
	"fundable.search_companies":           {http.MethodPost, "/companies"},
	"fundable.list_investors":             {http.MethodPost, "/investors"},
	"fundable.get_investor_by_identifier": {http.MethodGet, "/investor"},
	"fundable.get_investor_deals":         {http.MethodGet, "/investor/deals"},
	"fundable.search_investors":           {http.MethodGet, "/investor/search"},
	"fundable.search_people":              {http.MethodPost, "/people"},
	"fundable.get_person":                 {http.MethodGet, "/person"},
	"fundable.get_person_email":           {http.MethodGet, "/person/email"},
	"fundable.get_person_phone":           {http.MethodGet, "/person/phone"},
	"fundable.get_person_deals":           {http.MethodGet, "/person/deals"},
	"fundable.search_person":              {http.MethodGet, "/person/search"},
	"fundable.get_alerts":                 {http.MethodGet, "/alerts"},
	"fundable.get_alert_configurations":   {http.MethodGet, "/alerts/configurations"},
	"fundable.search_locations":           {http.MethodGet, "/location/search"},
	"fundable.search_industries":          {http.MethodGet, "/industry/search"},
}

type fundableExecutor struct {
	client  *http.Client
	baseURL string
}

func NewFundableExecutor() *fundableExecutor {
	return &fundableExecutor{client: http.DefaultClient, baseURL: fundableDefaultBaseURL}
}

func (e *fundableExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := fundableRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	errorCode := ""
	spec := providers.RESTSpec{
		Label:   "Fundable",
		BaseURL: e.baseURL,
		Auth:    providers.APIKeyHeader("Authorization", "Bearer "),
		Routes: map[string]providers.RESTRoute{
			req.ActionID: {
				Method:       route.method,
				Path:         route.path,
				PathParams:   map[string]string{"id": "id"},
				Required:     fundableRequired(req.ActionID),
				ForwardQuery: route.method == http.MethodGet,
				ForwardInput: route.method == http.MethodPost,
			},
		},
		Message: func(payload any, status int) string {
			record, _ := payload.(map[string]any)
			errorRecord, _ := record["error"].(map[string]any)
			errorCode = providers.ProviderOptionalString(errorRecord, "code")
			message := providers.ProviderOptionalString(errorRecord, "message")
			if message == "" {
				if text, ok := record["error"].(string); ok {
					message = text
				}
			}
			if message == "" {
				message = providers.ProviderOptionalString(record, "message")
			}
			if message == "" {
				message = fmt.Sprintf("fundable request failed (%d)", status)
			}
			if errorCode != "" {
				return errorCode + ": " + message
			}
			return message
		},
		StatusError: func(status int, message string) error {
			return fundableStatusError(status, message, errorCode)
		},
		Transform: func(_ string, payload any, _ http.Header, _ map[string]any) (any, error) {
			record, ok := payload.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Fundable response must be an object.")
			}
			if record["success"] == false || record["error"] != nil {
				if errorRecord, ok := record["error"].(map[string]any); ok {
					errorCode = providers.ProviderOptionalString(errorRecord, "code")
				}
				message := fundableMessage(record, http.StatusOK)
				return nil, fundableStatusError(http.StatusBadGateway, message, errorCode)
			}
			return record, nil
		},
	}

	return providers.ExecuteREST(ctx, e.client, spec, req)
}

func fundableStatusError(status int, message, errorCode string) error {
	if status == http.StatusTooManyRequests || strings.Contains(strings.ToLower(message), "rate limit") {
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	}
	if errorCode == "INVALID_API_KEY" || errorCode == "INACTIVE_API_KEY" {
		return &contract.RuntimeError{Code: "authorization_failed", Status: http.StatusConflict, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(http.StatusBadGateway, message)
}

func fundableRequired(action string) []string {
	if strings.Contains(action, "get_deal_") {
		return []string{"id"}
	}
	return nil
}

func fundableMessage(record map[string]any, status int) string {
	errorRecord, _ := record["error"].(map[string]any)
	message := providers.ProviderOptionalString(errorRecord, "message")
	if message == "" {
		if text, ok := record["error"].(string); ok {
			message = text
		}
	}
	if message == "" {
		message = providers.ProviderOptionalString(record, "message")
	}
	if message == "" {
		message = fmt.Sprintf("fundable request failed (%d)", status)
	}
	if code := providers.ProviderOptionalString(errorRecord, "code"); code != "" {
		return code + ": " + message
	}
	return message
}
