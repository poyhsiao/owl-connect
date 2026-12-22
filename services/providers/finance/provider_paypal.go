package finance

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	paypalSandboxAPIBaseURL = "https://api-m.sandbox.paypal.com"
	paypalLiveAPIBaseURL    = "https://api-m.paypal.com"
)

type paypalCredential struct {
	ClientID     string `json:"clientId"`
	ClientSecret string `json:"clientSecret"`
	Environment  string `json:"environment"`
}

// paypalExecutor implements the PayPal REST actions, the OAuth token identity
// query, and the PayPal proxy.
type paypalExecutor struct {
	client     *http.Client
	sandboxURL string
	liveURL    string
}

func NewPaypalExecutor() *paypalExecutor {
	return &paypalExecutor{
		client:     http.DefaultClient,
		sandboxURL: paypalSandboxAPIBaseURL,
		liveURL:    paypalLiveAPIBaseURL,
	}
}

func (e *paypalExecutor) apiBaseURL(environment string) string {
	if environment == "live" {
		return e.liveURL
	}

	return e.sandboxURL
}

func (e *paypalExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	credential, err := readPaypalCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	token, _, err := e.accessToken(ctx, credential, "execute")
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "paypal.list_transactions":
		query := url.Values{}
		for field, name := range map[string]string{"startDate": "start_date", "endDate": "end_date"} {
			value, err := providers.ProviderInputString(req.Input, field)
			if err != nil {
				return nil, err
			}
			query.Set(name, value)
		}
		paypalSetOptionalQuery(query, req.Input, map[string]string{
			"transactionId": "transaction_id", "transactionType": "transaction_type",
			"transactionStatus": "transaction_status", "transactionAmountRange": "transaction_amount",
			"currencyCode": "transaction_currency", "paymentInstrumentType": "payment_instrument_type",
			"storeId": "store_id", "terminalId": "terminal_id", "pageSize": "page_size", "page": "page",
		})
		if fields, ok := req.Input["fields"].([]any); ok {
			query.Set("fields", paypalStringArray(fields))
		}
		if balanceOnly, ok := req.Input["balanceAffectingRecordsOnly"].(bool); ok {
			if balanceOnly {
				query.Set("balance_affecting_records_only", "Y")
			} else {
				query.Set("balance_affecting_records_only", "N")
			}
		}
		payload, err := e.apiRequest(ctx, credential, token, "/v1/reporting/transactions", http.MethodGet, query, nil, "", false, true)
		if err != nil {
			return nil, err
		}
		record, err := paypalObject(payload, "transaction search")
		if err != nil {
			return nil, err
		}
		transactions, err := paypalObjectArray(record["transaction_details"], "transaction_details")
		if err != nil {
			return nil, err
		}
		return paypalCompact(map[string]any{
			"transactions":    transactions,
			"accountNumber":   paypalOptionalString(record["account_number"]),
			"startDate":       paypalOptionalString(record["start_date"]),
			"endDate":         paypalOptionalString(record["end_date"]),
			"lastRefreshedAt": paypalOptionalString(record["last_refreshed_datetime"]),
			"page":            paypalOptionalInteger(record["page"]),
			"totalItems":      paypalOptionalInteger(record["total_items"]),
			"totalPages":      paypalOptionalInteger(record["total_pages"]),
		}), nil
	case "paypal.get_balances":
		query := url.Values{}
		paypalSetOptionalQuery(query, req.Input, map[string]string{"asOfTime": "as_of_time", "currencyCode": "currency_code"})
		payload, err := e.apiRequest(ctx, credential, token, "/v1/reporting/balances", http.MethodGet, query, nil, "", false, true)
		if err != nil {
			return nil, err
		}
		record, err := paypalObject(payload, "balances")
		if err != nil {
			return nil, err
		}
		balances, err := paypalObjectArray(record["balances"], "balances")
		if err != nil {
			return nil, err
		}
		return paypalCompact(map[string]any{
			"balances":        balances,
			"accountId":       paypalOptionalString(record["account_id"]),
			"asOfTime":        paypalOptionalString(record["as_of_time"]),
			"lastRefreshedAt": paypalOptionalString(record["last_refresh_time"]),
		}), nil
	case "paypal.create_order":
		body, err := paypalCreateOrderBody(req.Input)
		if err != nil {
			return nil, err
		}
		payload, err := e.apiRequest(ctx, credential, token, "/v2/checkout/orders", http.MethodPost, nil, body, paypalRequestID(req.Input), true, false)
		if err != nil {
			return nil, err
		}
		order, err := paypalObject(payload, "order")
		return map[string]any{"order": order}, err
	case "paypal.get_order":
		orderID, err := providers.ProviderInputString(req.Input, "orderId")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		if include, ok := req.Input["includePaymentSource"].(bool); ok && include {
			query.Set("fields", "payment_source")
		}
		payload, err := e.apiRequest(ctx, credential, token, "/v2/checkout/orders/"+url.PathEscape(orderID), http.MethodGet, query, nil, "", false, false)
		if err != nil {
			return nil, err
		}
		order, err := paypalObject(payload, "order")
		return map[string]any{"order": order}, err
	case "paypal.authorize_order", "paypal.capture_order":
		orderID, err := providers.ProviderInputString(req.Input, "orderId")
		if err != nil {
			return nil, err
		}
		suffix := "/authorize"
		if req.ActionID == "paypal.capture_order" {
			suffix = "/capture"
		}
		payload, err := e.apiRequest(ctx, credential, token, "/v2/checkout/orders/"+url.PathEscape(orderID)+suffix, http.MethodPost, nil, map[string]any{}, paypalRequestID(req.Input), true, false)
		if err != nil {
			return nil, err
		}
		order, err := paypalObject(payload, "order")
		return map[string]any{"order": order}, err
	case "paypal.get_authorization":
		authorizationID, err := providers.ProviderInputString(req.Input, "authorizationId")
		if err != nil {
			return nil, err
		}
		payload, err := e.apiRequest(ctx, credential, token, "/v2/payments/authorizations/"+url.PathEscape(authorizationID), http.MethodGet, nil, nil, "", false, false)
		if err != nil {
			return nil, err
		}
		authorization, err := paypalObject(payload, "authorization")
		return map[string]any{"authorization": authorization}, err
	case "paypal.capture_authorization":
		authorizationID, err := providers.ProviderInputString(req.Input, "authorizationId")
		if err != nil {
			return nil, err
		}
		body, err := paypalCaptureAuthorizationBody(req.Input)
		if err != nil {
			return nil, err
		}
		payload, err := e.apiRequest(ctx, credential, token, "/v2/payments/authorizations/"+url.PathEscape(authorizationID)+"/capture", http.MethodPost, nil, body, paypalRequestID(req.Input), true, false)
		if err != nil {
			return nil, err
		}
		capture, err := paypalObject(payload, "capture")
		return map[string]any{"capture": capture}, err
	case "paypal.void_authorization":
		authorizationID, err := providers.ProviderInputString(req.Input, "authorizationId")
		if err != nil {
			return nil, err
		}
		if _, err := e.apiRequest(ctx, credential, token, "/v2/payments/authorizations/"+url.PathEscape(authorizationID)+"/void", http.MethodPost, nil, nil, paypalRequestID(req.Input), true, false); err != nil {
			return nil, err
		}
		return map[string]any{"authorizationId": authorizationID, "voided": true}, nil
	case "paypal.get_capture":
		captureID, err := providers.ProviderInputString(req.Input, "captureId")
		if err != nil {
			return nil, err
		}
		payload, err := e.apiRequest(ctx, credential, token, "/v2/payments/captures/"+url.PathEscape(captureID), http.MethodGet, nil, nil, "", false, false)
		if err != nil {
			return nil, err
		}
		capture, err := paypalObject(payload, "capture")
		return map[string]any{"capture": capture}, err
	case "paypal.refund_capture":
		captureID, err := providers.ProviderInputString(req.Input, "captureId")
		if err != nil {
			return nil, err
		}
		body, err := paypalRefundBody(req.Input)
		if err != nil {
			return nil, err
		}
		payload, err := e.apiRequest(ctx, credential, token, "/v2/payments/captures/"+url.PathEscape(captureID)+"/refund", http.MethodPost, nil, body, paypalRequestID(req.Input), true, false)
		if err != nil {
			return nil, err
		}
		refund, err := paypalObject(payload, "refund")
		return map[string]any{"refund": refund}, err
	case "paypal.get_refund":
		refundID, err := providers.ProviderInputString(req.Input, "refundId")
		if err != nil {
			return nil, err
		}
		payload, err := e.apiRequest(ctx, credential, token, "/v2/payments/refunds/"+url.PathEscape(refundID), http.MethodGet, nil, nil, "", false, false)
		if err != nil {
			return nil, err
		}
		refund, err := paypalObject(payload, "refund")
		return map[string]any{"refund": refund}, err
	case "paypal.add_tracking":
		orderID, err := providers.ProviderInputString(req.Input, "orderId")
		if err != nil {
			return nil, err
		}
		body, err := paypalAddTrackingBody(req.Input)
		if err != nil {
			return nil, err
		}
		payload, err := e.apiRequest(ctx, credential, token, "/v2/checkout/orders/"+url.PathEscape(orderID)+"/track", http.MethodPost, nil, body, "", false, false)
		if err != nil {
			return nil, err
		}
		order, err := paypalObject(payload, "order")
		return map[string]any{"order": order}, err
	case "paypal.update_tracking":
		orderID, err := providers.ProviderInputString(req.Input, "orderId")
		if err != nil {
			return nil, err
		}
		trackerID, err := providers.ProviderInputString(req.Input, "trackerId")
		if err != nil {
			return nil, err
		}
		body, err := paypalUpdateTrackingBody(req.Input)
		if err != nil {
			return nil, err
		}
		if _, err := e.apiRequest(ctx, credential, token, "/v2/checkout/orders/"+url.PathEscape(orderID)+"/trackers/"+url.PathEscape(trackerID), http.MethodPatch, nil, body, "", false, false); err != nil {
			return nil, err
		}
		return map[string]any{"orderId": orderID, "trackerId": trackerID, "updated": true}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

// QueryIdentity exchanges the client credentials and reports
// environment:clientId.
func (e *paypalExecutor) QueryIdentity(ctx context.Context, credential string) (string, error) {
	parsed, err := readPaypalCredential(credential)
	if err != nil {
		return "", err
	}
	if _, _, err := e.accessToken(ctx, parsed, "validate"); err != nil {
		return "", err
	}

	return parsed.Environment + ":" + parsed.ClientID, nil
}

func readPaypalCredential(credentials string) (paypalCredential, error) {
	if strings.TrimSpace(credentials) == "" {
		return paypalCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The PayPal Connection credential is required.")
	}
	var credential paypalCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return paypalCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The PayPal Connection credential must be a JSON object.")
	}
	credential.ClientID = strings.TrimSpace(credential.ClientID)
	credential.ClientSecret = strings.TrimSpace(credential.ClientSecret)
	credential.Environment = strings.ToLower(strings.TrimSpace(credential.Environment))
	if credential.ClientID == "" || credential.ClientSecret == "" {
		return paypalCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The PayPal Connection credential needs clientId and clientSecret.")
	}
	if credential.Environment != "sandbox" && credential.Environment != "live" {
		return paypalCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The PayPal Connection environment must be sandbox or live.")
	}

	return credential, nil
}

