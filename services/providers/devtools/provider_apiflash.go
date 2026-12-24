package devtools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	apiflashBaseURL        = "https://api.apiflash.com"
	apiflashScreenshotPath = "/v1/urltoimage"
	apiflashQuotaPath      = "/v1/urltoimage/quota"
)

// apiflashExecutor implements the ApiFlash screenshot, quota and screenshot
// metadata actions.
type apiflashExecutor struct {
	client              *http.Client
	baseURL             string
	AllowPrivateNetwork bool
}

func NewApiflashExecutor() *apiflashExecutor {
	return &apiflashExecutor{client: http.DefaultClient, baseURL: apiflashBaseURL, AllowPrivateNetwork: providers.AllowPrivateNetwork()}
}

func (e *apiflashExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "apiflash.capture_website_screenshot", "apiflash.get_quota_information", "apiflash.get_screenshot_metadata":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if req.ActionID == "apiflash.get_screenshot_metadata" {
		return e.metadata(ctx, req.Input)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "ApiFlash", providers.APIKeyQuery("access_key"))
	if err != nil {
		return nil, err
	}
	if req.ActionID == "apiflash.capture_website_screenshot" {
		return e.capture(ctx, auth, req.Input)
	}

	return e.quota(ctx, auth)
}

func (e *apiflashExecutor) capture(ctx context.Context, auth providers.APIKeyAuth, input map[string]any) (any, error) {
	if input["element_overlap"] == true && providers.ProviderOptionalString(input, "element") == "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "element_overlap requires element.")
	}
	if input["transparent"] == true && providers.ProviderOptionalString(input, "format") != "png" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "transparent capture requires format=png.")
	}
	target, err := providers.ProviderInputString(input, "url")
	if err != nil {
		return nil, err
	}

	query := url.Values{}
	query.Set("url", target)
	query.Set("response_type", "json")
	for _, name := range []string{
		"wait_for", "wait_until", "element", "format", "accept_language", "user_agent",
		"headers", "cookies", "fail_on_status",
	} {
		if value := providers.ProviderOptionalString(input, name); value != "" {
			query.Set(name, value)
		}
	}
	for _, name := range []string{"ttl", "width", "height", "delay", "quality"} {
		number, ok, err := providers.ProviderOptionalInt(input, name)
		if err != nil {
			return nil, err
		}
		if ok {
			query.Set(name, strconv.Itoa(number))
		}
	}
	for _, name := range []string{
		"fresh", "full_page", "scroll_page", "element_overlap", "transparent",
		"extract_html", "extract_text", "no_ads", "no_tracking", "no_cookie_banners",
	} {
		if value, ok := input[name].(bool); ok {
			query.Set(name, strconv.FormatBool(value))
		}
	}

	header := http.Header{}
	raw, status, err := e.call(ctx, auth, apiflashScreenshotPath, query, http.MethodGet, &header)
	if err != nil {
		return nil, err
	}
	payload, err := apiflashPayload(raw)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, apiflashStatusError(status, payload, auth.QueryValue, false)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "ApiFlash capture response must be an object.")
	}
	screenshotURL, _ := record["url"].(string)
	if screenshotURL == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "ApiFlash capture response did not include screenshot url.")
	}
	out := map[string]any{"url": screenshotURL}
	if value, ok := record["extracted_html"].(string); ok && value != "" {
		out["extracted_html"] = value
	}
	if value, ok := record["extracted_text"].(string); ok && value != "" {
		out["extracted_text"] = value
	}
	if quota := apiflashQuotaHeaders(header); quota != nil {
		out["quota"] = quota
	}

	return out, nil
}

func (e *apiflashExecutor) quota(ctx context.Context, auth providers.APIKeyAuth) (any, error) {
	raw, status, err := e.call(ctx, auth, apiflashQuotaPath, nil, http.MethodGet, nil)
	if err != nil {
		return nil, err
	}
	payload, err := apiflashPayload(raw)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, apiflashStatusError(status, payload, auth.QueryValue, false)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "ApiFlash quota response must be an object.")
	}
	limit, limitOK := apiflashInteger(record["limit"])
	remaining, remainingOK := apiflashInteger(record["remaining"])
	reset, resetOK := apiflashInteger(record["reset"])
	if !limitOK || !remainingOK || !resetOK {
		return nil, contract.Errorf(contract.ErrProviderRequest, "ApiFlash quota response is missing required fields.")
	}

	return map[string]any{"limit": limit, "remaining": remaining, "reset": reset}, nil
}

