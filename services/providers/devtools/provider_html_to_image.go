package devtools

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const htmlToImageBaseURL = "https://app.html2img.com"

// htmlToImageExecutor implements the HTML to Image render and screenshot actions.
type htmlToImageExecutor struct {
	client  *http.Client
	baseURL string
}

func NewHtmlToImageExecutor() *htmlToImageExecutor {
	return &htmlToImageExecutor{client: http.DefaultClient, baseURL: htmlToImageBaseURL}
}

func (e *htmlToImageExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "html_to_image.convert_html_to_image":
		html, err := providers.ProviderInputString(req.Input, "html")
		if err != nil {
			return nil, err
		}
		body := map[string]any{"html": html}
		if err := htmlToImageSharedBody(req.Input, body); err != nil {
			return nil, err
		}

		return e.render(ctx, req, "/api/html", body)
	case "html_to_image.capture_website_screenshot":
		target, err := providers.ProviderInputString(req.Input, "url")
		if err != nil {
			return nil, err
		}
		body := map[string]any{"url": target}
		if selector := providers.ProviderOptionalString(req.Input, "selector"); selector != "" {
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
	if css := providers.ProviderOptionalString(input, "css"); css != "" {
		body["css"] = css
	}
	for _, name := range []string{"width", "height"} {
		value, ok, err := providers.ProviderOptionalInt(input, name)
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
	} else if dpi, ok, err := providers.ProviderOptionalInt(input, "dpi"); err != nil {
		return err
	} else if ok {
		body["dpi"] = dpi
	}
	if selector := providers.ProviderOptionalString(input, "wait_for_selector"); selector != "" {
		body["wait_for_selector"] = selector
	}
	if delay, ok, err := providers.ProviderOptionalInt(input, "ms_delay"); err != nil {
		return err
	} else if ok {
		body["ms_delay"] = delay
	}

	return nil
}

func (e *htmlToImageExecutor) render(ctx context.Context, req contract.ExecuteRequest, path string, body map[string]any) (any, error) {
	auth, err := providers.ResolveAPIKey(req.Credentials, "HTML to Image", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     e.baseURL + path,
		Body:    body,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, auth.HeaderValue)
	}

	payload := htmlToImagePayload(raw)
	if status < 200 || status >= 300 {
		return nil, htmlToImageStatusError(status, providers.ProviderRedactKey(htmlToImageMessage(payload), auth.HeaderValue))
	}

	return htmlToImageNormalize(payload)
}

func htmlToImagePayload(raw []byte) any {
	if strings.TrimSpace(string(raw)) == "" {
		return nil
	}
	payload, err := providers.ProviderJSONValue(raw)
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
		return providers.ProviderStatusError(status, message)
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return providers.ProviderStatusError(http.StatusBadGateway, message)
	case status == http.StatusBadRequest || status == http.StatusUnprocessableEntity:
		return providers.ProviderStatusError(http.StatusBadRequest, message)
	case status == http.StatusNotFound:
		return providers.ProviderStatusError(http.StatusBadGateway, message)
	default:
		return providers.ProviderStatusError(status, message)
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
