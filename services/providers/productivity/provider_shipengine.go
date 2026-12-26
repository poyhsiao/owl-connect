package productivity

import (
	"context"
	"net/http"
	"strings"
	"unicode"

	"app/services/contract"
	"app/services/providers"
)

const shipengineBaseURL = "https://api.shipengine.com"

type shipengineExecutor struct {
	client  *http.Client
	baseURL string
}

func NewShipengineExecutor() *shipengineExecutor {
	return &shipengineExecutor{client: http.DefaultClient, baseURL: shipengineBaseURL}
}

func (e *shipengineExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "ShipEngine", providers.APIKeyHeader("API-Key", ""))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	method := http.MethodGet
	path := ""
	var body any
	switch req.ActionID {
	case "shipengine.list_carriers":
		path = "/v1/carriers"
	case "shipengine.get_rate":
		rateID, err := providers.ProviderInputString(input, "rateId")
		if err != nil {
			return nil, err
		}
		path = "/v1/rates/" + providers.JSEncode(rateID)
	case "shipengine.validate_addresses":
		addresses, ok := input["addresses"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "addresses must be an array.")
		}
		method = http.MethodPost
		path = "/v1/addresses/validate"
		body = shipengineSnakeKeys(addresses)
	case "shipengine.parse_address":
		if _, err := providers.ProviderInputString(input, "text"); err != nil {
			return nil, err
		}
		payload := map[string]any{"text": input["text"]}
		if address, ok := input["address"]; ok && address != nil {
			payload["address"] = shipengineSnakeKeys(address)
		}
		method = http.MethodPut
		path = "/v1/addresses/recognize"
		body = payload
	case "shipengine.calculate_rates":
		method = http.MethodPost
		path = "/v1/rates"
		body = shipengineSnakeKeys(input)
	case "shipengine.estimate_rates":
		method = http.MethodPost
		path = "/v1/rates/estimate"
		body = shipengineSnakeKeys(input)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	headers := map[string]string{"API-Key": auth.HeaderValue, "Accept": "application/json"}
	if body != nil {
		headers["Content-Type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: strings.TrimRight(e.baseURL, "/") + path, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, _ := providers.ProviderJSONValue(raw)
	if (status < 200 || status >= 300) && status != http.StatusMultiStatus {
		return nil, providers.ProviderRedactError(shipengineStatusError(status, payload), secret)
	}
	out, err := shipengineResult(req.ActionID, payload)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	return out, nil
}

func shipengineSnakeKeys(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(typed))
		for key, item := range typed {
			out[shipengineToSnake(key)] = shipengineSnakeKeys(item)
		}
		return out
	case []any:
		out := make([]any, len(typed))
		for i, item := range typed {
			out[i] = shipengineSnakeKeys(item)
		}
		return out
	default:
		return value
	}
}

func shipengineToSnake(value string) string {
	var b strings.Builder
	for _, r := range value {
		if unicode.IsUpper(r) {
			b.WriteByte('_')
			b.WriteRune(unicode.ToLower(r))
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func shipengineStatusError(status int, payload any) error {
	message := providers.ProviderErrorMessage(payload)
	if record, ok := payload.(map[string]any); ok {
		if errors, ok := record["errors"].([]any); ok && len(errors) > 0 {
			if first, ok := errors[0].(map[string]any); ok {
				if text := providers.ProviderStringValue(first["message"]); text != "" {
					message = text
				}
			}
		}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	}
	return providers.ProviderStatusError(status, message)
}

func shipengineResult(action string, payload any) (any, error) {
	invalid := contract.Errorf(contract.ErrProviderRequest, "ShipEngine returned an invalid JSON payload.")
	switch action {
	case "shipengine.list_carriers":
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, invalid
		}
		carriers, ok := record["carriers"].([]any)
		if !ok {
			return nil, invalid
		}
		errors := []any{}
		if list, ok := record["errors"].([]any); ok {
			errors = list
		}
		return map[string]any{"carriers": carriers, "errors": errors}, nil
	case "shipengine.validate_addresses", "shipengine.estimate_rates":
		list, ok := payload.([]any)
		if !ok {
			return nil, invalid
		}
		key := "addresses"
		if action == "shipengine.estimate_rates" {
			key = "rates"
		}
		return map[string]any{key: list}, nil
	case "shipengine.parse_address":
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, invalid
		}
		return map[string]any{"parsedAddress": record}, nil
	case "shipengine.get_rate":
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, invalid
		}
		return map[string]any{"rate": record}, nil
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, invalid
	}
	return map[string]any{"rateResponse": record}, nil
}
