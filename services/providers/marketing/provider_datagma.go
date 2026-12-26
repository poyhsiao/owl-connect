package marketing

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const datagmaAPIBaseURL = "https://gateway.datagma.net"

type datagmaExecutor struct {
	client  *http.Client
	baseURL string
}

func NewDatagmaExecutor() *datagmaExecutor {
	return &datagmaExecutor{client: http.DefaultClient, baseURL: datagmaAPIBaseURL}
}

var datagmaActionPaths = map[string]string{
	"datagma.get_credit":               "/api/ingress/v1/mine",
	"datagma.enrich_person_or_company": "/api/ingress/v2/full",
	"datagma.find_work_email":          "/api/ingress/v8/findEmail",
	"datagma.search_phone_numbers":     "/api/ingress/v1/search",
	"datagma.detect_job_change":        "/api/ingress/v4/update",
}

var datagmaActionQueryKeys = map[string][]string{
	"datagma.get_credit":               {"email"},
	"datagma.enrich_person_or_company": {"data", "firstName", "lastName", "fullName", "company", "companyKeyword", "countryCode", "companyPremium", "companyFull", "companyFrench", "personFull", "phoneFull", "deepTraffic", "debug", "whatsappCheck"},
	"datagma.find_work_email":          {"firstName", "lastName", "fullName", "company", "linkedInSlug"},
	"datagma.search_phone_numbers":     {"email", "username", "minimumMatch", "whatsappCheck"},
	"datagma.detect_job_change":        {"firstName", "lastName", "fullName", "companyName", "jobTitle"},
}

func (e *datagmaExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	path, supported := datagmaActionPaths[req.ActionID]
	if !supported {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Datagma", providers.APIKeyQuery("apiId"))
	if err != nil {
		return nil, err
	}
	if err := datagmaValidateInput(req.ActionID, req.Input); err != nil {
		return nil, err
	}

	query := url.Values{}
	query.Set(auth.QueryName, auth.QueryValue)
	for _, key := range datagmaActionQueryKeys[req.ActionID] {
		if value := datagmaQueryValue(req.Input[key]); value != "" {
			query.Set(key, value)
		}
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet,
		URL:    e.baseURL + path + "?" + query.Encode(),
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		message := datagmaErrorMessage(payload)
		if message == "" {
			message = strings.TrimSpace(string(raw))
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}

	return map[string]any{"result": payload}, nil
}

func datagmaValidateInput(action string, input map[string]any) error {
	has := func(keys ...string) bool {
		for _, key := range keys {
			if value := datagmaQueryValue(input[key]); value != "" {
				return true
			}
		}
		return false
	}
	hasFirstLast := has("firstName") && has("lastName")

	switch action {
	case "datagma.enrich_person_or_company":
		if !has("data") && !(has("company") && (has("fullName") || hasFirstLast)) {
			return contract.Errorf(contract.ErrInvalidInput, "Provide data, or provide company with fullName or firstName and lastName.")
		}
	case "datagma.find_work_email":
		if !(has("fullName") || hasFirstLast) || !(has("company") || has("linkedInSlug")) {
			return contract.Errorf(contract.ErrInvalidInput, "Provide fullName or firstName and lastName, plus either company or linkedInSlug.")
		}
	case "datagma.search_phone_numbers":
		if !has("email", "username") {
			return contract.Errorf(contract.ErrInvalidInput, "Provide at least one of email or username.")
		}
	case "datagma.detect_job_change":
		if !has("companyName") || !(has("fullName") || hasFirstLast) {
			return contract.Errorf(contract.ErrInvalidInput, "Provide companyName with fullName or firstName and lastName.")
		}
	}

	return nil
}

func datagmaQueryValue(value any) string {
	switch typed := value.(type) {
	case string:
		return strings.TrimSpace(typed)
	case bool:
		if typed {
			return "true"
		}
		return "false"
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case int:
		return strconv.Itoa(typed)
	default:
		return ""
	}
}

func datagmaErrorMessage(payload any) string {
	switch typed := payload.(type) {
	case string:
		return strings.TrimSpace(typed)
	case map[string]any:
		if message, ok := typed["message"].(string); ok && strings.TrimSpace(message) != "" {
			return strings.TrimSpace(message)
		}
		if message, ok := typed["error"].(string); ok && strings.TrimSpace(message) != "" {
			return strings.TrimSpace(message)
		}
	}

	return ""
}
