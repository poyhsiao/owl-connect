package marketing

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const klicktippBaseURL = "https://api.klicktipp.com"

// klicktippExecutor implements the KlickTipp subscriber signin/signoff/signout actions.
type klicktippExecutor struct {
	client  *http.Client
	baseURL string
}

func NewKlicktippExecutor() *klicktippExecutor {
	return &klicktippExecutor{client: http.DefaultClient, baseURL: klicktippBaseURL}
}

func (e *klicktippExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "KlickTipp", providers.APIKeyJSONBody("apikey"))
	if err != nil {
		return nil, err
	}

	var path string
	body := map[string]any{"apikey": auth.BodyValue}
	switch req.ActionID {
	case "klicktipp.signin":
		path = "/subscriber/signin"
		if email := providers.ProviderOptionalString(req.Input, "email"); email != "" {
			body["email"] = email
		}
		if smsnumber := providers.ProviderOptionalString(req.Input, "smsnumber"); smsnumber != "" {
			body["smsnumber"] = smsnumber
		}
		if fields, ok := req.Input["fields"].(map[string]any); ok {
			body["fields"] = fields
		}
	case "klicktipp.signout", "klicktipp.signoff":
		path = "/subscriber/signout"
		if req.ActionID == "klicktipp.signoff" {
			path = "/subscriber/signoff"
		}
		email, err := providers.ProviderInputString(req.Input, "email")
		if err != nil {
			return nil, err
		}
		body["email"] = email
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     strings.TrimRight(e.baseURL, "/") + path,
		Body:    body,
		Headers: map[string]string{"Accept": "application/json", "Content-Type": "application/json"},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, klicktippStatusError(raw, status, secret)
	}
	if status < 200 || status >= 300 || klicktippErrorCode(payload) == 100 {
		return nil, klicktippStatusError(raw, status, secret)
	}

	if req.ActionID == "klicktipp.signin" {
		items, ok := payload.([]any)
		if !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "KlickTipp signin response must be a string array.")
		}
		urls := make([]any, 0, len(items))
		for _, item := range items {
			text, ok := item.(string)
			if !ok {
				return nil, providers.ProviderStatusError(http.StatusBadGateway, "KlickTipp signin response must be a string array.")
			}
			urls = append(urls, text)
		}
		return map[string]any{"redirect_urls": urls}, nil
	}

	items, ok := payload.([]any)
	if !ok {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "KlickTipp boolean result must be an array.")
	}
	results := make([]any, 0, len(items))
	success := len(items) > 0
	for _, item := range items {
		value, ok := item.(bool)
		if !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "KlickTipp boolean result must be an array.")
		}
		if !value {
			success = false
		}
		results = append(results, value)
	}

	return map[string]any{"success": success, "results": results}, nil
}

func klicktippErrorCode(payload any) int {
	object, ok := payload.(map[string]any)
	if !ok {
		return 0
	}
	value, _ := object["error"].(float64)
	return int(value)
}

func klicktippStatusError(raw []byte, status int, secret string) error {
	message := ""
	if value, err := providers.ProviderJSONValue(raw); err == nil {
		message = klicktippErrorMessage(value)
	} else {
		message = strings.TrimSpace(string(raw))
	}
	if message == "" {
		message = "KlickTipp request failed with HTTP " + strconv.Itoa(status)
	}

	return providers.ProviderStatusError(status, providers.ProviderRedactKey(message, secret))
}

func klicktippErrorMessage(payload any) string {
	switch typed := payload.(type) {
	case string:
		return strings.TrimSpace(typed)
	case []any:
		parts := make([]string, 0, len(typed))
		for _, item := range typed {
			if text, ok := item.(string); ok {
				parts = append(parts, text)
			}
		}
		return strings.Join(parts, "; ")
	case map[string]any:
		parts := []string{}
		if code := klicktippErrorCode(typed); code != 0 {
			parts = append(parts, "error "+strconv.Itoa(code))
		}
		if code, ok := typed["code"].(float64); ok {
			parts = append(parts, "code "+strconv.FormatFloat(code, 'f', -1, 64))
		}
		for _, field := range []string{"field", "name", "reason", "field_value", "message"} {
			if text, _ := typed[field].(string); text != "" {
				parts = append(parts, field+" "+text)
			}
		}
		if len(parts) > 0 {
			return "KlickTipp request failed: " + strings.Join(parts, ", ")
		}
	}

	return ""
}