func (e *paypalExecutor) accessToken(ctx context.Context, credential paypalCredential, phase string) (string, map[string]any, error) {
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodPost,
		URL:    e.apiBaseURL(credential.Environment) + "/v1/oauth2/token",
		Form:   url.Values{"grant_type": {"client_credentials"}},
		Headers: map[string]string{
			"accept":          "application/json",
			"accept-language": "en_US",
			"authorization":   "Basic " + base64.StdEncoding.EncodeToString([]byte(credential.ClientID+":"+credential.ClientSecret)),
		},
	})
	if err != nil {
		return "", nil, err
	}
	payload := paypalPayload(raw, status)
	if status < 200 || status >= 300 {
		return "", nil, paypalError(status, payload, phase)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return "", nil, contract.Errorf(contract.ErrProviderRequest, "PayPal access token response must be an object.")
	}
	token, _ := record["access_token"].(string)
	if token == "" {
		return "", nil, contract.Errorf(contract.ErrProviderRequest, "PayPal access token is missing.")
	}

	return token, record, nil
}

func (e *paypalExecutor) apiRequest(ctx context.Context, credential paypalCredential, token, path, method string, query url.Values, body any, requestID string, preferRepresentation, enforceISO8601 bool) (any, error) {
	target := e.apiBaseURL(credential.Environment) + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{
		"accept":        "application/json",
		"authorization": "Bearer " + token,
	}
	if requestID != "" {
		headers["paypal-request-id"] = requestID
	}
	if preferRepresentation {
		headers["prefer"] = "return=representation"
	}
	if enforceISO8601 {
		headers["paypal-enforce-iso8601-format"] = "true"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{Method: method, URL: target, Body: body, Headers: headers})
	if err != nil {
		return nil, err
	}
	payload := paypalPayload(raw, status)
	if status < 200 || status >= 300 {
		return nil, paypalError(status, payload, "execute")
	}

	return payload, nil
}

