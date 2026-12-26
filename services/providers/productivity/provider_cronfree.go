package productivity

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const cronfreeDefaultBaseURL = "https://login.cronfree.com/zapier"

type cronfreeExecutor struct {
	client  *http.Client
	baseURL string
}

func NewCronfreeExecutor() *cronfreeExecutor {
	return &cronfreeExecutor{client: http.DefaultClient, baseURL: cronfreeDefaultBaseURL}
}

func (e *cronfreeExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var body map[string]any
	switch req.ActionID {
	case "cronfree.create_schedule":
		hookURL, err := cronfreeHookURL(req.Input)
		if err != nil {
			return nil, err
		}
		body = map[string]any{"hookUrl": hookURL}
		for name, field := range map[string]string{
			"wdays": "weekdays", "months": "months", "mdays": "monthDays",
			"hours": "hours", "minutes": "minutes",
		} {
			values, err := cronfreeStringArray(req.Input[field], field)
			if err != nil {
				return nil, err
			}
			body[name] = values
		}
		timezone, err := providers.ProviderInputString(req.Input, "timezone")
		if err != nil {
			return nil, err
		}
		body["timezone"] = []string{timezone}
		if !cronfreeValidScheduleValues(body) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "schedule contains an invalid value.")
		}
	case "cronfree.delete_schedule":
		hookURL, err := cronfreeHookURL(req.Input)
		if err != nil {
			return nil, err
		}
		body = map[string]any{"hookUrl": hookURL}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	_, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Cronfree", providers.APIKeyJSONBody("license_key"))
	if err != nil {
		return nil, err
	}
	body["license_key"] = secret

	path := "/schedule"
	if req.ActionID == "cronfree.delete_schedule" {
		path = "/unschedule"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodPost,
		URL:    strings.TrimRight(e.baseURL, "/") + path,
		Headers: map[string]string{
			"Accept": "application/json",
		},
		Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "Cronfree returned invalid JSON")
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderRedactKey(strings.TrimSpace(providers.ProviderStringValue(payload)), secret)
		return nil, providers.ProviderStatusError(status, message)
	}

	return map[string]any{"result": payload}, nil
}

func cronfreeHookURL(input map[string]any) (string, error) {
	value, err := providers.ProviderInputString(input, "hookUrl")
	if err != nil {
		return "", err
	}
	parsed, err := url.Parse(value)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "hookUrl must be an HTTPS URL.")
	}
	return value, nil
}

func cronfreeStringArray(value any, name string) ([]string, error) {
	items, ok := value.([]any)
	if !ok || len(items) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a non-empty array of strings.", name)
	}
	result := make([]string, 0, len(items))
	for _, item := range items {
		text, ok := item.(string)
		if !ok || strings.TrimSpace(text) == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must contain non-empty strings.", name)
		}
		result = append(result, text)
	}
	return result, nil
}

func cronfreeValidScheduleValues(body map[string]any) bool {
	ranges := map[string]struct{ min, max int }{
		"wdays":   {-1, 6},
		"months":  {1, 12},
		"mdays":   {1, 31},
		"hours":   {0, 23},
		"minutes": {0, 59},
	}
	for name, bounds := range ranges {
		for _, raw := range body[name].([]string) {
			number, err := strconv.Atoi(raw)
			if err != nil {
				return false
			}
			if number == -1 {
				continue
			}
			if number < bounds.min || number > bounds.max {
				return false
			}
		}
	}
	return true
}
