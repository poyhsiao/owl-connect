package services

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
)

const screenshotFyiBaseURL = "https://www.screenshot.fyi"

type screenshotFyiExecutor struct {
	client  *http.Client
	baseURL string
}

func newScreenshotFyiExecutor() *screenshotFyiExecutor {
	return &screenshotFyiExecutor{client: http.DefaultClient, baseURL: screenshotFyiBaseURL}
}

func (e *screenshotFyiExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if req.ActionID != "screenshot_fyi.take_screenshot" {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := resolveAPIKey(req.Credentials, "screenshot.fyi", apiKeyQuery("accessKey"))
	if err != nil {
		return nil, err
	}
	target, err := providerInputString(req.Input, "url")
	if err != nil {
		return nil, err
	}

	query := url.Values{}
	query.Set(auth.QueryName, auth.QueryValue)
	query.Set("url", target)
	for _, field := range []string{"width", "height"} {
		if value, ok, err := providerOptionalInt(req.Input, field); err != nil {
			return nil, err
		} else if ok {
			query.Set(field, strconv.Itoa(value))
		}
	}
	for _, field := range []string{"fullPage", "darkMode", "disableCookieBanners"} {
		if value, ok := req.Input[field].(bool); ok {
			query.Set(field, strconv.FormatBool(value))
		}
	}

	raw, status, err := doProviderCall(ctx, e.client, providerCall{
		Method: http.MethodGet,
		URL:    e.baseURL + "/api/take?" + query.Encode(),
	})
	if err != nil {
		return nil, providerRedactError(err, auth.QueryValue)
	}

	var payload any
	if text := strings.TrimSpace(string(raw)); text != "" {
		if err := json.Unmarshal(raw, &payload); err != nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "screenshot.fyi returned invalid JSON.")
		}
	}
	if status < 200 || status >= 300 {
		message := screenshotFyiErrorMessage(payload)
		if message == "" {
			message = "screenshot.fyi request failed with status " + strconv.Itoa(status)
		}
		return nil, providerStatusError(status, providerRedactKey(message, auth.QueryValue))
	}

	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "screenshot.fyi capture response did not include url.")
	}
	screenshotURL, ok := record["url"].(string)
	if !ok || strings.TrimSpace(screenshotURL) == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "screenshot.fyi capture response did not include url.")
	}

	return map[string]any{"url": screenshotURL}, nil
}

func screenshotFyiErrorMessage(payload any) string {
	if text, ok := payload.(string); ok {
		return strings.TrimSpace(text)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	topLevel, _ := record["error"].(string)
	topLevel = strings.TrimSpace(topLevel)
	detail := ""
	if details, ok := record["details"].([]any); ok && len(details) > 0 {
		if first, ok := details[0].(map[string]any); ok {
			detail, _ = first["message"].(string)
			detail = strings.TrimSpace(detail)
		}
	}
	if topLevel != "" && detail != "" {
		return topLevel + ": " + detail
	}
	if topLevel != "" {
		return topLevel
	}

	return detail
}