// paypalPayload mirrors the upstream reader: 204 and empty bodies are null,
// JSON is decoded, and non-JSON error bodies are kept as text.
func paypalPayload(raw []byte, status int) any {
	if status == http.StatusNoContent {
		return nil
	}
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return nil
	}
	var payload any
	if err := json.Unmarshal([]byte(text), &payload); err != nil {
		return text
	}

	return payload
}

func paypalError(status int, payload any, phase string) error {
	message := paypalErrorMessage(payload)
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	}
	if phase == "validate" && (status == 400 || status == 401 || status == 403) {
		return contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
	}
	if phase == "execute" && (status == 400 || status == 404 || status == 409 || status == 422) {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}

	return providers.ProviderStatusError(status, message)
}

func paypalErrorMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text)
		}
		return "PayPal request failed."
	}
	if details, ok := record["details"].([]any); ok && len(details) > 0 {
		if first, ok := details[0].(map[string]any); ok {
			issue, _ := first["issue"].(string)
			description, _ := first["description"].(string)
			if issue != "" && description != "" {
				return issue + ": " + description
			}
			if description != "" {
				return description
			}
		}
	}
	for _, field := range []string{"message", "error_description", "error", "name"} {
		if text, ok := record[field].(string); ok && text != "" {
			return text
		}
	}

	return "PayPal request failed."
}

