package comms

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	barkDefaultBaseURL = "https://api.day.app"
	barkSuccessCode    = 200
)

// barkExecutor implements Bark push notifications against api.day.app or a
// self-hosted Bark server.
type barkExecutor struct {
	client *http.Client
}

func NewBarkExecutor() *barkExecutor {
	return &barkExecutor{client: http.DefaultClient}
}

func (e *barkExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "bark.send_notification", "bark.send_batch_notifications", "bark.send_encrypted_notification", "bark.get_server_info":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	_, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Bark", providers.APIKeyJSONBody("device_key"))
	if err != nil {
		return nil, err
	}
	deviceKey, baseURL, err := e.resolveCredential(ctx, secret, barkCredentialBaseURL(req.Credentials))
	if err != nil {
		return nil, err
	}

	if req.ActionID == "bark.get_server_info" {
		return e.serverInfo(ctx, baseURL)
	}

	body := map[string]any{"device_key": deviceKey}
	switch req.ActionID {
	case "bark.send_notification":
		for name, value := range barkNotificationPayload(req.Input) {
			body[name] = value
		}
	case "bark.send_batch_notifications":
		delete(body, "device_key")
		keys, err := barkStringArray(req.Input["device_keys"], "device_keys")
		if err != nil {
			return nil, err
		}
		if len(keys) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "device_keys is required.")
		}
		body["device_keys"] = keys
		for name, value := range barkNotificationPayload(req.Input) {
			body[name] = value
		}
	case "bark.send_encrypted_notification":
		ciphertext, err := providers.ProviderInputString(req.Input, "ciphertext")
		if err != nil {
			return nil, err
		}
		body["ciphertext"] = ciphertext
	}

	return e.push(ctx, baseURL, body)
}

// redirectClient re-checks every redirect target unless private networks are
// explicitly allowed, so a public Bark server cannot bounce into a private host.
func (e *barkExecutor) redirectClient(ctx context.Context) *http.Client {
	client := *e.client
	previous := client.CheckRedirect
	client.CheckRedirect = func(request *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return errors.New("stopped after 10 redirects")
		}
		if previous != nil {
			if err := previous(request, via); err != nil {
				return err
			}
		}
		if providers.AllowPrivateNetworkForContext(ctx) {
			return nil
		}

		return providers.CheckPublicProviderTarget(request.URL.Hostname())
	}

	return &client
}

func (e *barkExecutor) push(ctx context.Context, baseURL string, body map[string]any) (any, error) {
	raw, status, err := providers.DoProviderCall(ctx, e.redirectClient(ctx), providers.ProviderCall{
		Method: http.MethodPost,
		URL:    barkURL(baseURL, "/push"),
		Body:   body,
	})
	if err != nil {
		return nil, err
	}

	payload := barkPayload(raw)
	normalized := barkNormalize(payload)
	if status >= 200 && status < 300 {
		if normalized["code"] == barkSuccessCode {
			return normalized, nil
		}
		return nil, providers.ProviderStatusError(http.StatusBadGateway, normalized["message"].(string))
	}

	return nil, barkHTTPError(status, barkErrorMessage(payload))
}

func (e *barkExecutor) serverInfo(ctx context.Context, baseURL string) (any, error) {
	raw, status, err := providers.DoProviderCall(ctx, e.redirectClient(ctx), providers.ProviderCall{
		Method: http.MethodGet,
		URL:    barkURL(baseURL, "/info"),
	})
	if err != nil {
		return nil, err
	}

	payload := barkRawPayload(raw)
	if status < 200 || status >= 300 {
		message := "Bark request failed"
		if record, ok := payload.(map[string]any); ok {
			message = barkErrorMessage(record)
		}
		return nil, barkHTTPError(status, message)
	}

	return map[string]any{"raw": payload}, nil
}

func barkCredentialBaseURL(credentials string) string {
	var credential struct {
		BaseURL string `json:"baseUrl"`
	}
	_ = json.Unmarshal([]byte(credentials), &credential)

	return credential.BaseURL
}

func (e *barkExecutor) resolveCredential(ctx context.Context, apiKey, baseURLInput string) (string, string, error) {
	key := strings.TrimSpace(apiKey)
	if strings.Contains(key, "://") {
		return e.credentialFromPushURL(ctx, key)
	}
	baseURL, err := e.normalizeBaseURL(ctx, baseURLInput)
	if err != nil {
		return "", "", err
	}

	return key, baseURL, nil
}

func (e *barkExecutor) credentialFromPushURL(ctx context.Context, value string) (string, string, error) {
	parsed, err := url.Parse(value)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return "", "", contract.Errorf(contract.ErrInvalidInput, "Bark push URL must be an absolute http(s) URL.")
	}
	if !providers.AllowPrivateNetworkForContext(ctx) {
		if parsed.Scheme != "https" {
			return "", "", contract.Errorf(contract.ErrInvalidInput, "Bark push URL must use https.")
		}
		if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
			return "", "", contract.Errorf(contract.ErrInvalidInput, "Bark push URL must target a public address.")
		}
	}

	segments := []string{}
	for _, segment := range strings.Split(parsed.Path, "/") {
		if segment != "" {
			segments = append(segments, segment)
		}
	}
	index := len(segments) - 1
	if parsed.Hostname() == "api.day.app" {
		index = 0
	}
	if index < 0 || index >= len(segments) {
		return "", "", contract.Errorf(contract.ErrInvalidInput, "Bark push URL must include a device key.")
	}
	basePath := ""
	if index > 0 {
		basePath = "/" + strings.Join(segments[:index], "/")
	}
	baseURL, err := e.normalizeBaseURL(ctx, parsed.Scheme+"://"+parsed.Host+basePath)
	if err != nil {
		return "", "", err
	}

	return segments[index], baseURL, nil
}

