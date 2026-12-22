package services

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const fixerBaseURL = "https://data.fixer.io/api"

// fixerExecutor implements the Fixer exchange-rate actions.
type fixerExecutor struct {
	client  *http.Client
	baseURL string
	now     func() time.Time
}

func newFixerExecutor() *fixerExecutor {
	return &fixerExecutor{client: http.DefaultClient, baseURL: fixerBaseURL, now: time.Now}
}

func (e *fixerExecutor) Execute(ctx context.Context, req ExecuteRequest) (any, error) {
	auth, err := resolveAPIKey(req.Credentials, "Fixer", apiKeyQuery("access_key"))
	if err != nil {
		return nil, err
	}

	path := ""
	params := url.Values{}
	switch req.ActionID {
	case "fixer.get_supported_symbols":
		path = "/symbols"
	case "fixer.get_latest_rates":
		path = "/latest"
		params, err = e.rateParams(req.Input)
		if err != nil {
			return nil, err
		}
	case "fixer.get_historical_rates":
		date, err := providerInputString(req.Input, "date")
		if err != nil {
			return nil, err
		}
		parsed, parseErr := time.Parse("2006-01-02", date)
		if parseErr != nil || parsed.Format("2006-01-02") != date {
			return nil, runtimeErr(ErrInvalidInput, "date must use YYYY-MM-DD format.")
		}
		today := e.now().UTC().Format("2006-01-02")
		if date > today {
			return nil, runtimeErr(ErrInvalidInput, "date must not be in the future.")
		}
		path = "/" + date
		params, err = e.rateParams(req.Input)
		if err != nil {
			return nil, err
		}
	default:
		return nil, runtimeErr(ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	params.Set(auth.QueryName, auth.QueryValue)
	raw, status, err := doProviderCall(ctx, e.client, providerCall{Method: http.MethodGet, URL: e.baseURL + path + "?" + params.Encode()})
	if err != nil {
		return nil, providerRedactError(err, auth.QueryValue)
	}
	payload, decodeErr := providerJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, fixerResponseError(payload, raw, status)
	}
	if decodeErr != nil {
		return nil, decodeErr
	}
	object, ok := payload.(map[string]any)
	if !ok {
		return nil, runtimeErr(ErrProviderRequest, "Fixer returned an invalid response.")
	}
	if fixerErrorPayload(object) {
		return nil, fixerResponseError(payload, raw, status)
	}

	return object, nil
}

func (e *fixerExecutor) rateParams(input map[string]any) (url.Values, error) {
	params := url.Values{}
	if raw, exists := input["base"]; exists && raw != nil {
		code, err := fixerCurrencyCode(raw, "base")
		if err != nil {
			return nil, err
		}
		params.Set("base", code)
	}
	if symbols, ok := input["symbols"].([]any); ok && len(symbols) > 0 {
		codes := make([]string, 0, len(symbols))
		for index, symbol := range symbols {
			code, err := fixerCurrencyCode(symbol, "symbols["+itoaIndex(index)+"]")
			if err != nil {
				return nil, err
			}
			codes = append(codes, code)
		}
		params.Set("symbols", strings.Join(codes, ","))
	}

	return params, nil
}

func fixerCurrencyCode(value any, field string) (string, error) {
	code, ok := value.(string)
	if !ok || code == "" {
		return "", runtimeErr(ErrInvalidInput, "%s is required.", field)
	}
	if len(code) != 3 {
		return "", runtimeErr(ErrInvalidInput, "%s must use three uppercase ASCII letters.", field)
	}
	for _, char := range code {
		if char < 'A' || char > 'Z' {
			return "", runtimeErr(ErrInvalidInput, "%s must use three uppercase ASCII letters.", field)
		}
	}

	return code, nil
}

func itoaIndex(index int) string {
	const digits = "0123456789"
	if index == 0 {
		return "0"
	}
	var buffer [20]byte
	position := len(buffer)
	for index > 0 {
		position--
		buffer[position] = digits[index%10]
		index /= 10
	}

	return string(buffer[position:])
}

func fixerErrorPayload(object map[string]any) bool {
	if success, ok := object["success"].(bool); ok && !success {
		return true
	}
	_, hasError := object["error"]

	return hasError
}

func fixerResponseError(payload any, raw []byte, status int) error {
	message := ""
	if object, ok := payload.(map[string]any); ok {
		if nested, ok := object["error"].(map[string]any); ok {
			message, _ = nested["info"].(string)
			if message == "" {
				message, _ = nested["type"].(string)
			}
		}
		if message == "" {
			message, _ = object["message"].(string)
		}
	}
	if message == "" && len(raw) > 0 && raw[0] != '{' {
		message = strings.TrimSpace(string(raw))
	}

	return providerStatusError(status, message)
}