func paypalObject(payload any, resource string) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "PayPal %s response is missing.", resource)
	}

	return record, nil
}

func paypalObjectArray(value any, field string) ([]any, error) {
	if value == nil {
		return []any{}, nil
	}
	array, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "PayPal %s response is invalid.", field)
	}
	for _, item := range array {
		if _, ok := item.(map[string]any); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "PayPal %s response is invalid.", field)
		}
	}

	return array, nil
}

func paypalCompact(fields map[string]any) map[string]any {
	out := make(map[string]any, len(fields))
	for key, value := range fields {
		if value != nil {
			out[key] = value
		}
	}

	return out
}

func paypalOptionalString(value any) any {
	if text, ok := value.(string); ok {
		return text
	}

	return nil
}

func paypalOptionalInteger(value any) any {
	if number, ok := value.(float64); ok && number == float64(int64(number)) {
		return int64(number)
	}

	return nil
}

func paypalStringArray(values []any) string {
	parts := make([]string, 0, len(values))
	for _, value := range values {
		if text, ok := value.(string); ok {
			parts = append(parts, text)
		}
	}

	return strings.Join(parts, ",")
}

func paypalSetOptionalQuery(query url.Values, input map[string]any, fields map[string]string) {
	for field, name := range fields {
		switch value := input[field].(type) {
		case string:
			query.Set(name, value)
		case float64:
			query.Set(name, strconv.FormatFloat(value, 'f', -1, 64))
		}
	}
}

func paypalRequestID(input map[string]any) string {
	if requestID := strings.TrimSpace(providers.ProviderOptionalString(input, "requestId")); requestID != "" {
		return requestID
	}

	return providers.RandomUUID()
}

func paypalMoney(value any) (map[string]any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "amount must be an object.")
	}
	currency, err := providers.ProviderInputString(record, "currencyCode")
	if err != nil {
		return nil, err
	}
	amount, err := providers.ProviderInputString(record, "value")
	if err != nil {
		return nil, err
	}

	return map[string]any{"currency_code": currency, "value": amount}, nil
}

func paypalOptionalMoney(value any) (any, error) {
	if value == nil {
		return nil, nil
	}

	return paypalMoney(value)
}

func paypalCreateOrderBody(input map[string]any) (map[string]any, error) {
	intent, err := providers.ProviderInputString(input, "intent")
	if err != nil {
		return nil, err
	}
	rawUnits, ok := input["purchaseUnits"].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "purchaseUnits must be an array.")
	}
	units := make([]any, 0, len(rawUnits))
	for _, raw := range rawUnits {
		unit, ok := raw.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "purchaseUnits must contain objects.")
		}
		mapped, err := paypalPurchaseUnit(unit)
		if err != nil {
			return nil, err
		}
		units = append(units, mapped)
	}
	experience := paypalExperience(input["paypalExperience"])
	body := map[string]any{"intent": intent, "purchase_units": units}
	if experience != nil {
		body["payment_source"] = map[string]any{"paypal": map[string]any{"experience_context": experience}}
	}

	return body, nil
}

