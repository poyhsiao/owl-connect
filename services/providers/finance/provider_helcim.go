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

const helcimAPIBaseURL = "https://api.helcim.com/v2"

type helcimExecutor struct {
	client  *http.Client
	baseURL string
}

func NewHelcimExecutor() *helcimExecutor {
	return &helcimExecutor{client: http.DefaultClient, baseURL: helcimAPIBaseURL}
}

func (e *helcimExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	_, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Helcim", providers.APIKeyHeader("api-token", ""))
	if err != nil {
		return nil, err
	}

	method, path := http.MethodGet, ""
	query := url.Values{}
	var body any
	switch req.ActionID {
	case "helcim.list_customers":
		path = "/customers"
		for key, value := range req.Input {
			if value == nil {
				continue
			}
			if key == "includeCards" {
				if flag, ok := value.(bool); ok {
					if flag {
						query.Set(key, "yes")
					} else {
						query.Set(key, "no")
					}
				}
				continue
			}
			if text := helcimScalar(value); text != "" {
				query.Set(key, text)
			}
		}
	case "helcim.get_customer":
		id, err := providers.ProviderInputString(req.Input, "customerId")
		if err != nil {
			return nil, err
		}
		path = "/customers/" + providers.JSEncode(id)
	case "helcim.create_customer":
		if strings.TrimSpace(providers.ProviderOptionalString(req.Input, "contactName")) == "" &&
			strings.TrimSpace(providers.ProviderOptionalString(req.Input, "businessName")) == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Helcim requires contactName, businessName, or both.")
		}
		method, path, body = http.MethodPost, "/customers", req.Input
	case "helcim.update_customer":
		id, err := providers.ProviderInputString(req.Input, "customerId")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPut, "/customers/"+providers.JSEncode(id)
		update := map[string]any{}
		for key, value := range req.Input {
			if key != "customerId" {
				update[key] = value
			}
		}
		body = update
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{"api-token": secret, "accept": "application/json"}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Body: body, Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(helcimErrorMessage(payload, status), secret))
	}
	if parseErr != nil {
		return nil, parseErr
	}

	switch req.ActionID {
	case "helcim.list_customers":
		return map[string]any{"customers": payload}, nil
	default:
		return map[string]any{"customer": payload}, nil
	}
}

func helcimScalar(value any) string {
	switch typed := value.(type) {
	case nil:
		return ""
	case string:
		return typed
	case int:
		return strconv.Itoa(typed)
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(typed)
	default:
		return ""
	}
}

func helcimErrorMessage(payload any, status int) string {
	if record, ok := payload.(map[string]any); ok {
		for _, key := range []string{"message", "error", "detail"} {
			if text, ok := record[key].(string); ok && text != "" {
				return text
			}
		}
	}

	return fmt.Sprintf("Helcim request failed with status %d", status)
}