func (e *apiflashExecutor) metadata(ctx context.Context, input map[string]any) (any, error) {
	target, ok := input["url"].(string)
	if !ok || strings.TrimSpace(target) == "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "url is required.")
	}
	publicURL, err := e.publicURL(target)
	if err != nil {
		return nil, err
	}

	header := http.Header{}
	raw, status, err := providers.DoProviderCall(ctx, e.metadataClient(), providers.ProviderCall{
		Method:         http.MethodHead,
		URL:            publicURL,
		ResponseHeader: &header,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, "")
	}
	if status < 200 || status >= 300 {
		payload, _ := apiflashPayload(raw)
		return nil, apiflashStatusError(status, payload, "", true)
	}

	out := map[string]any{"url": publicURL}
	for field, name := range map[string]string{
		"content_type": "Content-Type", "etag": "ETag",
		"last_modified": "Last-Modified", "cache_control": "Cache-Control",
	} {
		if value := header.Get(name); value != "" {
			out[field] = value
		}
	}
	if length, ok := apiflashHeaderInteger(header, "Content-Length"); ok {
		out["content_length"] = length
	}

	return out, nil
}

// metadataClient clones the HTTP client with a redirect policy that re-checks
// every redirect target, so a public URL cannot bounce into a private address.
func (e *apiflashExecutor) metadataClient() *http.Client {
	client := *e.client
	previousRedirect := client.CheckRedirect
	client.CheckRedirect = func(request *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return errors.New("stopped after 10 redirects")
		}
		if previousRedirect != nil {
			if err := previousRedirect(request, via); err != nil {
				return err
			}
		}
		if e.AllowPrivateNetwork {
			return nil
		}

		return providers.CheckPublicProviderTarget(request.URL.Hostname())
	}

	return &client
}

func (e *apiflashExecutor) publicURL(value string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(value))
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return "", contract.Errorf(contract.ErrInvalidInput, "url must be an absolute http(s) URL.")
	}
	if !e.AllowPrivateNetwork {
		if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
			return "", contract.Errorf(contract.ErrInvalidInput, "url must not target a private address.")
		}
	}

	return parsed.String(), nil
}

func (e *apiflashExecutor) call(ctx context.Context, auth providers.APIKeyAuth, path string, query url.Values, method string, header *http.Header) ([]byte, int, error) {
	if query == nil {
		query = url.Values{}
	}
	if auth.QueryName != "" {
		query.Set(auth.QueryName, auth.QueryValue)
	}
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:         method,
		URL:            target,
		ResponseHeader: header,
	})
	if err != nil {
		return nil, 0, providers.ProviderRedactError(err, auth.QueryValue)
	}

	return raw, status, nil
}

func apiflashPayload(raw []byte) (any, error) {
	if strings.TrimSpace(string(raw)) == "" {
		return nil, nil
	}
	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return string(raw), nil
	}

	return payload, nil
}

func apiflashStatusError(status int, payload any, secret string, metadata bool) error {
	message := providers.ProviderRedactKey(apiflashErrorMessage(payload), secret)
	if message == "" {
		message = fmt.Sprintf("ApiFlash request failed with status %d.", status)
	}
	if metadata {
		if status == http.StatusNotFound {
			return contract.Errorf(contract.ErrInvalidInput, "%s", message)
		}
		if status == http.StatusTooManyRequests {
			return providers.ProviderStatusError(status, message)
		}
		return providers.ProviderStatusError(status, message)
	}
	switch {
	case status == http.StatusTooManyRequests || status == http.StatusPaymentRequired:
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
	case status == http.StatusBadRequest:
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	default:
		return providers.ProviderStatusError(status, message)
	}
}

func apiflashErrorMessage(payload any) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	if record, ok := payload.(map[string]any); ok {
		for _, key := range []string{"message", "error", "error_message", "type"} {
			if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
		}
	}

	return ""
}

func apiflashQuotaHeaders(header http.Header) map[string]any {
	quota := map[string]any{}
	for field, name := range map[string]string{
		"limit": "X-Quota-Limit", "remaining": "X-Quota-Remaining", "reset": "X-Quota-Reset",
	} {
		if value, ok := apiflashHeaderInteger(header, name); ok {
			quota[field] = value
		}
	}
	if len(quota) == 0 {
		return nil
	}

	return quota
}

func apiflashHeaderInteger(header http.Header, name string) (int, bool) {
	raw := header.Get(name)
	if raw == "" {
		return 0, false
	}
	parsed, err := strconv.Atoi(raw)
	if err != nil {
		return 0, false
	}

	return parsed, true
}

func apiflashInteger(value any) (int, bool) {
	switch typed := value.(type) {
	case float64:
		if typed == float64(int(typed)) {
			return int(typed), true
		}
	case int:
		return typed, true
	}

	return 0, false
}