func paypalPurchaseUnit(unit map[string]any) (map[string]any, error) {
	amount, err := paypalOrderAmount(unit["amount"])
	if err != nil {
		return nil, err
	}
	out := map[string]any{"amount": amount}
	for field, name := range map[string]string{
		"referenceId": "reference_id", "description": "description", "customId": "custom_id",
		"invoiceId": "invoice_id", "softDescriptor": "soft_descriptor",
	} {
		if value, ok := unit[field].(string); ok {
			out[name] = value
		}
	}
	if rawItems, ok := unit["items"].([]any); ok {
		items := make([]any, 0, len(rawItems))
		for _, raw := range rawItems {
			item, ok := raw.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "items must contain objects.")
			}
			mapped, err := paypalItem(item)
			if err != nil {
				return nil, err
			}
			items = append(items, mapped)
		}
		out["items"] = items
	}
	if shipping := paypalShipping(unit["shipping"]); shipping != nil {
		out["shipping"] = shipping
	}

	return out, nil
}

func paypalOrderAmount(value any) (map[string]any, error) {
	amount, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "amount must be an object.")
	}
	money, err := paypalMoney(amount)
	if err != nil {
		return nil, err
	}
	if breakdown, ok := amount["breakdown"].(map[string]any); ok {
		mapped := map[string]any{}
		for field, name := range map[string]string{
			"itemTotal": "item_total", "shipping": "shipping", "handling": "handling",
			"taxTotal": "tax_total", "insurance": "insurance", "shippingDiscount": "shipping_discount",
			"discount": "discount",
		} {
			part, err := paypalOptionalMoney(breakdown[field])
			if err != nil {
				return nil, err
			}
			if part != nil {
				mapped[name] = part
			}
		}
		if len(mapped) > 0 {
			money["breakdown"] = mapped
		}
	}

	return money, nil
}

func paypalItem(item map[string]any) (map[string]any, error) {
	unitAmount, err := paypalMoney(item["unitAmount"])
	if err != nil {
		return nil, err
	}
	out := map[string]any{"unit_amount": unitAmount}
	for field, name := range map[string]string{
		"name": "name", "description": "description", "sku": "sku",
		"category": "category", "url": "url", "imageUrl": "image_url",
	} {
		if value, ok := item[field].(string); ok {
			out[name] = value
		}
	}
	if quantity, ok := item["quantity"]; ok {
		out["quantity"] = fmt.Sprint(quantity)
	}
	if tax, err := paypalOptionalMoney(item["tax"]); err != nil {
		return nil, err
	} else if tax != nil {
		out["tax"] = tax
	}

	return out, nil
}

func paypalShipping(value any) map[string]any {
	shipping, ok := value.(map[string]any)
	if !ok {
		return nil
	}
	address := map[string]any{}
	for field, name := range map[string]string{
		"addressLine1": "address_line_1", "addressLine2": "address_line_2", "city": "admin_area_2",
		"state": "admin_area_1", "postalCode": "postal_code", "countryCode": "country_code",
	} {
		if text, ok := shipping[field].(string); ok {
			address[name] = text
		}
	}
	out := map[string]any{"address": address}
	if fullName, ok := shipping["fullName"].(string); ok {
		out["name"] = map[string]any{"full_name": fullName}
	}

	return out
}

func paypalExperience(value any) map[string]any {
	experience, ok := value.(map[string]any)
	if !ok {
		return nil
	}
	out := map[string]any{}
	for field, name := range map[string]string{
		"brandName": "brand_name", "locale": "locale", "shippingPreference": "shipping_preference",
		"returnUrl": "return_url", "cancelUrl": "cancel_url", "landingPage": "landing_page",
		"userAction": "user_action", "paymentMethodPreference": "payment_method_preference",
	} {
		if text, ok := experience[field].(string); ok {
			out[name] = text
		}
	}
	if len(out) == 0 {
		return nil
	}

	return out
}

