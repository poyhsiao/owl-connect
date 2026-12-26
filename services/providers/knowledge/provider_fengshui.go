package knowledge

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

const fengshuiDefaultBaseURL = "https://fengshui-api.com/api/v2"

type fengshuiExecutor struct {
	client  *http.Client
	baseURL string
}

func NewFengshuiExecutor() *fengshuiExecutor {
	return &fengshuiExecutor{client: http.DefaultClient, baseURL: fengshuiDefaultBaseURL}
}

var fengshuiActionPaths = map[string]string{
	"fengshui.get_zodiac_year":          "/zodiac/year",
	"fengshui.get_zodiac_month":         "/zodiac/month",
	"fengshui.get_zodiac_day":           "/zodiac/day",
	"fengshui.get_zodiac_hour":          "/zodiac/hour",
	"fengshui.get_zodiac_allies":        "/zodiac/allies",
	"fengshui.get_zodiac_enemy":         "/zodiac/enemy",
	"fengshui.get_zodiac_secret_friend": "/zodiac/secret-friend",
	"fengshui.get_zodiac_peach_blossom": "/zodiac/peach-blossom",
	"fengshui.get_compatibility":        "/compatibility",
	"fengshui.get_kua":                  "/feng-shui/kua",
	"fengshui.get_eight_mansions":       "/feng-shui/eight-mansions",
	"fengshui.get_flying_star":          "/feng-shui/flying-star",
	"fengshui.check_lucky_dimension":    "/feng-shui/lucky-dimension",
	"fengshui.get_key_status":           "/me",
}

var fengshuiDefaultCalendar = map[string]bool{
	"fengshui.get_zodiac_year":          true,
	"fengshui.get_zodiac_month":         true,
	"fengshui.get_zodiac_allies":        true,
	"fengshui.get_zodiac_enemy":         true,
	"fengshui.get_zodiac_secret_friend": true,
	"fengshui.get_zodiac_peach_blossom": true,
	"fengshui.get_compatibility":        true,
	"fengshui.get_kua":                  true,
}

func (e *fengshuiExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	path, ok := fengshuiActionPaths[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Feng Shui API", providers.APIKeyHeader("X-API-Key", ""))
	if err != nil {
		return nil, err
	}

	params := map[string]any{}
	for key, value := range req.Input {
		if value != nil {
			params[key] = value
		}
	}
	if fengshuiDefaultCalendar[req.ActionID] && params["calendar"] == nil {
		params["calendar"] = "lunar"
	}
	if req.ActionID == "fengshui.check_lucky_dimension" && params["unit"] == nil {
		params["unit"] = "mm"
	}
	for _, field := range []string{"date", "date1", "date2"} {
		if value, ok := params[field].(string); ok {
			if value < "1700-01-01" || value > "2300-12-31" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be between 1700-01-01 and 2300-12-31.", field)
			}
		}
	}
	for _, field := range []string{"animal", "animal1", "animal2"} {
		if value, ok := params[field].(string); ok {
			trimmed := strings.TrimSpace(value)
			if trimmed != "" {
				params[field] = strings.ToUpper(trimmed[:1]) + strings.ToLower(trimmed[1:])
			}
		}
	}
	if facing, ok := params["facing"].(string); ok {
		params["facing"] = strings.TrimSpace(facing)
	}
	if calendar, ok := params["calendar"].(string); ok && calendar != "lunar" && calendar != "solar" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "calendar must be lunar or solar.")
	}
	if unit, ok := params["unit"].(string); ok && unit != "mm" && unit != "cm" && unit != "in" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "unit must be mm, cm or in.")
	}

	query := url.Values{}
	var compatibilityType string
	for key, value := range params {
		if key == "type" {
			compatibilityType, _ = value.(string)
			continue
		}
		query.Set(key, fengshuiString(value))
	}
	target := strings.TrimRight(e.baseURL, "/") + path
	if req.ActionID == "fengshui.get_compatibility" {
		if compatibilityType != "love" && compatibilityType != "business" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "type must be love or business.")
		}
		target += "/" + providers.JSEncode(compatibilityType)
	}
	if len(query) > 0 {
		target += "?" + query.Encode()
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"X-API-Key": auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderRedactKey(fengshuiErrorMessage(value, status), secret)
		if status == http.StatusUnprocessableEntity {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s", message)
		}
		if status == http.StatusTooManyRequests {
			return nil, &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
		}
		return nil, providers.ProviderStatusError(status, message)
	}
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Feng Shui API returned a non-object JSON response.")
	}

	return record, nil
}

func fengshuiString(value any) string {
	switch v := value.(type) {
	case string:
		return v
	case bool:
		return strconv.FormatBool(v)
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case int:
		return strconv.Itoa(v)
	default:
		return fmt.Sprint(value)
	}
}

func fengshuiErrorMessage(value any, status int) string {
	record, ok := value.(map[string]any)
	if !ok {
		return ""
	}
	parts := []string{}
	for _, key := range []string{"detail", "title"} {
		if message, ok := record[key].(string); ok && strings.TrimSpace(message) != "" {
			parts = append(parts, strings.TrimSpace(message))
		}
	}
	if errors, ok := record["errors"].([]any); ok {
		for _, item := range errors {
			entry, ok := item.(map[string]any)
			if !ok {
				continue
			}
			message, _ := entry["message"].(string)
			if strings.TrimSpace(message) == "" {
				continue
			}
			parameter, _ := entry["parameter"].(string)
			if parameter != "" {
				message = parameter + ": " + message
			}
			parts = append(parts, strings.TrimSpace(message))
		}
	}
	if len(parts) > 0 {
		return strings.Join(parts, "; ")
	}

	return "Feng Shui API request failed with status " + strconv.Itoa(status)
}
