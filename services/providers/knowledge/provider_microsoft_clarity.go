package knowledge

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	microsoftClarityBaseURL    = "https://www.clarity.ms"
	microsoftClarityExportPath = "/export-data/api/v1/project-live-insights"
)

var microsoftClarityDimensions = map[string]bool{
	"Browser":        true,
	"Device":         true,
	"Country/Region": true,
	"OS":             true,
	"Source":         true,
	"Medium":         true,
	"Campaign":       true,
	"Channel":        true,
	"URL":            true,
}

// MicrosoftClarityExecutor implements the live insights export action.
type MicrosoftClarityExecutor struct {
	Client  *http.Client
	BaseURL string
}

func NewMicrosoftClarityExecutor() *MicrosoftClarityExecutor {
	return &MicrosoftClarityExecutor{}
}

func (e *MicrosoftClarityExecutor) baseURL() string {
	if e.BaseURL != "" {
		return e.BaseURL
	}

	return microsoftClarityBaseURL
}

func (e *MicrosoftClarityExecutor) client() *http.Client {
	if e.Client != nil {
		return e.Client
	}

	return http.DefaultClient
}

func (e *MicrosoftClarityExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if req.ActionID != "microsoft_clarity.export_live_insights" {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "Microsoft Clarity", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	query, err := microsoftClarityQuery(req.Input)
	if err != nil {
		return nil, err
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client(), providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     e.baseURL() + microsoftClarityExportPath + "?" + query.Encode(),
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, err
	}

	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, microsoftClarityStatusError(status, microsoftClarityErrorMessage(payload))
	}
	if parseErr != nil {
		return nil, parseErr
	}

	insights, ok := payload.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "microsoft_clarity response must be an array of insight groups.")
	}
	normalized := make([]any, 0, len(insights))
	for _, item := range insights {
		group, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "microsoft_clarity insights must contain objects.")
		}
		normalized = append(normalized, group)
	}

	return map[string]any{"insights": normalized}, nil
}

func microsoftClarityQuery(input map[string]any) (url.Values, error) {
	days, present, err := providers.ProviderOptionalInt(input, "numOfDays")
	if err != nil {
		return nil, err
	}
	if !present || days < 1 || days > 3 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "numOfDays must be 1, 2, or 3.")
	}

	values := url.Values{"numOfDays": {strconv.Itoa(days)}}
	dimensions := []string{
		strings.TrimSpace(providers.ProviderOptionalString(input, "dimension1")),
		strings.TrimSpace(providers.ProviderOptionalString(input, "dimension2")),
		strings.TrimSpace(providers.ProviderOptionalString(input, "dimension3")),
	}
	if dimensions[1] != "" && dimensions[0] == "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "dimension2 requires dimension1.")
	}
	if dimensions[2] != "" && dimensions[1] == "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "dimension3 requires dimension2.")
	}
	seen := map[string]bool{}
	for index, value := range dimensions {
		if value == "" {
			continue
		}
		name := "dimension" + strconv.Itoa(index+1)
		if seen[value] {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s duplicates another dimension.", name)
		}
		if !microsoftClarityDimensions[value] {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s is not a supported dimension.", name)
		}
		seen[value] = true
		values.Set(name, value)
	}

	return values, nil
}

func microsoftClarityStatusError(status int, message string) error {
	if strings.TrimSpace(message) == "" {
		message = "Microsoft Clarity request failed"
	}

	return providers.ProviderStatusError(status, message)
}

func microsoftClarityErrorMessage(payload any) string {
	if text, ok := payload.(string); ok {
		return strings.TrimSpace(text)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, field := range []string{"message", "error", "detail"} {
		if text, ok := record[field].(string); ok && strings.TrimSpace(text) != "" {
			return text
		}
	}

	return ""
}