func paypalCaptureAuthorizationBody(input map[string]any) (map[string]any, error) {
	amount, err := paypalOptionalMoney(input["amount"])
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	if amount != nil {
		out["amount"] = amount
	}
	for field, name := range map[string]string{"invoiceId": "invoice_id", "noteToPayer": "note_to_payer", "softDescriptor": "soft_descriptor"} {
		if text, ok := input[field].(string); ok {
			out[name] = text
		}
	}
	if final, ok := input["finalCapture"].(bool); ok {
		out["final_capture"] = final
	}

	return out, nil
}

func paypalRefundBody(input map[string]any) (map[string]any, error) {
	amount, err := paypalOptionalMoney(input["amount"])
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	if amount != nil {
		out["amount"] = amount
	}
	for field, name := range map[string]string{"customId": "custom_id", "invoiceId": "invoice_id", "noteToPayer": "note_to_payer"} {
		if text, ok := input[field].(string); ok {
			out[name] = text
		}
	}

	return out, nil
}

func paypalAddTrackingBody(input map[string]any) (map[string]any, error) {
	out := map[string]any{}
	for field, name := range map[string]string{"captureId": "capture_id", "trackingNumber": "tracking_number", "carrier": "carrier"} {
		value, err := providers.ProviderInputString(input, field)
		if err != nil {
			return nil, err
		}
		out[name] = value
	}
	if other, ok := input["carrierNameOther"].(string); ok {
		out["carrier_name_other"] = other
	}
	if notify, ok := input["notifyPayer"].(bool); ok {
		out["notify_payer"] = notify
	}
	if rawItems, ok := input["items"].([]any); ok {
		items, err := paypalTrackingItems(rawItems)
		if err != nil {
			return nil, err
		}
		out["items"] = items
	}

	return out, nil
}

func paypalUpdateTrackingBody(input map[string]any) ([]any, error) {
	patches := []any{}
	if rawItems, ok := input["items"].([]any); ok {
		items, err := paypalTrackingItems(rawItems)
		if err != nil {
			return nil, err
		}
		patches = append(patches, map[string]any{"op": "replace", "path": "/items", "value": items})
	}
	if notify, ok := input["notifyPayer"].(bool); ok {
		patches = append(patches, map[string]any{"op": "replace", "path": "/notify_payer", "value": notify})
	}
	if cancel, ok := input["cancel"].(bool); ok && cancel {
		patches = append(patches, map[string]any{"op": "replace", "path": "/status", "value": "CANCELLED"})
	}
	if len(patches) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "provide cancel, notifyPayer, or items to update tracking information.")
	}

	return patches, nil
}

func paypalTrackingItems(rawItems []any) ([]any, error) {
	items := make([]any, 0, len(rawItems))
	for _, raw := range rawItems {
		item, ok := raw.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "items must contain objects.")
		}
		mapped := map[string]any{}
		for field, name := range map[string]string{"name": "name", "sku": "sku", "url": "url", "imageUrl": "image_url"} {
			if text, ok := item[field].(string); ok {
				mapped[name] = text
			}
		}
		if quantity, ok := item["quantity"]; ok {
			mapped["quantity"] = fmt.Sprint(quantity)
		}
		if upc, ok := item["upc"].(map[string]any); ok {
			upcType, err := providers.ProviderInputString(upc, "type")
			if err != nil {
				return nil, err
			}
			upcCode, err := providers.ProviderInputString(upc, "code")
			if err != nil {
				return nil, err
			}
			mapped["upc"] = map[string]any{"type": upcType, "code": upcCode}
		}
		items = append(items, mapped)
	}

	return items, nil
}

// paypalProxy forwards caller requests to the environment's PayPal API with a
// freshly minted Bearer token, reusing the bounded generic proxy.
type paypalProxy struct {
	executor *paypalExecutor
	forward  *providers.HTTPProxyExecutor
}

func NewPaypalProxy() *paypalProxy {
	return &paypalProxy{
		executor: NewPaypalExecutor(),
		forward:  &providers.HTTPProxyExecutor{MaxResponseBytes: contract.DefaultProxyMaxResponseBytes},
	}
}

func (p *paypalProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	credential, err := readPaypalCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	token, _, err := p.executor.accessToken(ctx, credential, "execute")
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{
		"baseUrl": p.executor.apiBaseURL(credential.Environment),
		"apiKey":  token,
	})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The PayPal Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return p.forward.Proxy(ctx, req)
}
