package geo

import (
	"context"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const sherpaBaseURL = "https://requirements-api.joinsherpa.com"

type sherpaExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSherpaExecutor() *sherpaExecutor {
	return &sherpaExecutor{client: http.DefaultClient, baseURL: sherpaBaseURL}
}

func (e *sherpaExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var path string
	switch req.ActionID {
	case "sherpa.get_trip_details":
		path = "/v3/trips"
	case "sherpa.get_trip_summary":
		path = "/v3/trips/llm?accept=json"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Sherpa", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	passports, ok := input["passports"].([]any)
	if !ok || len(passports) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "passports must be a non-empty array.")
	}
	nodes, ok := input["travelNodes"].([]any)
	if !ok || len(nodes) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "travelNodes must be a non-empty array.")
	}
	hasOrigin, hasDestination := false, false
	for _, item := range nodes {
		node, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "travelNodes must contain objects.")
		}
		switch providers.ProviderStringValue(node["type"]) {
		case "ORIGIN":
			hasOrigin = true
			if node["departure"] == nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "ORIGIN travel nodes require departure details.")
			}
		case "DESTINATION":
			hasDestination = true
			if node["arrival"] == nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "DESTINATION travel nodes require arrival details.")
			}
		default:
			if node["arrival"] == nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s travel nodes require arrival details.", providers.ProviderStringValue(node["type"]))
			}
		}
	}
	if !hasOrigin {
		return nil, contract.Errorf(contract.ErrInvalidInput, "travelNodes must include an ORIGIN.")
	}
	if !hasDestination {
		return nil, contract.Errorf(contract.ErrInvalidInput, "travelNodes must include a DESTINATION.")
	}
	locale := providers.ProviderOptionalString(input, "locale")
	if locale == "" {
		locale = "en-US"
	}
	currency := providers.ProviderOptionalString(input, "currency")
	if currency == "" {
		currency = "USD"
	}
	body := map[string]any{
		"data": map[string]any{
			"type": "TRIP",
			"attributes": map[string]any{
				"locale":      locale,
				"traveller":   map[string]any{"passports": passports},
				"currency":    currency,
				"travelNodes": nodes,
			},
		},
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodPost,
		URL:    strings.TrimRight(e.baseURL, "/") + path,
		Headers: map[string]string{
			"x-api-key":    auth.HeaderValue,
			"accept":       "application/json",
			"content-type": "application/vnd.api+json",
		},
		Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, _ := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(sherpaStatusError(status, payload), secret)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Sherpa returned an invalid JSON payload."), secret)
	}
	return record, nil
}

func sherpaStatusError(status int, payload any) error {
	message := providers.ProviderErrorMessage(payload)
	if record, ok := payload.(map[string]any); ok {
		if errors, ok := record["errors"].([]any); ok && len(errors) > 0 {
			if first, ok := errors[0].(map[string]any); ok {
				if detail := providers.ProviderStringValue(first["detail"]); detail != "" {
					message = detail
				} else if title := providers.ProviderStringValue(first["title"]); title != "" {
					message = title
				}
			}
		}
	}
	if status == http.StatusBadRequest {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	}
	return providers.ProviderStatusError(status, message)
}
