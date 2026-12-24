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

const appstleSubscriptionsBaseURL = "https://subscription-admin.appstle.com"

// appstleSubscriptionsExecutor implements the Appstle subscription customer actions.
type appstleSubscriptionsExecutor struct {
	client  *http.Client
	baseURL string
}

func NewAppstleSubscriptionsExecutor() *appstleSubscriptionsExecutor {
	return &appstleSubscriptionsExecutor{client: http.DefaultClient, baseURL: appstleSubscriptionsBaseURL}
}

func (e *appstleSubscriptionsExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "appstle_subscriptions.list_customers_with_subscriptions":
		query := url.Values{}
		appstleAppend(query, "name", req.Input["name"])
		appstleAppend(query, "email", req.Input["email"])
		appstleAppend(query, "activeMoreThanOneSubscription", req.Input["activeMoreThanOneSubscription"])
		page, pageFound, err := providers.ProviderOptionalInt(req.Input, "page")
		if err != nil {
			return nil, err
		}
		if !pageFound {
			page = 0
		}
		size, sizeFound, err := providers.ProviderOptionalInt(req.Input, "size")
		if err != nil {
			return nil, err
		}
		if !sizeFound {
			size = 25
		}
		query.Set("page", strconv.Itoa(page))
		query.Set("size", strconv.Itoa(size))
		if sortValues, ok := req.Input["sort"].([]any); ok {
			for _, item := range sortValues {
				query.Add("sort", fmt.Sprint(item))
			}
		}
		payload, err := e.request(ctx, req.Credentials, "/api/external/v2/subscription-contract-details/customers", query)
		if err != nil {
			return nil, err
		}
		return map[string]any{"customers": appstleArray(payload)}, nil
	case "appstle_subscriptions.get_customer_with_subscriptions":
		customerID, err := appstleCustomerID(req.Input)
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		appstleAppend(query, "cursor", req.Input["cursor"])
		payload, err := e.request(
			ctx,
			req.Credentials,
			"/api/external/v2/subscription-customers/"+strconv.Itoa(customerID),
			query,
		)
		if err != nil {
			return nil, err
		}
		return map[string]any{"customer": payload}, nil
	case "appstle_subscriptions.get_valid_subscription_contract_ids":
		customerID, err := appstleCustomerID(req.Input)
		if err != nil {
			return nil, err
		}
		payload, err := e.request(
			ctx,
			req.Credentials,
			"/api/external/v2/subscription-customers/valid/"+strconv.Itoa(customerID),
			nil,
		)
		if err != nil {
			return nil, err
		}
		return map[string]any{"contractIds": appstleIntegerArray(payload)}, nil
	case "appstle_subscriptions.list_customer_subscription_details":
		customerID, err := appstleCustomerID(req.Input)
		if err != nil {
			return nil, err
		}
		payload, err := e.request(
			ctx,
			req.Credentials,
			"/api/external/v2/subscription-customers-detail/valid/"+strconv.Itoa(customerID),
			nil,
		)
		if err != nil {
			return nil, err
		}
		return map[string]any{"subscriptions": appstleArray(payload)}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *appstleSubscriptionsExecutor) request(
	ctx context.Context,
	credentials, path string,
	query url.Values,
) (any, error) {
	auth, apiKey, err := providers.ResolveAPIKeySecret(
		credentials,
		"Appstle Subscriptions",
		providers.APIKeyHeader("X-API-Key", ""),
	)
	if err != nil {
		return nil, err
	}
	target := e.baseURL + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue, "accept": "application/json"},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}

	var payload any
	if trimmed := strings.TrimSpace(string(raw)); trimmed != "" {
		if err := json.Unmarshal(raw, &payload); err != nil {
			payload = string(raw)
		}
	}
	if status < 200 || status >= 300 {
		return nil, appstleStatusError(status, payload)
	}

	return payload, nil
}

func appstleStatusError(status int, payload any) error {
	message := appstleErrorMessage(payload)
	if message == "" {
		message = http.StatusText(status)
	}
	if message == "" {
		message = "Appstle Subscriptions request failed"
	}
	switch {
	case status == http.StatusTooManyRequests:
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	case status == http.StatusBadRequest || status == http.StatusNotFound ||
		status == http.StatusUnsupportedMediaType || status == http.StatusUnprocessableEntity:
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	case status >= 400 && status < 500:
		return providers.ProviderStatusError(status, message)
	case status >= 500:
		return providers.ProviderStatusError(status, message)
	default:
		return providers.ProviderStatusError(http.StatusInternalServerError, message)
	}
}

func appstleErrorMessage(payload any) string {
	if text, ok := payload.(string); ok {
		return strings.TrimSpace(text)
	}
	record, _ := payload.(map[string]any)
	for _, field := range []string{"message", "error", "detail", "title", "path"} {
		if text, ok := record[field].(string); ok && text != "" {
			return text
		}
	}

	return ""
}

func appstleAppend(query url.Values, key string, value any) {
	switch typed := value.(type) {
	case nil:
		return
	case string:
		if typed == "" {
			return
		}
		query.Add(key, typed)
	case bool:
		query.Add(key, strconv.FormatBool(typed))
	case float64:
		query.Add(key, strconv.FormatFloat(typed, 'f', -1, 64))
	case int:
		query.Add(key, strconv.Itoa(typed))
	default:
		query.Add(key, fmt.Sprint(typed))
	}
}

func appstleCustomerID(input map[string]any) (int, error) {
	customerID, found, err := providers.ProviderOptionalInt(input, "customerId")
	if err != nil {
		return 0, err
	}
	if !found || customerID < 1 {
		return 0, contract.Errorf(contract.ErrInvalidInput, "customerId must be a positive integer.")
	}

	return customerID, nil
}

func appstleArray(payload any) []any {
	items, ok := payload.([]any)
	if !ok {
		return []any{}
	}

	return items
}

func appstleIntegerArray(payload any) []any {
	items, ok := payload.([]any)
	if !ok {
		return []any{}
	}
	integers := make([]any, 0, len(items))
	for _, item := range items {
		number, ok := item.(float64)
		if ok && number == float64(int(number)) {
			integers = append(integers, int(number))
		}
	}

	return integers
}

// appstleSubscriptionsProxy forwards caller requests to Appstle with the
// connection's key.
type appstleSubscriptionsProxy struct {
	forward *providers.HTTPProxyExecutor
}

func NewAppstleSubscriptionsProxy() *appstleSubscriptionsProxy {
	return &appstleSubscriptionsProxy{
		forward: &providers.HTTPProxyExecutor{
			MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
			Authorize: func(apiKey string) (string, string) {
				return "X-API-Key", apiKey
			},
			Headers: func(string) map[string]string {
				return map[string]string{"accept": "application/json"}
			},
		},
	}
}

func (p *appstleSubscriptionsProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "Appstle Subscriptions")
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": appstleSubscriptionsBaseURL, "apiKey": apiKey})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Appstle Subscriptions Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return p.forward.Proxy(ctx, req)
}
