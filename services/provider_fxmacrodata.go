package services

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

var (
	fxmacrodataCurrencyPattern  = regexp.MustCompile(`^[a-z]{3}$`)
	fxmacrodataIndicatorPattern = regexp.MustCompile(`^[a-z0-9_]+$`)
	fxmacrodataDatePattern      = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
	fxmacrodataAPIKeyPattern    = regexp.MustCompile(`^[!-~]+$`)
)

// fxmacrodataExecutor implements the FXMacroData economic calendar and history
// API. USD announcements, the USD calendar and the indicator catalogue work
// without a key; other currencies, FX rates and COT positioning need one.
type fxmacrodataExecutor struct {
	client  *http.Client
	baseURL string
}

func newFXMacroDataExecutor() *fxmacrodataExecutor {
	return &fxmacrodataExecutor{client: http.DefaultClient, baseURL: "https://api.fxmacrodata.com"}
}

func (e *fxmacrodataExecutor) Execute(ctx context.Context, req ExecuteRequest) (any, error) {
	apiKey, err := fxmacrodataCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	if apiKey != "" && !fxmacrodataAPIKeyPattern.MatchString(apiKey) {
		return nil, runtimeErr(ErrInvalidInput, "The FXMacroData API key contains characters that are not valid in an HTTP header.")
	}

	query := url.Values{}
	path := ""
	switch req.ActionID {
	case "fxmacrodata.get_announcements":
		currency, indicator, err := fxmacrodataCurrencyAndIndicator(req.Input)
		if err != nil {
			return nil, err
		}
		path = "/v1/announcements/" + currency + "/" + indicator
		if err := fxmacrodataDateWindow(req.Input, query); err != nil {
			return nil, err
		}
	case "fxmacrodata.get_latest_announcements":
		currency, err := fxmacrodataCurrency(req.Input, "currency")
		if err != nil {
			return nil, err
		}
		path = "/v1/announcements/" + currency + "/latest"
	case "fxmacrodata.get_release_calendar":
		currency, err := fxmacrodataCurrency(req.Input, "currency")
		if err != nil {
			return nil, err
		}
		path = "/v1/calendar/" + currency
		if value, exists := req.Input["indicator"]; exists && value != nil {
			indicator, err := fxmacrodataIndicator(value)
			if err != nil {
				return nil, err
			}
			query.Set("indicator", indicator)
		}
		if err := fxmacrodataDate(req.Input, "startDate", "start_date", query); err != nil {
			return nil, err
		}
		if err := fxmacrodataDate(req.Input, "endDate", "end_date", query); err != nil {
			return nil, err
		}
	case "fxmacrodata.get_data_catalogue":
		currency, err := fxmacrodataCurrency(req.Input, "currency")
		if err != nil {
			return nil, err
		}
		path = "/v1/data_catalogue/" + currency
	case "fxmacrodata.get_forex":
		base, err := fxmacrodataCurrency(req.Input, "base")
		if err != nil {
			return nil, err
		}
		quote, err := fxmacrodataCurrency(req.Input, "quote")
		if err != nil {
			return nil, err
		}
		path = "/v1/forex/" + base + "/" + quote
		if err := fxmacrodataDateWindow(req.Input, query); err != nil {
			return nil, err
		}
	case "fxmacrodata.get_cot":
		currency, err := fxmacrodataCurrency(req.Input, "currency")
		if err != nil {
			return nil, err
		}
		path = "/v1/cot/" + currency
		if err := fxmacrodataDateWindow(req.Input, query); err != nil {
			return nil, err
		}
	default:
		return nil, runtimeErr(ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := e.baseURL + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	headers := map[string]string{}
	if apiKey != "" {
		headers["x-api-key"] = apiKey
	}

	raw, status, err := doProviderCall(ctx, e.client, providerCall{Method: http.MethodGet, URL: target, Headers: headers})
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, fxmacrodataStatusError(raw, status, apiKey)
	}

	return providerJSONObject(raw, "FXMacroData response")
}

// fxmacrodataCredential reads the optional apiKey from the Connection
// credential JSON. A no_auth Connection has no credential payload.
func fxmacrodataCredential(credentials string) (string, error) {
	if strings.TrimSpace(credentials) == "" {
		return "", nil
	}
	var payload struct {
		APIKey string `json:"apiKey"`
	}
	if err := json.Unmarshal([]byte(credentials), &payload); err != nil {
		return "", runtimeErr(ErrCredentialInvalid, "The FXMacroData Connection credential must be JSON with an apiKey.")
	}

	return strings.TrimSpace(payload.APIKey), nil
}

func fxmacrodataCurrency(input map[string]any, name string) (string, error) {
	value, err := providerInputString(input, name)
	if err != nil {
		return "", err
	}
	code := strings.ToLower(strings.TrimSpace(value))
	if !fxmacrodataCurrencyPattern.MatchString(code) {
		return "", runtimeErr(ErrInvalidInput, "%s must be a three-letter currency code.", name)
	}

	return code, nil
}

func fxmacrodataIndicator(value any) (string, error) {
	text, ok := value.(string)
	if !ok || strings.TrimSpace(text) == "" {
		return "", runtimeErr(ErrInvalidInput, "indicator must be a slug such as inflation or policy_rate.")
	}
	slug := strings.ToLower(strings.TrimSpace(text))
	if !fxmacrodataIndicatorPattern.MatchString(slug) {
		return "", runtimeErr(ErrInvalidInput, "indicator must be a slug such as inflation or policy_rate.")
	}

	return slug, nil
}

func fxmacrodataCurrencyAndIndicator(input map[string]any) (string, string, error) {
	currency, err := fxmacrodataCurrency(input, "currency")
	if err != nil {
		return "", "", err
	}
	value, exists := input["indicator"]
	if !exists {
		return "", "", runtimeErr(ErrInvalidInput, "indicator must be a non-empty string.")
	}
	indicator, err := fxmacrodataIndicator(value)
	if err != nil {
		return "", "", err
	}

	return currency, indicator, nil
}

func fxmacrodataDate(input map[string]any, name, parameter string, query url.Values) error {
	value := providerOptionalString(input, name)
	if value == "" {
		return nil
	}
	if !fxmacrodataDatePattern.MatchString(value) {
		return runtimeErr(ErrInvalidInput, "%s must be a date as YYYY-MM-DD.", name)
	}
	query.Set(parameter, value)

	return nil
}

func fxmacrodataDateWindow(input map[string]any, query url.Values) error {
	if err := fxmacrodataDate(input, "startDate", "start_date", query); err != nil {
		return err
	}
	if err := fxmacrodataDate(input, "endDate", "end_date", query); err != nil {
		return err
	}
	if limit, ok, err := providerOptionalInt(input, "limit"); err != nil {
		return err
	} else if ok {
		if limit < 1 || limit > 100 {
			return runtimeErr(ErrInvalidInput, "limit must be between 1 and 100.")
		}
		query.Set("limit", strconv.Itoa(limit))
	}
	if offset, ok, err := providerOptionalInt(input, "offset"); err != nil {
		return err
	} else if ok {
		if offset < 0 {
			return runtimeErr(ErrInvalidInput, "offset must not be negative.")
		}
		query.Set("offset", strconv.Itoa(offset))
	}

	return nil
}

// fxmacrodataStatusError maps an upstream error onto the runtime conventions.
// A keyless request for paid data (api_key_required) is invalid input rather
// than a broken credential, authorization failures become 502 and a known key
// is removed from the message.
func fxmacrodataStatusError(raw []byte, status int, apiKey string) error {
	message := ""
	code := ""
	if value, err := providerJSONValue(raw); err == nil {
		switch payload := value.(type) {
		case map[string]any:
			code, _ = payload["code"].(string)
			for _, field := range []string{"detail", "message"} {
				if text, _ := payload[field].(string); text != "" {
					message = text
					break
				}
			}
		case string:
			message = payload
		}
	}
	if strings.TrimSpace(message) == "" {
		message = fmt.Sprintf("FXMacroData request failed with HTTP %d", status)
	}
	if apiKey != "" {
		message = strings.ReplaceAll(message, apiKey, "[REDACTED]")
	}

	if (status == http.StatusUnauthorized || status == http.StatusForbidden) && code == "api_key_required" {
		return runtimeErr(ErrInvalidInput, "%s", message)
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		status = http.StatusBadGateway
	}

	return providerStatusError(status, message)
}
