package finance

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const razorpayAPIBaseURL = "https://api.razorpay.com/v1"

type razorpayExecutor struct {
	client  *http.Client
	baseURL string
}

func NewRazorpayExecutor() *razorpayExecutor {
	return &razorpayExecutor{client: http.DefaultClient, baseURL: razorpayAPIBaseURL}
}

type razorpayCredential struct {
	APIKey string `json:"apiKey"`
	KeyID  string `json:"keyId"`
}

func (e *razorpayExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var credential razorpayCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil || strings.TrimSpace(credential.APIKey) == "" || strings.TrimSpace(credential.KeyID) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Razorpay Connection credential needs an apiKey and keyId.")
	}
	apiKey := strings.TrimSpace(credential.APIKey)
	keyID := strings.TrimSpace(credential.KeyID)
	auth := "Basic " + base64.StdEncoding.EncodeToString([]byte(keyID+":"+apiKey))
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}

	var method, path string
	query := url.Values{}
	var body any
	switch req.ActionID {
	case "razorpay.create_order":
		amount, err := razorpayPositiveInt(input, "amount", true)
		if err != nil {
			return nil, err
		}
		currency, err := providers.ProviderInputString(input, "currency")
		if err != nil {
			return nil, err
		}
		body = map[string]any{"amount": amount, "currency": strings.TrimSpace(currency)}
		if value := razorpayTrimmedString(input["receipt"]); value != "" {
			body.(map[string]any)["receipt"] = value
		}
		if value := razorpayStringRecord(input["notes"]); len(value) > 0 {
			body.(map[string]any)["notes"] = value
		}
		method, path = http.MethodPost, "/orders"

	case "razorpay.list_orders":
		for _, key := range []string{"count", "skip", "from", "to"} {
			if value, ok, err := providers.ProviderOptionalInt(input, key); err != nil {
				return nil, err
			} else if ok {
				query.Set(key, strconv.Itoa(value))
			}
		}
		if value, ok := input["authorized"]; ok && value != nil {
			number, isInt := providers.ProviderInteger(value)
			if !isInt || (number != 0 && number != 1) {
				return nil, contract.Errorf(contract.ErrInvalidInput, "authorized must be 0 or 1.")
			}
			query.Set("authorized", strconv.Itoa(number))
		}
		if value := razorpayTrimmedString(input["receipt"]); value != "" {
			query.Set("receipt", value)
		}
		if items, ok, err := providers.ProviderStringList(input, "expand"); err != nil {
			return nil, err
		} else if ok {
			for _, item := range items {
				query.Add("expand[]", item)
			}
		}
		path = "/orders"

	case "razorpay.get_order":
		id, err := providers.ProviderInputString(input, "orderId")
		if err != nil {
			return nil, err
		}
		path = "/orders/" + providers.JSEncode(strings.TrimSpace(id))

	case "razorpay.get_payment":
		id, err := providers.ProviderInputString(input, "paymentId")
		if err != nil {
			return nil, err
		}
		path = "/payments/" + providers.JSEncode(strings.TrimSpace(id))

	case "razorpay.list_payments":
		for _, key := range []string{"count", "skip", "from", "to"} {
			if value, ok, err := providers.ProviderOptionalInt(input, key); err != nil {
				return nil, err
			} else if ok {
				query.Set(key, strconv.Itoa(value))
			}
		}
		path = "/payments"

	case "razorpay.create_refund":
		id, err := providers.ProviderInputString(input, "paymentId")
		if err != nil {
			return nil, err
		}
		payload := map[string]any{}
		if value, err := razorpayPositiveInt(input, "amount", false); err != nil {
			return nil, err
		} else if value != nil {
			payload["amount"] = value
		}
		for _, key := range []string{"speed", "receipt"} {
			if value := razorpayTrimmedString(input[key]); value != "" {
				payload[key] = value
			}
		}
		if value := razorpayStringRecord(input["notes"]); len(value) > 0 {
			payload["notes"] = value
		}
		method, path, body = http.MethodPost, "/payments/"+providers.JSEncode(strings.TrimSpace(id))+"/refund", payload

	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if method == "" {
		method = http.MethodGet
	}
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: map[string]string{"Authorization": auth, "content-type": "application/json"},
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, apiKey)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(razorpayStatusError(status, payload), apiKey)
	}
	if parseErr != nil {
		return nil, providers.ProviderRedactError(parseErr, apiKey)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Razorpay returned an invalid payload.")
	}
	switch req.ActionID {
	case "razorpay.list_orders", "razorpay.list_payments":
		items, ok := record["items"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Razorpay collection items are missing.")
		}
		key := "orders"
		if req.ActionID == "razorpay.list_payments" {
			key = "payments"
		}
		return map[string]any{"count": len(items), key: items, "raw": record}, nil
	case "razorpay.create_order", "razorpay.get_order":
		return map[string]any{"order": record}, nil
	case "razorpay.create_refund":
		return map[string]any{"refund": record}, nil
	default:
		return map[string]any{"payment": record}, nil
	}
}

func razorpayPositiveInt(input map[string]any, name string, required bool) (any, error) {
	value, ok, err := providers.ProviderOptionalInt(input, name)
	if err != nil {
		return nil, err
	}
	if !ok || value == 0 {
		if required {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", name)
		}
		return nil, nil
	}
	if value < 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", name)
	}

	return value, nil
}

func razorpayTrimmedString(value any) string {
	text, _ := value.(string)

	return strings.TrimSpace(text)
}

func razorpayStringRecord(value any) map[string]any {
	object, ok := value.(map[string]any)
	if !ok {
		return nil
	}
	out := map[string]any{}
	for key, item := range object {
		if text := razorpayTrimmedString(item); text != "" {
			out[key] = text
		}
	}

	return out
}

func razorpayStatusError(status int, payload any) error {
	message := ""
	if record, ok := payload.(map[string]any); ok {
		if nested, ok := record["error"].(map[string]any); ok {
			message = razorpayTrimmedString(nested["description"])
			if message == "" {
				message = razorpayTrimmedString(nested["reason"])
			}
		}
		if message == "" {
			message = razorpayTrimmedString(record["description"])
		}
		if message == "" {
			message = razorpayTrimmedString(record["message"])
		}
	}
	if message == "" {
		message = "Razorpay request failed with HTTP " + strconv.Itoa(status) + "."
	}

	return providers.ProviderStatusError(status, message)
}
