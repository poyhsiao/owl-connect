package productivity

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const dachserDefaultBaseURL = "https://api-gateway.dachser.com"

type dachserExecutor struct {
	client  *http.Client
	baseURL string
}

func NewDachserExecutor() *dachserExecutor {
	return &dachserExecutor{client: http.DefaultClient, baseURL: dachserDefaultBaseURL}
}

func (e *dachserExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	path := ""
	query := url.Values{}
	switch req.ActionID {
	case "dachser.get_shipment_status", "dachser.get_shipment_history":
		tracking, err := providers.ProviderInputString(req.Input, "trackingNumber")
		if err != nil {
			return nil, err
		}
		query.Set("tracking-number", tracking)
		if customer, ok := req.Input["customerId"].(string); ok && strings.TrimSpace(customer) != "" {
			query.Set("customer-id", customer)
		}
		path = "/rest/v2/shipmenthistory"
		if req.ActionID == "dachser.get_shipment_status" {
			path = "/rest/v2/shipmentstatus"
		}
	case "dachser.get_delivery_order_status":
		path = "/rest/v2/deliveryorderstatus"
		found := false
		for from, to := range map[string]string{
			"referenceNumber1": "reference-number1", "referenceNumber2": "reference-number2",
			"referenceNumber3": "reference-number3", "purchaseOrderNumber": "purchase-order-number",
			"deliveryOrderDate": "delivery-order-date",
		} {
			if value, ok := req.Input[from].(string); ok && strings.TrimSpace(value) != "" {
				query.Set(to, value)
				found = true
			}
		}
		if !found {
			return nil, contract.Errorf(contract.ErrInvalidInput, "At least one reference number, purchase order number, or delivery order date is required.")
		}
		for from, to := range map[string]string{"eventCode": "event-code", "customerId": "customer-id"} {
			if value, ok := req.Input[from].(string); ok && strings.TrimSpace(value) != "" {
				query.Set(to, value)
			}
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "DACHSER", providers.APIKeyHeader("X-API-Key", ""))
	if err != nil {
		return nil, err
	}
	headers := map[string]string{auth.HeaderName: auth.HeaderValue}
	if language, ok := req.Input["acceptLanguage"].(string); ok && strings.TrimSpace(language) != "" {
		headers["Accept-Language"] = language
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     strings.TrimRight(e.baseURL, "/") + path + "?" + query.Encode(),
		Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "DACHSER returned invalid JSON")
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(dachserErrorMessage(payload, status), secret))
	}
	return payload, nil
}

func dachserErrorMessage(payload any, status int) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return fmt.Sprintf("DACHSER request failed with status %d", status)
	}
	if message, ok := record["message"].(string); ok && strings.TrimSpace(message) != "" {
		return strings.TrimSpace(message)
	}
	if details, ok := record["details"].([]any); ok {
		texts := make([]string, 0, len(details))
		for _, item := range details {
			if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
				texts = append(texts, strings.TrimSpace(text))
			}
		}
		if len(texts) > 0 {
			return strings.Join(texts, "; ")
		}
	}
	return fmt.Sprintf("DACHSER request failed with status %d", status)
}
