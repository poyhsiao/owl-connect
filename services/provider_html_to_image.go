package services

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"app/services/contract"
)

const htmlToImageBaseURL = "https://app.html2img.com"

// htmlToImageExecutor implements the HTML to Image render and screenshot actions.
type htmlToImageExecutor struct {
	client  *http.Client
	baseURL string
}

func newHtmlToImageExecutor() *htmlToImageExecutor {
	return &htmlToImageExecutor{client: http.DefaultClient, baseURL: htmlToImageBaseURL}
}

func (e *htmlToImageExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "html_to_image.convert_html_to_image":
		html, err := providerInputString(req.Input, "html")
		if err != nil {
			return nil, err
		}
		body := map[string]any{"html": html}
		if err := htmlToImageSharedBody(req.Input, body); err != nil {
			return nil, err
		}

		return e.render(ctx, req, "/api/html", body)
	case "html_to_image.capture_website_screenshot":
		target, err := providerInputString(req.Input, "url")
		if err != nil {
			return nil, err
		}
		body := map[string]any{"url": target}
		if selector := providerOptionalString(req.Input, "selector"); selector != "" {
			body["selector"] = selector
		}
		if err := htmlToImageSharedBody(req.Input, body); err != nil {
			return nil, err
		}

		return e.render(ctx, req, "/api/screenshot", body)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func htmlToImageSharedBody(input map[string]any, body map[string]any) error {
	if css := providerOptionalString(input, "css"); css != "" {
		body["css"] = css
	}
	for _, name := range []string{"width", "height"} {
		value, ok, err := providerOptionalInt(input, name)
		if err != nil {
			return err
		}
		if ok {
			body[name] = value
		}
	}
	fullpage, hasFullpage := input["fullpage"].(bool)
	if hasFullpage {
		body["fullpage"] = fullpage
	}
	if fullpage {
		body["dpi"] = 1
	} else if dpi, ok, err := providerOptionalInt(input, "dpi"); err != nil {
		return err
	} else if ok {
		body["dpi"] = dpi
	}
	if selector := providerOptionalString(input, "wait_for_selector"); selector != "" {
		body["wait_for_selector"] = selector
	}
	if delay, ok, err := providerOptionalInt(input, "ms_delay"); err != nil {
		return err
	} else if ok {
		body["ms_delay"] = delay
	}

	return nil
}

func (e *htmlToImageExecutor) render(ctx context.Context, req contract.ExecuteRequest, path string, body map[string]any) (any, error) {
	auth, err := resolveAPIKey(req.Credentials, "HTML to Image", apiKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}

	raw, status, err := doProviderCall(ctx, e.client, providerCall{
		Method:  http.MethodPost,
		URL:     e.baseURL + path,
		Body:    body,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providerRedactError(err, auth.HeaderValue)
	}

	payload := htmlToImagePayload(raw)
	if status < 200 || status >= 300 {
		return nil, htmlToImageStatusError(status, providerRedactKey(htmlToImageMessage(payload), auth.HeaderValue))
	}

	return htmlToImageNormalize(payload)
}

func htmlToImagePayload(raw []byte) any {
	if strings.TrimSpace(string(raw)) == "" {
		return nil
	}
	payload, err := providerJSONValue(raw)
	if err != nil {
		return string(raw)
	}

	return payload
}

func htmlToImageNormalize(payload any) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "HTML to Image returned an empty response.")
	}
	success, ok := record["success"].(bool)
	if !ok || !success {
		message := htmlToImageMessage(payload)
		if message == "" {
			message = "HTML to Image did not return a successful response"
		}

		return nil, contract.Errorf(contract.ErrProviderRequest, "%s", message)
	}
	id, _ := record["id"].(string)
	target, _ := record["url"].(string)
	if id == "" || target == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "HTML to Image response did not include both id and url.")
	}

	normalized := map[string]any{"success": true, "id": id, "url": target}
	if credits, ok := record["credits_remaining"].(float64); ok && credits == float64(int(credits)) {
		normalized["credits_remaining"] = int(credits)
	}

	return normalized, nil
}

func htmlToImageStatusError(status int, message string) error {
	switch {
	case status == http.StatusTooManyRequests:
		return providerStatusError(status, message)
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return providerStatusError(http.StatusBadGateway, message)
	case status == http.StatusBadRequest || status == http.StatusUnprocessableEntity:
		return providerStatusError(http.StatusBadRequest, message)
	case status == http.StatusNotFound:
		return providerStatusError(http.StatusBadGateway, message)
	default:
		return providerStatusError(status, message)
	}
}

func htmlToImageMessage(payload any) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	base := ""
	for _, name := range []string{"error", "message", "detail", "title", "code"} {
		if text, ok := record[name].(string); ok && strings.TrimSpace(text) != "" {
			base = strings.TrimSpace(text)

			break
		}
	}
	detail := htmlToImageDetailMessage(record["details"])
	if base != "" && detail != "" && !strings.Contains(base, detail) {
		return base + ": " + detail
	}
	if base != "" {
		return base
	}

	return detail
}

func htmlToImageDetailMessage(value any) string {
	if text, ok := value.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	record, ok := value.(map[string]any)
	if !ok {
		return ""
	}
	for key, entry := range record {
		if text, ok := entry.(string); ok && strings.TrimSpace(text) != "" {
			return fmt.Sprintf("%s %s", key, strings.TrimSpace(text))
		}
		items, ok := entry.([]any)
		if !ok || len(items) == 0 {
			continue
		}
		if text, ok := items[0].(string); ok && strings.TrimSpace(text) != "" {
			return fmt.Sprintf("%s %s", key, strings.TrimSpace(text))
		}
	}

	return ""
}
