package finance

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

// snipcartBaseURL is the Snipcart API root.
const snipcartBaseURL = "https://app.snipcart.com/api"

// SnipcartExecutor implements the Snipcart order and customer reads.
type SnipcartExecutor struct {
	Client  *http.Client
	BaseURL string
}

func NewSnipcartExecutor() *SnipcartExecutor {
	return &SnipcartExecutor{Client: http.DefaultClient, BaseURL: snipcartBaseURL}
}

func (e *SnipcartExecutor) baseURL() string {
	if strings.TrimSpace(e.BaseURL) == "" {
		return snipcartBaseURL
	}

	return strings.TrimRight(e.BaseURL, "/")
}

func (e *SnipcartExecutor) client() *http.Client {
	if e.Client == nil {
		return http.DefaultClient
	}

	return e.Client
}

func (e *SnipcartExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "snipcart.list_orders", "snipcart.get_order", "snipcart.list_customers", "snipcart.get_customer":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "Snipcart", providers.APIKeyBasic(""))
	if err != nil {
		return nil, err
	}

	path := "/orders"
	query := url.Values{}
	wrapped := ""
	switch req.ActionID {
	case "snipcart.list_orders":
		snipcartListQuery(query, req.Input)
	case "snipcart.get_order":
		token, err := providers.ProviderInputString(req.Input, "token")
		if err != nil {
			return nil, err
		}
		path = "/orders/" + url.PathEscape(token)
		wrapped = "order"
		if value, ok := req.Input["includeTestOrders"].(bool); ok {
			query.Set("includeTestOrders", strconv.FormatBool(value))
		}
	case "snipcart.list_customers":
		path = "/customers"
		snipcartListQuery(query, req.Input)
	case "snipcart.get_customer":
		customerID, err := providers.ProviderInputString(req.Input, "customerId")
		if err != nil {
			return nil, err
		}
		path = "/customers/" + url.PathEscape(customerID)
		wrapped = "customer"
	}

	requestURL := e.baseURL() + path
	if encoded := query.Encode(); encoded != "" {
		requestURL += "?" + encoded
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client(), providers.ProviderCall{
		Method: http.MethodGet,
		URL:    requestURL,
		Headers: map[string]string{
			auth.HeaderName: auth.HeaderValue,
		},
	})
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, snipcartErrorMessage(raw))
	}

	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, err
	}
	if wrapped == "" {
		return payload, nil
	}

	return map[string]any{wrapped: payload}, nil
}

func snipcartListQuery(query url.Values, input map[string]any) {
	for name, value := range input {
		switch typed := value.(type) {
		case string:
			query.Set(name, typed)
		case bool:
			query.Set(name, strconv.FormatBool(typed))
		case int:
			query.Set(name, strconv.Itoa(typed))
		case float64:
			query.Set(name, fmt.Sprint(typed))
		}
	}
}

func snipcartErrorMessage(raw []byte) string {
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return ""
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, field := range []string{"message", "error"} {
		if message, ok := record[field].(string); ok && strings.TrimSpace(message) != "" {
			return message
		}
	}

	return ""
}
