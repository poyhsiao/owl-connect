package productivity

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	"app/services/contract"
	"app/services/providers"
)

const bookingmoodAPIBaseURL = "https://api.bookingmood.com/v1"

// bookingmoodExecutor implements the Bookingmood product, booking and availability actions.
type bookingmoodExecutor struct {
	client  *http.Client
	baseURL string
}

func NewBookingmoodExecutor() *bookingmoodExecutor {
	return &bookingmoodExecutor{client: http.DefaultClient, baseURL: bookingmoodAPIBaseURL}
}

func (e *bookingmoodExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, err := providers.ResolveAPIKey(req.Credentials, "Bookingmood", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	var path string
	query := url.Values{}
	switch req.ActionID {
	case "bookingmood.list_products":
		path = "/products"
		bookingmoodListQuery(query, req.Input)
	case "bookingmood.list_bookings":
		path = "/bookings"
		bookingmoodListQuery(query, req.Input)
	case "bookingmood.query_availability":
		path = "/availability"
		productID, err := providers.ProviderInputString(req.Input, "product_id")
		if err != nil {
			return nil, err
		}
		query.Set("product_id", productID)
		for _, field := range []string{"start", "end"} {
			if value := providers.ProviderOptionalString(req.Input, field); value != "" {
				query.Set(field, value)
			}
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	requestURL := e.baseURL + path
	if encoded := query.Encode(); encoded != "" {
		requestURL += "?" + encoded
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     requestURL,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, bookingmoodErrorMessage(raw, status))
	}

	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Bookingmood returned invalid JSON.")
	}
	if payload == nil {
		payload = map[string]any{}
	}

	switch req.ActionID {
	case "bookingmood.list_products":
		products, err := bookingmoodRecords(payload, "Bookingmood products response")
		if err != nil {
			return nil, err
		}

		return map[string]any{"products": products}, nil
	case "bookingmood.list_bookings":
		bookings, err := bookingmoodRecords(payload, "Bookingmood bookings response")
		if err != nil {
			return nil, err
		}

		return map[string]any{"bookings": bookings}, nil
	default:
		availability, err := bookingmoodAvailability(payload)
		if err != nil {
			return nil, err
		}

		return map[string]any{"availability": availability, "raw": payload}, nil
	}
}

func bookingmoodListQuery(query url.Values, input map[string]any) {
	for _, field := range []string{"select", "order", "id", "organization_id", "product_id"} {
		if value, ok := input[field].(string); ok && value != "" {
			query.Set(field, value)
		}
	}
	if _, exists := input["select"]; !exists {
		query.Set("select", "*")
	}
	for _, field := range []string{"limit", "offset"} {
		switch value := input[field].(type) {
		case float64:
			query.Set(field, strconv.FormatFloat(value, 'f', -1, 64))
		case int:
			query.Set(field, strconv.Itoa(value))
		case string:
			if value != "" {
				query.Set(field, value)
			}
		}
	}
}

func bookingmoodErrorMessage(raw []byte, status int) string {
	value, err := providers.ProviderJSONValue(raw)
	if err == nil {
		if record, ok := value.(map[string]any); ok {
			for _, field := range []string{"message", "error", "details"} {
				if message, ok := record[field].(string); ok && message != "" {
					return message
				}
			}
		}
	}

	return "Bookingmood request failed with " + http.StatusText(status)
}

func bookingmoodRecords(payload any, message string) ([]any, error) {
	items, ok := payload.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s", message)
	}
	for _, item := range items {
		if _, ok := item.(map[string]any); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "%s", message)
		}
	}

	return items, nil
}

func bookingmoodAvailability(payload any) ([]any, error) {
	if items, ok := payload.([]any); ok {
		return bookingmoodRecords(items, "Bookingmood availability response")
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Bookingmood availability response.")
	}
	for _, value := range record {
		if items, ok := value.([]any); ok {
			return bookingmoodRecords(items, "Bookingmood availability response")
		}
	}

	return []any{record}, nil
}
