package devtools

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

// zyteAPIBaseURL is the Zyte API root.
const zyteAPIBaseURL = "https://api.zyte.com/v1"

// zyteAPIExtractPath is the extraction endpoint.
const zyteAPIExtractPath = "/extract"

// ZyteAPIExecutor implements the Zyte API extraction actions.
type ZyteAPIExecutor struct {
	Client  *http.Client
	BaseURL string
}

func NewZyteAPIExecutor() *ZyteAPIExecutor {
	return &ZyteAPIExecutor{Client: http.DefaultClient, BaseURL: zyteAPIBaseURL}
}

func (e *ZyteAPIExecutor) baseURL() string {
	if strings.TrimSpace(e.BaseURL) == "" {
		return zyteAPIBaseURL
	}

	return strings.TrimRight(e.BaseURL, "/")
}

func (e *ZyteAPIExecutor) client() *http.Client {
	if e.Client == nil {
		return http.DefaultClient
	}

	return e.Client
}

func (e *ZyteAPIExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	fields := map[string]string{
		"zyte_api.fetch_browser_html":   "browserHtml",
		"zyte_api.extract_product":      "product",
		"zyte_api.extract_article":      "article",
		"zyte_api.extract_page_content": "pageContent",
	}
	field, ok := fields[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "Zyte API", providers.APIKeyBasic(":"))
	if err != nil {
		return nil, err
	}

	target, err := providers.ProviderInputString(req.Input, "url")
	if err != nil {
		return nil, err
	}
	target, err = zyteAPIPublicURL(target)
	if err != nil {
		return nil, err
	}

	body := map[string]any{"url": target, field: true}
	if ipType := providers.ProviderOptionalString(req.Input, "ipType"); ipType != "" {
		body["ipType"] = ipType
	}
	if extractFrom := providers.ProviderOptionalString(req.Input, "extractFrom"); extractFrom != "" && field != "browserHtml" {
		body[field+"Options"] = map[string]any{"extractFrom": extractFrom}
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client(), providers.ProviderCall{
		Method: http.MethodPost,
		URL:    e.baseURL() + zyteAPIExtractPath,
		Body:   body,
		Headers: map[string]string{
			auth.HeaderName: auth.HeaderValue,
		},
	})
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, zyteAPIErrorMessage(raw))
	}

	payload, err := providers.ProviderJSONObject(raw, "Zyte API")
	if err != nil {
		return nil, err
	}
	resultURL, ok := payload["url"].(string)
	if !ok || strings.TrimSpace(resultURL) == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Zyte API extract response did not include url.")
	}

	result := map[string]any{"url": resultURL}
	if statusCode, ok := payload["statusCode"]; ok {
		result["statusCode"] = statusCode
	}
	switch field {
	case "browserHtml":
		html, ok := payload[field].(string)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Zyte API extract response did not include browserHtml.")
		}
		result[field] = html
	default:
		value, ok := payload[field].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Zyte API extract response did not include %s.", field)
		}
		result[field] = value
	}

	return result, nil
}

func zyteAPIPublicURL(value string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(value))
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return "", contract.Errorf(contract.ErrInvalidInput, "url must be an absolute public HTTP or HTTPS URL.")
	}
	if parsed.User != nil {
		return "", contract.Errorf(contract.ErrInvalidInput, "url must not include credentials.")
	}

	return parsed.String(), nil
}

func zyteAPIErrorMessage(raw []byte) string {
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return ""
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, field := range []string{"detail", "title", "type"} {
		if message, ok := record[field].(string); ok && strings.TrimSpace(message) != "" {
			return message
		}
	}

	return ""
}
