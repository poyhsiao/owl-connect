package ai

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const consensusBaseURL = "https://api.consensus.app"

// consensusExecutor implements the Consensus paper search action.
type consensusExecutor struct {
	client  *http.Client
	baseURL string
}

func NewConsensusExecutor() *consensusExecutor {
	return &consensusExecutor{client: http.DefaultClient, baseURL: consensusBaseURL}
}

func (e *consensusExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if req.ActionID != "consensus.search_papers" {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "Consensus", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}
	if err := consensusValidateInput(req.Input); err != nil {
		return nil, err
	}

	query := url.Values{}
	for _, name := range consensusInputNames(req.Input) {
		value := req.Input[name]
		if value == nil {
			continue
		}
		query.Set(name, consensusQueryValue(value))
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     e.baseURL + "/v1/search?" + query.Encode(),
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, auth.HeaderValue)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(consensusErrorMessage(raw, status), auth.HeaderValue))
	}

	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Consensus returned invalid JSON.")
	}

	return consensusNormalizeSearch(payload)
}

func consensusInputNames(input map[string]any) []string {
	names := make([]string, 0, len(input))
	for name := range input {
		names = append(names, name)
	}
	sort.Strings(names)

	return names
}

func consensusQueryValue(value any) string {
	if items, ok := value.([]any); ok {
		parts := make([]string, 0, len(items))
		for _, item := range items {
			parts = append(parts, fmt.Sprint(item))
		}

		return strings.Join(parts, ",")
	}

	return fmt.Sprint(value)
}

func consensusValidateInput(input map[string]any) error {
	for _, pair := range [][2]string{
		{"year_min", "year_max"},
		{"duration_min", "duration_max"},
		{"sjr_min", "sjr_max"},
	} {
		minimum, hasMinimum, err := providers.ProviderOptionalInt(input, pair[0])
		if err != nil {
			return err
		}
		maximum, hasMaximum, err := providers.ProviderOptionalInt(input, pair[1])
		if err != nil {
			return err
		}
		if hasMinimum && hasMaximum && minimum > maximum {
			return contract.Errorf(contract.ErrInvalidInput, "%s must be less than or equal to %s.", pair[0], pair[1])
		}
	}
	for _, pair := range [][2]string{
		{"month_min", "year_min"},
		{"month_max", "year_max"},
	} {
		if input[pair[0]] != nil && input[pair[1]] == nil {
			return contract.Errorf(contract.ErrInvalidInput, "%s requires %s.", pair[0], pair[1])
		}
	}

	return nil
}

func consensusNormalizeSearch(payload any) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Consensus search response did not include valid results and pagination.")
	}
	results, ok := record["results"].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Consensus search response did not include valid results and pagination.")
	}
	page, ok := consensusInteger(record["page"])
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Consensus search response did not include valid results and pagination.")
	}
	pageSize, ok := consensusInteger(record["page_size"])
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Consensus search response did not include valid results and pagination.")
	}
	isEnd, ok := record["is_end"].(bool)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Consensus search response did not include valid results and pagination.")
	}
	var nextPage any
	if record["next_page"] != nil {
		value, ok := consensusInteger(record["next_page"])
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Consensus search response included invalid next_page.")
		}
		nextPage = value
	}

	return map[string]any{
		"results":   results,
		"page":      page,
		"page_size": pageSize,
		"is_end":    isEnd,
		"next_page": nextPage,
	}, nil
}

func consensusInteger(value any) (int, bool) {
	switch number := value.(type) {
	case float64:
		if math.IsNaN(number) || math.IsInf(number, 0) || number != math.Trunc(number) {
			return 0, false
		}

		return int(number), true
	case int:
		return number, true
	default:
		return 0, false
	}
}

func consensusErrorMessage(raw []byte, status int) string {
	payload, err := providers.ProviderJSONValue(raw)
	if err == nil {
		if record, ok := payload.(map[string]any); ok {
			if detail, ok := record["detail"].(string); ok && strings.TrimSpace(detail) != "" {
				return strings.TrimSpace(detail)
			}
		}
	}

	return fmt.Sprintf("Consensus request failed with status %d", status)
}
