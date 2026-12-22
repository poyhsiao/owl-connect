package marketing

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

const (
	fairingBaseURL       = "https://app.fairing.co/api"
	fairingResponsesPath = "/responses"
)

// FairingExecutor implements the Fairing survey-response listing action.
type FairingExecutor struct {
	Client  *http.Client
	BaseURL string
}

func NewFairingExecutor() *FairingExecutor {
	return &FairingExecutor{}
}

func (e *FairingExecutor) baseURL() string {
	if e.BaseURL != "" {
		return e.BaseURL
	}

	return fairingBaseURL
}

func (e *FairingExecutor) client() *http.Client {
	if e.Client != nil {
		return e.Client
	}

	return http.DefaultClient
}

func (e *FairingExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if req.ActionID != "fairing.list_responses" {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "Fairing", providers.APIKeyHeader("Authorization", ""))
	if err != nil {
		return nil, err
	}

	query := url.Values{}
	for _, name := range []string{
		"starting_after",
		"ending_before",
		"inserted_at_min",
		"inserted_at_max",
		"updated_at_min",
		"updated_at_max",
		"sort",
	} {
		if value := strings.TrimSpace(providers.ProviderOptionalString(req.Input, name)); value != "" {
			query.Set(name, value)
		}
	}
	for _, name := range []string{"limit", "question_id"} {
		value, ok, err := providers.ProviderOptionalInt(req.Input, name)
		if err != nil {
			return nil, err
		}
		if ok {
			query.Set(name, strconv.Itoa(value))
		}
	}
	if query.Has("starting_after") && query.Has("ending_before") {
		return nil, contract.Errorf(contract.ErrInvalidInput, "starting_after and ending_before are mutually exclusive.")
	}

	endpoint := e.baseURL() + fairingResponsesPath
	if encoded := query.Encode(); encoded != "" {
		endpoint += "?" + encoded
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client(), providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     endpoint,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, err
	}

	payload := fairingPayload(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, fairingErrorMessage(payload, status))
	}

	return fairingNormalizeResponses(payload)
}

// fairingPayload keeps a non-JSON upstream body as text so error messages are
// not lost, matching the reference executor.
func fairingPayload(raw []byte) any {
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return nil
	}

	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return text
	}

	return payload
}

func fairingErrorMessage(payload any, status int) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	if record, ok := payload.(map[string]any); ok {
		for _, field := range []string{"message", "error"} {
			if text, ok := record[field].(string); ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
		}
	}
	if message := strings.TrimSpace(http.StatusText(status)); message != "" {
		return message
	}

	return "Fairing request failed"
}

func fairingNormalizeResponses(payload any) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "invalid fairing responses payload")
	}
	data, ok := record["data"].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "invalid fairing responses payload")
	}

	responses := make([]any, 0, len(data))
	for _, item := range data {
		response, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "invalid fairing response item")
		}
		responses = append(responses, response)
	}

	return map[string]any{
		"responses": responses,
		"next":      fairingNullableString(record["next"]),
		"prev":      fairingNullableString(record["prev"]),
	}, nil
}

func fairingNullableString(value any) any {
	if text, ok := value.(string); ok && text != "" {
		return text
	}

	return nil
}
