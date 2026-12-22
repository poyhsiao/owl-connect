package services

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"app/services/contract"
)

const (
	meituanTravelEndpoint = "https://mcp-open-cater.meituan.com/v1/api/voyage/openapi/query"
	meituanTravelChannel  = "meituan-developer"
	meituanDefaultCity    = "北京"
)

var meituanAuthErrorPhrases = []string{
	"鉴权失败",
	"无效的访问令牌",
	"access token",
	"authorization failed",
	"unauthorized",
	"token无效",
	"访问令牌已过期",
}

// MeituanExecutor implements the Meituan Travel natural-language query action.
type MeituanExecutor struct {
	Client  *http.Client
	BaseURL string
}

func newMeituanExecutor() *MeituanExecutor {
	return &MeituanExecutor{}
}

func (e *MeituanExecutor) endpoint() string {
	if e.BaseURL != "" {
		return e.BaseURL
	}

	return meituanTravelEndpoint
}

func (e *MeituanExecutor) client() *http.Client {
	if e.Client != nil {
		return e.Client
	}

	return http.DefaultClient
}

func (e *MeituanExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if req.ActionID != "meituan.query_travel" {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := resolveAPIKey(req.Credentials, "Meituan", apiKeyHeader("Authorization", ""))
	if err != nil {
		return nil, err
	}

	query, err := providerInputString(req.Input, "query")
	if err != nil {
		return nil, err
	}
	city := meituanDefaultCity
	if value := strings.TrimSpace(providerOptionalString(req.Input, "city")); value != "" {
		city = value
	}
	originQuery := query
	if value := strings.TrimSpace(providerOptionalString(req.Input, "originQuery")); value != "" {
		originQuery = value
	}

	raw, status, err := doProviderCall(ctx, e.client(), providerCall{
		Method: http.MethodPost,
		URL:    e.endpoint(),
		Body: map[string]any{
			"city":        city,
			"query":       query,
			"originQuery": originQuery,
			"channel":     meituanTravelChannel,
		},
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, err
	}

	payload, parseErr := providerJSONValue(raw)
	if parseErr != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Meituan Travel returned invalid JSON")
	}
	if status < 200 || status >= 300 {
		return nil, meituanStatusError(status, payload)
	}

	return meituanTravelResult(payload)
}

func meituanTravelResult(payload any) (map[string]any, error) {
	record, _ := payload.(map[string]any)
	code, ok := record["code"].(float64)
	if !ok || code != 0 {
		if !ok {
			return nil, meituanStatusError(-1, payload)
		}

		return nil, meituanStatusError(int(code), payload)
	}

	content, _ := record["data"].(string)
	content = strings.TrimSpace(content)
	if content == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Meituan Travel response did not include content")
	}
	if meituanAuthError(content) {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s", content)
	}

	return map[string]any{"content": content}, nil
}

func meituanStatusError(kind int, payload any) error {
	message := meituanErrorMessage(payload)
	if message == "" {
		if kind < 0 {
			message = "Meituan Travel request failed"
		} else {
			message = fmt.Sprintf("Meituan Travel request failed with code %d", kind)
		}
	}

	switch {
	case kind == http.StatusTooManyRequests || kind == 509 || kind == 50200:
		return providerStatusError(http.StatusTooManyRequests, message)
	case kind == http.StatusForbidden || kind == 4:
		return providerStatusError(http.StatusBadGateway, message)
	case kind == http.StatusUnauthorized || meituanAuthError(meituanErrorMessage(payload)):
		return providerStatusError(http.StatusUnauthorized, message)
	default:
		return providerStatusError(http.StatusBadGateway, message)
	}
}

func meituanErrorMessage(payload any) string {
	if text, ok := payload.(string); ok {
		return strings.TrimSpace(text)
	}
	record, _ := payload.(map[string]any)
	for _, field := range []string{"msg", "data"} {
		if text, ok := record[field].(string); ok && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text)
		}
	}

	return ""
}

func meituanAuthError(message string) bool {
	normalized := strings.ToLower(message)
	for _, phrase := range meituanAuthErrorPhrases {
		if strings.Contains(normalized, strings.ToLower(phrase)) {
			return true
		}
	}

	return false
}
