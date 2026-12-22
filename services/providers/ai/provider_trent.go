package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	trentChatBaseURL   = "https://chat.trent.ai"
	trentChatPath      = "/v1/chat"
	trentRenewalURL    = "https://app.trent.ai/api-keys/renew?client=openclaw"
	trentClientType    = "oomol-connect"
	trentClientVersion = "1.0"
)

// TrentExecutor implements the Trent chat action, assembling JSON or SSE
// responses into one normalized result.
type TrentExecutor struct {
	Client  *http.Client
	BaseURL string
}

func NewTrentExecutor() *TrentExecutor {
	return &TrentExecutor{}
}

func (e *TrentExecutor) baseURL() string {
	if e.BaseURL != "" {
		return e.BaseURL
	}

	return trentChatBaseURL
}

func (e *TrentExecutor) client() *http.Client {
	if e.Client != nil {
		return e.Client
	}

	return http.DefaultClient
}

func (e *TrentExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if req.ActionID != "trent.send_chat" {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "Trent", providers.APIKeyHeader("Authorization", ""))
	if err != nil {
		return nil, err
	}

	message, err := providers.ProviderInputString(req.Input, "message")
	if err != nil {
		return nil, err
	}
	body := map[string]any{"message": message, "stream": true}
	for _, name := range []string{"context", "thread_id"} {
		if value, ok := req.Input[name].(string); ok {
			body[name] = value
		}
	}
	body["client_info"] = trentClientInfo(req.Input["client_info"])

	var headers http.Header
	raw, status, err := providers.DoProviderCall(ctx, e.client(), providers.ProviderCall{
		Method:         http.MethodPost,
		URL:            e.baseURL() + trentChatPath,
		Body:           body,
		Headers:        map[string]string{auth.HeaderName: auth.HeaderValue, "Accept": "text/event-stream, application/json"},
		ResponseHeader: &headers,
	})
	if err != nil {
		return nil, err
	}

	text := string(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, trentErrorMessage(text, status))
	}

	return trentNormalizeResponse(text, headers), nil
}

func trentClientInfo(value any) map[string]any {
	info := map[string]any{
		"client_type":    trentClientType,
		"client_version": trentClientVersion,
	}
	if record, ok := value.(map[string]any); ok {
		for _, name := range []string{"client_type", "client_version"} {
			if text, ok := record[name].(string); ok && text != "" {
				info[name] = text
			}
		}
	}

	return info
}

func trentNormalizeResponse(text string, headers http.Header) map[string]any {
	warning := trentExpirationWarning(headers)
	if strings.Contains(strings.ToLower(headers.Get("Content-Type")), "text/event-stream") || trentLooksLikeSSE(text) {
		return trentNormalizeSSE(text, warning)
	}

	record, _ := trentParseJSON(text).(map[string]any)
	if record != nil {
		content := trentContent(record)
		if content == "" {
			content = text
		}

		return map[string]any{
			"content":            content,
			"thread_id":          trentNullableString(record["thread_id"]),
			"expiration_warning": warning,
			"raw":                []any{record},
		}
	}

	return map[string]any{
		"content":            text,
		"thread_id":          nil,
		"expiration_warning": warning,
		"raw":                []any{},
	}
}

func trentLooksLikeSSE(text string) bool {
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(strings.TrimSuffix(line, "\r"), "data:") {
			return true
		}
	}

	return false
}

func trentNormalizeSSE(text string, warning any) map[string]any {
	var content strings.Builder
	raw := []any{}
	var threadID any
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSuffix(line, "\r")
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(line[5:])
		if data == "" || data == "[DONE]" {
			continue
		}
		parsed := trentParseJSON(data)
		if parsed == nil {
			continue
		}
		raw = append(raw, parsed)

		record, ok := parsed.(map[string]any)
		if !ok {
			continue
		}
		content.WriteString(trentContent(record))
		if next, ok := record["thread_id"].(string); ok && next != "" {
			threadID = next
		}
	}

	return map[string]any{
		"content":            content.String(),
		"thread_id":          threadID,
		"expiration_warning": warning,
		"raw":                raw,
	}
}

func trentContent(record map[string]any) string {
	if direct, ok := record["content"].(string); ok {
		return direct
	}
	if delta, ok := record["delta"].(map[string]any); ok {
		if content, ok := delta["content"].(string); ok {
			return content
		}
	}

	return ""
}

func trentExpirationWarning(headers http.Header) any {
	if guidance := headers.Get("x-trent-api-key-expired-key-guidance"); guidance != "" {
		if !trentTrustedURL(guidance) {
			guidance = trentRenewalURL
		}

		return fmt.Sprintf("Trent API key has expired. Renew at: %s", guidance)
	}

	expiresIn := headers.Get("x-trent-api-key-expires-in")
	if expiresIn == "" {
		return nil
	}
	seconds, err := strconv.Atoi(expiresIn)
	if err != nil || seconds <= 0 || seconds > 7*86400 {
		return nil
	}
	days := seconds / 86400
	if days < 1 {
		days = 1
	}

	return fmt.Sprintf("Trent API key expires in %d day(s). Renew at %s", days, trentRenewalURL)
}

func trentTrustedURL(value string) bool {
	parsed, err := url.Parse(value)
	if err != nil || parsed.Scheme != "https" || parsed.User != nil {
		return false
	}
	host := parsed.Hostname()

	return host == "trent.ai" || strings.HasSuffix(host, ".trent.ai")
}

func trentErrorMessage(text string, status int) string {
	if record, ok := trentParseJSON(text).(map[string]any); ok {
		for _, field := range []string{"message", "error", "detail"} {
			if message, ok := record[field].(string); ok && message != "" {
				return message
			}
		}
	}
	if message := strings.TrimSpace(text); message != "" {
		return message
	}
	if message := strings.TrimSpace(http.StatusText(status)); message != "" {
		return message
	}

	return "Trent request failed"
}

func trentParseJSON(text string) any {
	if strings.TrimSpace(text) == "" {
		return nil
	}

	var value any
	if err := json.Unmarshal([]byte(text), &value); err != nil {
		return nil
	}

	return value
}

func trentNullableString(value any) any {
	if text, ok := value.(string); ok && text != "" {
		return text
	}

	return nil
}
