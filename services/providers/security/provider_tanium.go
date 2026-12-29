package security

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

type taniumExecutor struct {
	client     *http.Client
	gatewayURL string
}

func NewTaniumExecutor() *taniumExecutor {
	return &taniumExecutor{client: http.DefaultClient}
}

func (e *taniumExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if req.ActionID != "tanium.execute_graphql" {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	var credential struct {
		APIKey     string `json:"apiKey"`
		GatewayURL string `json:"gatewayUrl"`
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil ||
		strings.TrimSpace(credential.APIKey) == "" || strings.TrimSpace(credential.GatewayURL) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Tanium Connection credential must be JSON with an apiKey and gatewayUrl.")
	}
	secret := strings.TrimSpace(credential.APIKey)
	gatewayURL := strings.TrimSpace(credential.GatewayURL)
	if e.gatewayURL != "" {
		gatewayURL = e.gatewayURL
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	query, err := providers.ProviderInputString(input, "query")
	if err != nil {
		return nil, err
	}
	body := map[string]any{"query": query}
	if value := providers.ProviderOptionalString(input, "operationName"); value != "" {
		body["operationName"] = value
	}
	if value, ok := input["variables"].(map[string]any); ok {
		body["variables"] = value
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodPost,
		URL:    gatewayURL,
		Headers: map[string]string{
			"accept": "application/json", "content-type": "application/json", "session": secret,
		},
		Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONObject(raw, "Tanium Gateway")
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(taniumStatusError(status, payload), secret)
	}
	out := map[string]any{}
	if value, ok := payload["data"]; ok {
		if _, ok := value.(map[string]any); !ok && value != nil {
			return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Tanium Gateway data must be an object."), secret)
		}
		out["data"] = value
	}
	if errors, ok := payload["errors"].([]any); ok && len(errors) > 0 {
		out["errors"] = errors
		for _, item := range errors {
			if record, ok := item.(map[string]any); ok {
				if message, ok := record["message"].(string); ok && message != "" {
					out["message"] = providers.ProviderRedactKey(message, secret)
					break
				}
			}
		}
	}
	if extensions, ok := payload["extensions"].(map[string]any); ok {
		out["extensions"] = extensions
	}
	if _, hasData := out["data"]; !hasData {
		if _, hasErrors := out["errors"]; !hasErrors {
			return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Tanium Gateway response did not include data or errors."), secret)
		}
	}
	return out, nil
}

func taniumStatusError(status int, payload map[string]any) error {
	message := providers.ProviderRESTPayloadMessage(payload)
	if message == "" {
		message = "Tanium Gateway request failed with HTTP " + http.StatusText(status)
	}
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
	}
	if status >= 400 && status < 500 {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}
