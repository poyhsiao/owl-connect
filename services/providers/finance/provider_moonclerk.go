package finance

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	"app/services/contract"
	"app/services/providers"
)

const (
	moonclerkAPIBaseURL    = "https://api.moonclerk.com"
	moonclerkVersionHeader = "application/vnd.moonclerk+json;version=1"
)

type moonclerkExecutor struct {
	client  *http.Client
	baseURL string
}

func NewMoonclerkExecutor() *moonclerkExecutor {
	return &moonclerkExecutor{client: http.DefaultClient, baseURL: moonclerkAPIBaseURL}
}

func (e *moonclerkExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "MoonClerk", providers.APIKeyHeader("Authorization", "Token token="))
	if err != nil {
		return nil, err
	}

	path, query, field, err := moonclerkBuildRequest(req.ActionID, req.Input)
	if err != nil {
		return nil, err
	}

	requestURL := e.baseURL + path
	if len(query) > 0 {
		requestURL += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     requestURL,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue, "Accept": moonclerkVersionHeader},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, moonclerkErrorMessage(payload)), secret)
	}

	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "MoonClerk returned an invalid response.")
	}
	value, exists := record[field]
	if !exists || value == nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "MoonClerk response is missing %s.", field)
	}
	if field != "form" && field != "customer" && field != "payment" {
		if _, ok := value.([]any); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "MoonClerk returned an invalid %s response.", field)
		}
	} else {
		if _, ok := value.(map[string]any); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "MoonClerk returned an invalid %s response.", field)
		}
	}
	return map[string]any{field: value}, nil
}

func moonclerkBuildRequest(action string, input map[string]any) (string, url.Values, string, error) {
	query := url.Values{}
	addNumbers := func(names ...string) error {
		for _, name := range names {
			n, ok, err := providers.ProviderOptionalInt(input, name)
			if err != nil {
				return err
			}
			if ok {
				query.Set(name, strconv.Itoa(n))
			}
		}
		return nil
	}
	addStrings := func(names ...string) {
		for _, name := range names {
			if value := providers.ProviderOptionalString(input, name); value != "" {
				query.Set(name, value)
			}
		}
	}

	switch action {
	case "moonclerk.list_forms":
		if err := addNumbers("count", "offset"); err != nil {
			return "", nil, "", err
		}
		return "/forms", query, "forms", nil
	case "moonclerk.get_form":
		id, err := moonclerkID(input, "id")
		if err != nil {
			return "", nil, "", err
		}
		return "/forms/" + providers.JSEncode(id), query, "form", nil
	case "moonclerk.list_customers":
		if err := addNumbers("count", "offset", "form_id"); err != nil {
			return "", nil, "", err
		}
		addStrings("checkout_from", "checkout_to", "next_payment_from", "next_payment_to", "status")
		return "/customers", query, "customers", nil
	case "moonclerk.get_customer":
		id, err := moonclerkID(input, "id")
		if err != nil {
			return "", nil, "", err
		}
		return "/customers/" + providers.JSEncode(id), query, "customer", nil
	case "moonclerk.list_payments":
		if err := addNumbers("count", "offset", "form_id", "customer_id"); err != nil {
			return "", nil, "", err
		}
		addStrings("date_from", "date_to", "status")
		return "/payments", query, "payments", nil
	case "moonclerk.get_payment":
		id, err := moonclerkID(input, "id")
		if err != nil {
			return "", nil, "", err
		}
		return "/payments/" + providers.JSEncode(id), query, "payment", nil
	default:
		return "", nil, "", contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", action)
	}
}

func moonclerkID(input map[string]any, field string) (string, error) {
	var text string
	switch typed := input[field].(type) {
	case string:
		text = typed
	case int:
		text = strconv.Itoa(typed)
	case float64:
		text = strconv.FormatFloat(typed, 'f', -1, 64)
	default:
		text = providers.ProviderStringValue(typed)
	}
	n, err := strconv.Atoi(text)
	if err != nil || n <= 0 {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", field)
	}
	return strconv.Itoa(n), nil
}

func moonclerkErrorMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"error", "message", "detail"} {
		if message := providers.ProviderOptionalString(record, key); message != "" {
			return message
		}
	}
	return ""
}
