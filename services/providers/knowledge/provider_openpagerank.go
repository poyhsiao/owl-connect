package knowledge

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const openPageRankBaseURL = "https://openpagerank.com/api/v1.0"

// openPageRankExecutor implements the OpenPageRank domain lookup action.
type openPageRankExecutor struct {
	client  *http.Client
	baseURL string
}

func NewOpenPageRankExecutor() *openPageRankExecutor {
	return &openPageRankExecutor{client: http.DefaultClient, baseURL: openPageRankBaseURL}
}

func (e *openPageRankExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if req.ActionID != "openpagerank.get_page_rank" {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "OpenPageRank", providers.APIKeyHeader("API-OPR", ""))
	if err != nil {
		return nil, err
	}
	domains, err := openPageRankDomains(req.Input["domains"])
	if err != nil {
		return nil, err
	}

	query := url.Values{}
	for index, domain := range domains {
		query.Set(fmt.Sprintf("domains[%d]", index), domain)
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     e.baseURL + "/getPageRank?" + query.Encode(),
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, auth.HeaderValue)
	}

	payload, err := openPageRankPayload(raw)
	if err != nil {
		return nil, err
	}
	payloadError := openPageRankPayloadError(payload)
	if status < 200 || status >= 300 || payloadError != "" {
		message := payloadError
		if message == "" {
			message = openPageRankErrorMessage(payload)
		}
		if message == "" {
			message = "OpenPageRank request failed"
		}

		return nil, openPageRankStatusError(status, providers.ProviderRedactKey(message, auth.HeaderValue))
	}

	return openPageRankNormalize(payload)
}

func openPageRankDomains(value any) ([]string, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "domains must be an array.")
	}
	domains := make([]string, 0, len(items))
	for _, item := range items {
		text, ok := item.(string)
		if !ok || strings.TrimSpace(text) == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "domains must contain non-empty strings.")
		}
		domains = append(domains, strings.TrimSpace(text))
	}

	return domains, nil
}

func openPageRankPayload(raw []byte) (any, error) {
	if strings.TrimSpace(string(raw)) == "" {
		return nil, nil
	}
	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "OpenPageRank returned invalid JSON.")
	}

	return payload, nil
}

func openPageRankPayloadError(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok || record["status"] != false {
		return ""
	}
	if message, ok := record["error"].(string); ok && strings.TrimSpace(message) != "" {
		return strings.TrimSpace(message)
	}
	if message, ok := record["message"].(string); ok && strings.TrimSpace(message) != "" {
		return strings.TrimSpace(message)
	}

	return "OpenPageRank request failed"
}

func openPageRankStatusError(status int, message string) error {
	lower := strings.ToLower(message)
	if status == http.StatusTooManyRequests || strings.Contains(lower, "rate limit") {
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden ||
		strings.Contains(lower, "invalid api key") || strings.Contains(lower, "api key") {
		return providers.ProviderStatusError(http.StatusUnauthorized, message)
	}
	if status >= 400 && status < 500 {
		return providers.ProviderStatusError(http.StatusBadRequest, message)
	}

	return providers.ProviderStatusError(http.StatusBadGateway, message)
}

func openPageRankErrorMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, name := range []string{"error", "message"} {
		if message, ok := record[name].(string); ok && strings.TrimSpace(message) != "" {
			return strings.TrimSpace(message)
		}
	}

	return ""
}

func openPageRankNormalize(payload any) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "OpenPageRank returned empty or non-object payload.")
	}
	response, ok := record["response"].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "OpenPageRank response missing response array.")
	}
	statusCode, err := openPageRankRequiredInteger(record["status_code"], "status_code")
	if err != nil {
		return nil, err
	}
	results := make([]any, 0, len(response))
	for _, item := range response {
		result, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "OpenPageRank response missing object field: response item.")
		}
		normalized, err := openPageRankNormalizeResult(result)
		if err != nil {
			return nil, err
		}
		results = append(results, normalized)
	}

	return map[string]any{"statusCode": statusCode, "results": results}, nil
}

func openPageRankNormalizeResult(record map[string]any) (map[string]any, error) {
	domain, err := openPageRankRequiredString(record["domain"], "domain")
	if err != nil {
		return nil, err
	}
	statusCode, err := openPageRankRequiredInteger(record["status_code"], "status_code")
	if err != nil {
		return nil, err
	}
	pageRankInteger, err := openPageRankRequiredInteger(record["page_rank_integer"], "page_rank_integer")
	if err != nil {
		return nil, err
	}
	pageRankDecimal, err := openPageRankRequiredNumber(record["page_rank_decimal"], "page_rank_decimal")
	if err != nil {
		return nil, err
	}
	var rank any
	rankValue, hasRank := record["rank"]
	if !hasRank {
		return nil, contract.Errorf(contract.ErrProviderRequest, "OpenPageRank response missing string field: rank.")
	}
	if rankValue != nil {
		value, err := openPageRankRequiredString(rankValue, "rank")
		if err != nil {
			return nil, err
		}
		rank = value
	}
	errorMessage := ""
	if message, ok := record["error"].(string); ok && strings.TrimSpace(message) != "" {
		errorMessage = strings.TrimSpace(message)
	}

	return map[string]any{
		"domain":          domain,
		"statusCode":      statusCode,
		"error":           errorMessage,
		"pageRankInteger": pageRankInteger,
		"pageRankDecimal": pageRankDecimal,
		"rank":            rank,
	}, nil
}

func openPageRankRequiredString(value any, field string) (string, error) {
	text, ok := value.(string)
	if !ok || text == "" {
		return "", contract.Errorf(contract.ErrProviderRequest, "OpenPageRank response missing string field: %s.", field)
	}

	return text, nil
}

func openPageRankRequiredNumber(value any, field string) (float64, error) {
	number, ok := value.(float64)
	if !ok || math.IsNaN(number) || math.IsInf(number, 0) {
		return 0, contract.Errorf(contract.ErrProviderRequest, "OpenPageRank response missing numeric field: %s.", field)
	}

	return number, nil
}

func openPageRankRequiredInteger(value any, field string) (int, error) {
	number, err := openPageRankRequiredNumber(value, field)
	if err != nil {
		return 0, err
	}
	if number != math.Trunc(number) {
		return 0, contract.Errorf(contract.ErrProviderRequest, "OpenPageRank response missing integer field: %s.", field)
	}

	return int(number), nil
}
