package services

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"

	"app/services/contract"
)

const quickChartBaseURL = "https://quickchart.io"

// QuickChartExecutor is a Go-native port of the QuickChart URL builders and
// the short-URL API. Client and BaseURL are overridable in tests.
type QuickChartExecutor struct {
	Client  *http.Client
	BaseURL string
}

func (e QuickChartExecutor) baseURL() string {
	if e.BaseURL != "" {
		return e.BaseURL
	}

	return quickChartBaseURL
}

func (e QuickChartExecutor) client() *http.Client {
	if e.Client != nil {
		return e.Client
	}

	return http.DefaultClient
}

func (e QuickChartExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var url string
	var err error
	switch req.ActionID {
	case "quickchart.build_chart_url":
		url, err = quickChartChartURL(e.baseURL(), req.Input)
	case "quickchart.build_qr_url":
		url, err = quickChartQRURL(e.baseURL(), req.Input)
	case "quickchart.create_chart_short_url":
		return e.createChartShortURL(ctx, req.Input)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if err != nil {
		return nil, err
	}

	return map[string]any{"url": url}, nil
}

func (e QuickChartExecutor) createChartShortURL(ctx context.Context, input map[string]any) (any, error) {
	chart, ok := input["chart"].(map[string]any)
	if !ok || len(chart) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "chart must be a non-empty object")
	}
	body := map[string]any{"chart": chart}
	for key, value := range quickChartCompact(input, "width", "height", "devicePixelRatio", "backgroundColor", "version", "format", "key") {
		body[key] = value
	}

	raw, status, err := doProviderCall(ctx, e.client(), providerCall{
		Method: http.MethodPost,
		URL:    e.baseURL() + "/chart/create",
		Body:   body,
	})
	if err != nil {
		return nil, err
	}

	var payload any
	if text := strings.TrimSpace(string(raw)); text != "" {
		if err := json.Unmarshal(raw, &payload); err != nil {
			payload = text
		}
	}
	if status < 200 || status >= 300 {
		message := quickChartErrorMessage(payload)
		if message == "" {
			message = http.StatusText(status)
		}
		if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusUnprocessableEntity {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s", message)
		}

		return nil, providerStatusError(status, message)
	}

	record, _ := payload.(map[string]any)
	success, _ := record["success"].(bool)
	var shortURL any
	if value, ok := record["url"].(string); ok {
		shortURL = value
	}

	return map[string]any{"success": success, "url": shortURL, "raw": payload}, nil
}

func quickChartErrorMessage(payload any) string {
	switch value := payload.(type) {
	case string:
		return strings.TrimSpace(value)
	case map[string]any:
		for _, field := range []string{"message", "error", "detail"} {
			if text, _ := value[field].(string); strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
		}
	}

	return ""
}

// quickChartCompact drops absent, null and empty values before a request.
func quickChartCompact(input map[string]any, keys ...string) map[string]any {
	out := make(map[string]any, len(keys))
	for _, key := range keys {
		value, ok := input[key]
		if !ok || value == nil {
			continue
		}
		switch typed := value.(type) {
		case string:
			if typed == "" {
				continue
			}
		case float64:
			if typed == 0 {
				continue
			}
		}
		out[key] = value
	}

	return out
}

func quickChartChartURL(baseURL string, input map[string]any) (string, error) {
	chart, ok := input["chart"].(map[string]any)
	if !ok || len(chart) == 0 {
		return "", contract.Errorf(contract.ErrInvalidInput, "chart must be a non-empty object")
	}
	raw, err := json.Marshal(chart)
	if err != nil {
		return "", contract.Errorf(contract.ErrInvalidInput, "encode chart: %s", err)
	}
	params := []string{"chart=" + jsEncode(string(raw))}
	for _, key := range []string{"width", "height", "devicePixelRatio", "backgroundColor", "version", "format"} {
		value, present, err := quickChartParam(input, key)
		if err != nil {
			return "", err
		}
		if present {
			params = append(params, key+"="+value)
		}
	}
	return baseURL + "/chart?" + strings.Join(params, "&"), nil
}

func quickChartQRURL(baseURL string, input map[string]any) (string, error) {
	text, ok := input["text"].(string)
	if !ok || text == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "text is required")
	}
	params := []string{"text=" + jsEncode(text)}
	for _, key := range []string{"size", "margin", "dark", "light", "ecLevel", "format"} {
		value, present, err := quickChartParam(input, key)
		if err != nil {
			return "", err
		}
		if present {
			params = append(params, key+"="+value)
		}
	}
	return baseURL + "/qr?" + strings.Join(params, "&"), nil
}

func quickChartParam(input map[string]any, key string) (string, bool, error) {
	value, ok := input[key]
	if !ok || value == nil {
		return "", false, nil
	}
	switch v := value.(type) {
	case string:
		if v == "" {
			return "", false, nil
		}
		return jsEncode(v), true, nil
	case float64:
		if v == 0 {
			return "", false, nil
		}
		if math.Trunc(v) != v {
			return "", false, contract.Errorf(contract.ErrInvalidInput, "%s must be an integer", key)
		}
		return strconv.FormatFloat(v, 'f', -1, 64), true, nil
	case int:
		if v == 0 {
			return "", false, nil
		}
		return strconv.Itoa(v), true, nil
	default:
		return "", false, contract.Errorf(contract.ErrInvalidInput, "%s has unsupported type %T", key, value)
	}
}

// jsEncode matches encodeURIComponent for URL query values, including the
// characters Go's QueryEscape encodes differently (space and !'()*).
func jsEncode(value string) string {
	var b strings.Builder
	for i := 0; i < len(value); i++ {
		c := value[i]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' ||
			strings.ContainsRune("-_.~!'()*", rune(c)) {
			b.WriteByte(c)
			continue
		}
		fmt.Fprintf(&b, "%%%02X", c)
	}
	return b.String()
}