func (e *barkExecutor) normalizeBaseURL(ctx context.Context, value string) (string, error) {
	candidate := strings.TrimSpace(value)
	if candidate == "" {
		candidate = barkDefaultBaseURL
	}
	parsed, err := url.Parse(candidate)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return "", contract.Errorf(contract.ErrInvalidInput, "Bark baseUrl must be an absolute http(s) URL.")
	}
	if !providers.AllowPrivateNetworkForContext(ctx) {
		if parsed.Scheme != "https" {
			return "", contract.Errorf(contract.ErrInvalidInput, "Bark baseUrl must use https.")
		}
		if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
			return "", contract.Errorf(contract.ErrInvalidInput, "Bark baseUrl must target a public address.")
		}
	}
	parsed.RawQuery = ""
	parsed.Fragment = ""

	return strings.TrimRight(parsed.String(), "/"), nil
}

func barkURL(baseURL, path string) string {
	return strings.TrimRight(baseURL, "/") + "/" + strings.TrimLeft(path, "/")
}

func barkNotificationPayload(input map[string]any) map[string]any {
	out := map[string]any{}
	for _, name := range []string{
		"title", "subtitle", "body", "level", "volume", "copy", "sound", "icon", "group", "url", "action",
	} {
		if text := barkOptionalString(input[name]); text != "" {
			out[name] = text
		}
	}
	if badge := barkOptionalInt(input["badge"]); badge != nil {
		out["badge"] = *badge
	}
	if input["call"] == true {
		out["call"] = "1"
	}
	if input["autoCopy"] == true {
		out["autoCopy"] = "1"
	}
	if archived, ok := input["isArchive"].(bool); ok {
		if archived {
			out["isArchive"] = "1"
		} else {
			out["isArchive"] = "0"
		}
	}

	return out
}

func barkOptionalString(value any) string {
	text, ok := value.(string)
	if !ok {
		return ""
	}

	return strings.TrimSpace(text)
}

func barkOptionalInt(value any) *int {
	switch number := value.(type) {
	case int:
		return &number
	case float64:
		if number == math.Trunc(number) && !math.IsInf(number, 0) && !math.IsNaN(number) {
			parsed := int(number)
			return &parsed
		}
	}

	return nil
}

func barkStringArray(value any, field string) ([]string, error) {
	items, ok := value.([]any)
	if !ok {
		if value != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an array of strings.", field)
		}
		return nil, nil
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		text, ok := item.(string)
		if !ok || strings.TrimSpace(text) == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an array of non-empty strings.", field)
		}
		out = append(out, strings.TrimSpace(text))
	}

	return out, nil
}

func barkPayload(raw []byte) map[string]any {
	if len(strings.TrimSpace(string(raw))) == 0 {
		return map[string]any{}
	}
	var value any
	if err := json.Unmarshal(raw, &value); err == nil {
		if record, ok := value.(map[string]any); ok {
			return record
		}
	}

	return map[string]any{"message": strings.TrimSpace(string(raw))}
}

func barkNormalize(payload map[string]any) map[string]any {
	code := barkSuccessCode
	if parsed := barkOptionalInt(payload["code"]); parsed != nil {
		code = *parsed
	}
	message, _ := payload["message"].(string)
	if strings.TrimSpace(message) == "" {
		message = "success"
	}
	out := map[string]any{"code": code, "message": message}
	if timestamp := barkOptionalInt(payload["timestamp"]); timestamp != nil {
		out["timestamp"] = *timestamp
	}

	return out
}

func barkErrorMessage(payload map[string]any) string {
	if message, ok := payload["message"].(string); ok && strings.TrimSpace(message) != "" {
		return strings.TrimSpace(message)
	}
	if message, ok := payload["error"].(string); ok && strings.TrimSpace(message) != "" {
		return strings.TrimSpace(message)
	}

	return "Bark request failed"
}

func barkRawPayload(raw []byte) any {
	if len(strings.TrimSpace(string(raw))) == 0 {
		return map[string]any{}
	}
	var value any
	if err := json.Unmarshal(raw, &value); err == nil {
		return value
	}

	return map[string]any{"message": strings.TrimSpace(string(raw))}
}

func barkHTTPError(status int, message string) error {
	if status >= 400 && status < 500 && status != http.StatusTooManyRequests {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}

	return providers.ProviderStatusError(status, message)
}

type barkProxy struct {
	executor *barkExecutor
}

func NewBarkProxy() *barkProxy {
	return &barkProxy{executor: NewBarkExecutor()}
}

// Proxy forwards a caller request to the Bark server, injecting the device key
// into push bodies.
func (p *barkProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	_, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Bark", providers.APIKeyJSONBody("device_key"))
	if err != nil {
		return nil, err
	}
	deviceKey, baseURL, err := p.executor.resolveCredential(ctx, secret, barkCredentialBaseURL(req.Credentials))
	if err != nil {
		return nil, err
	}

	if req.Path == "/push" && len(req.Body) > 0 {
		var record map[string]any
		if err := json.Unmarshal(req.Body, &record); err == nil {
			if _, batched := record["device_keys"]; !batched {
				record["device_key"] = deviceKey
				if body, err := json.Marshal(record); err == nil {
					req.Body = body
					req.ContentType = "application/json"
				}
			}
		}
	}

	forwarded, err := json.Marshal(map[string]string{"baseUrl": baseURL, "apiKey": deviceKey})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Bark Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)
	forward := &providers.HTTPProxyExecutor{
		MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
		Headers: func(string) map[string]string {
			return map[string]string{"accept": "application/json"}
		},
	}

	return forward.Proxy(ctx, req)
}
