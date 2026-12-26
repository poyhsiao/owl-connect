package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const browserlessBaseURL = "https://production-sfo.browserless.io"

type browserlessExecutor struct {
	client              *http.Client
	baseURL             string
	AllowPrivateNetwork bool
	// upload stores generated screenshots and PDFs in transit storage; tests replace it.
	upload providers.TransitUploader
}

func NewBrowserlessExecutor(upload providers.TransitUploader) *browserlessExecutor {
	return &browserlessExecutor{
		client:              http.DefaultClient,
		baseURL:             browserlessBaseURL,
		AllowPrivateNetwork: providers.AllowPrivateNetwork(),
		upload:              upload,
	}
}

func (e *browserlessExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "browserless.fetch_content", "browserless.take_screenshot", "browserless.generate_pdf":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "Browserless", providers.APIKeyQuery("token"))
	if err != nil {
		return nil, err
	}
	body, err := e.browserlessRequestBody(req.Input)
	if err != nil {
		return nil, err
	}

	if req.ActionID == "browserless.fetch_content" {
		return e.fetchContent(ctx, auth, body)
	}

	path := "/screenshot"
	if req.ActionID == "browserless.generate_pdf" {
		path = "/pdf"
	}

	return e.fetchBinary(ctx, req, auth, path, body)
}

func (e *browserlessExecutor) fetchContent(ctx context.Context, auth providers.APIKeyAuth, body map[string]any) (any, error) {
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodPost,
		URL:    browserlessURL(e.baseURL, "/content", auth.QueryValue),
		Body:   body,
		Headers: map[string]string{
			"accept":        "text/html",
			"cache-control": "no-cache",
			"content-type":  "application/json",
			"user-agent":    providers.ProviderUserAgent,
		},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, auth.QueryValue)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(browserlessError(status, raw), auth.QueryValue)
	}

	return map[string]any{"html": string(raw)}, nil
}

func (e *browserlessExecutor) fetchBinary(ctx context.Context, req contract.ExecuteRequest, auth providers.APIKeyAuth, path string, body map[string]any) (any, error) {
	if e.upload == nil {
		return nil, contract.Errorf(contract.ErrPolicyDenied, "Transit file storage is not enabled.")
	}

	var header http.Header
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodPost,
		URL:    browserlessURL(e.baseURL, path, auth.QueryValue),
		Body:   body,
		Headers: map[string]string{
			"accept":        "*/*",
			"cache-control": "no-cache",
			"content-type":  "application/json",
			"user-agent":    providers.ProviderUserAgent,
		},
		ResponseHeader: &header,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, auth.QueryValue)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(browserlessError(status, raw), auth.QueryValue)
	}

	contentType := browserlessContentType(header.Get("content-type"))
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	name := browserlessFileName(req.ActionID, contentType)
	record, err := e.upload(ctx, req.Token, name, raw, contentType)
	if err != nil {
		return nil, err
	}

	return map[string]any{"file": map[string]any{
		"fileId":      strconv.FormatInt(record.ID, 10),
		"downloadUrl": "/v1/files/" + strconv.FormatInt(record.ID, 10),
		"sizeBytes":   record.Size,
		"name":        record.Filename,
		"mimeType":    contentType,
	}}, nil
}

func browserlessURL(baseURL, path, token string) string {
	return baseURL + path + "?token=" + url.QueryEscape(token)
}

func (e *browserlessExecutor) browserlessRequestBody(input map[string]any) (map[string]any, error) {
	body := map[string]any{}
	for _, name := range []string{"url", "html"} {
		value := providers.ProviderOptionalString(input, name)
		if value == "" {
			continue
		}
		if name == "url" {
			parsed, err := url.Parse(strings.TrimSpace(value))
			if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.User != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "url must be an absolute http(s) URL without credentials.")
			}
			if !e.AllowPrivateNetwork {
				if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
					return nil, contract.Errorf(contract.ErrInvalidInput, "url must not target a private address.")
				}
			}
			value = parsed.String()
		}
		body[name] = value
	}
	if value, ok := input["bestAttempt"].(bool); ok {
		body["bestAttempt"] = value
	}
	for _, name := range []string{"gotoOptions", "waitForEvent", "waitForSelector", "options"} {
		if value, ok := input[name].(map[string]any); ok {
			body[name] = value
		}
	}
	if value, ok, err := providers.ProviderOptionalInt(input, "waitForTimeout"); err != nil {
		return nil, err
	} else if ok {
		body["waitForTimeout"] = value
	}
	for _, name := range []string{"rejectResourceTypes", "rejectRequestPattern"} {
		if values := browserlessStringArray(input[name]); len(values) > 0 {
			body[name] = values
		}
	}
	for _, name := range []string{"addScriptTag", "addStyleTag"} {
		if values := browserlessTagArray(input[name]); len(values) > 0 {
			body[name] = values
		}
	}

	_, hasURL := body["url"]
	_, hasHTML := body["html"]
	if hasURL && hasHTML {
		return nil, contract.Errorf(contract.ErrInvalidInput, "url and html cannot be provided together")
	}
	if !hasURL && !hasHTML {
		return nil, contract.Errorf(contract.ErrInvalidInput, "url or html is required")
	}

	return body, nil
}

func browserlessStringArray(value any) []string {
	items, ok := value.([]any)
	if !ok {
		return nil
	}
	result := []string{}
	for _, item := range items {
		if text, ok := item.(string); ok {
			if trimmed := strings.TrimSpace(text); trimmed != "" {
				result = append(result, trimmed)
			}
		}
	}

	return result
}

func browserlessTagArray(value any) []map[string]any {
	items, ok := value.([]any)
	if !ok {
		return nil
	}
	result := []map[string]any{}
	for _, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			continue
		}
		tag := map[string]any{}
		for _, name := range []string{"url", "content"} {
			if text := providers.ProviderOptionalString(record, name); text != "" {
				tag[name] = text
			}
		}
		if len(tag) > 0 {
			result = append(result, tag)
		}
	}

	return result
}

func browserlessError(status int, raw []byte) error {
	message := browserlessErrorMessage(raw)
	if message == "" {
		message = "Browserless request failed with status " + strconv.Itoa(status)
	}

	switch {
	case status == http.StatusTooManyRequests:
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return providers.ProviderStatusError(http.StatusUnauthorized, message)
	case status >= 400 && status < 500:
		return providers.ProviderStatusError(http.StatusBadRequest, message)
	case status >= 500:
		return providers.ProviderStatusError(http.StatusBadGateway, message)
	default:
		return providers.ProviderStatusError(status, message)
	}
}

func browserlessErrorMessage(raw []byte) string {
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return ""
	}
	var payload any
	if json.Unmarshal(raw, &payload) == nil {
		if record, ok := payload.(map[string]any); ok {
			for _, name := range []string{"message", "error", "details"} {
				if value, ok := record[name].(string); ok && strings.TrimSpace(value) != "" {
					return strings.TrimSpace(value)
				}
			}
		}
	}

	return text
}

func browserlessContentType(value string) string {
	if index := strings.Index(value, ";"); index >= 0 {
		value = value[:index]
	}

	return strings.ToLower(strings.TrimSpace(value))
}

func browserlessFileName(actionID, contentType string) string {
	extension := "png"
	switch contentType {
	case "application/pdf":
		extension = "pdf"
	case "image/jpeg":
		extension = "jpg"
	case "image/webp":
		extension = "webp"
	}
	base := "browserless-screenshot"
	if actionID == "browserless.generate_pdf" {
		base = "browserless-document"
	}

	return base + "." + extension
}
