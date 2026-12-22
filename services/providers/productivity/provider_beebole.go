package productivity

import (
	"context"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const beeboleBaseURL = "https://app.beebole.com"

// beeboleExecutor implements the Beebole GraphQL action.
type beeboleExecutor struct {
	client  *http.Client
	baseURL string
}

func NewBeeboleExecutor() *beeboleExecutor {
	return &beeboleExecutor{client: http.DefaultClient, baseURL: beeboleBaseURL}
}

func (e *beeboleExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if req.ActionID != "beebole.execute_graphql" {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "Beebole", providers.APIKeyHeader("apikey", ""))
	if err != nil {
		return nil, err
	}
	query, err := providers.ProviderInputString(req.Input, "query")
	if err != nil {
		return nil, err
	}

	body := map[string]any{"query": query}
	if variables, ok := req.Input["variables"]; ok && variables != nil {
		object, ok := variables.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "variables must be an object.")
		}
		body["variables"] = object
	}
	if operationName, ok, err := beeboleOptionalInputString(req.Input, "operationName"); err != nil {
		return nil, err
	} else if ok {
		body["operationName"] = operationName
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     e.baseURL + "/graphql",
		Body:    body,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, auth.HeaderValue)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(beeboleErrorMessage(raw), auth.HeaderValue))
	}

	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Beebole GraphQL returned invalid JSON.")
	}

	return beeboleNormalizePayload(payload)
}

func beeboleOptionalInputString(input map[string]any, name string) (string, bool, error) {
	value, exists := input[name]
	if !exists || value == nil {
		return "", false, nil
	}
	text, ok := value.(string)
	if !ok || strings.TrimSpace(text) == "" {
		return "", false, contract.Errorf(contract.ErrInvalidInput, "%s must be a non-empty string.", name)
	}

	return strings.TrimSpace(text), true, nil
}

func beeboleNormalizePayload(payload any) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Beebole GraphQL returned an invalid payload.")
	}

	normalized := make(map[string]any, 3)
	if data, ok := record["data"]; ok {
		normalized["data"] = data
	}
	if errorsValue, ok := record["errors"]; ok {
		entries, ok := errorsValue.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Beebole GraphQL errors must be an array.")
		}
		for _, item := range entries {
			entry, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Beebole GraphQL error entries must be objects.")
			}
			if err := beeboleValidateErrorEntry(entry); err != nil {
				return nil, err
			}
		}
		normalized["errors"] = entries
	}
	if extensions, ok := record["extensions"]; ok {
		if _, ok := extensions.(map[string]any); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Beebole GraphQL extensions must be an object.")
		}
		normalized["extensions"] = extensions
	}

	return normalized, nil
}

func beeboleValidateErrorEntry(entry map[string]any) error {
	if message, ok := entry["message"]; ok && message != nil {
		if _, ok := message.(string); !ok {
			return contract.Errorf(contract.ErrProviderRequest, "Beebole GraphQL error message must be a string.")
		}
	}
	if locations, ok := entry["locations"]; ok && locations != nil {
		items, ok := locations.([]any)
		if !ok {
			return contract.Errorf(contract.ErrProviderRequest, "Beebole GraphQL error locations must be an array.")
		}
		for _, item := range items {
			location, ok := item.(map[string]any)
			if !ok {
				return contract.Errorf(contract.ErrProviderRequest, "Beebole GraphQL error locations must contain objects.")
			}
			for _, field := range []string{"line", "column"} {
				if value, ok := location[field]; ok && value != nil {
					number, ok := value.(float64)
					if !ok || number != float64(int(number)) {
						return contract.Errorf(contract.ErrProviderRequest, "Beebole GraphQL error location %s must be an integer.", field)
					}
				}
			}
		}
	}
	if path, ok := entry["path"]; ok && path != nil {
		if _, ok := path.([]any); !ok {
			return contract.Errorf(contract.ErrProviderRequest, "Beebole GraphQL error path must be an array.")
		}
	}
	if extensions, ok := entry["extensions"]; ok && extensions != nil {
		if _, ok := extensions.(map[string]any); !ok {
			return contract.Errorf(contract.ErrProviderRequest, "Beebole GraphQL error extensions must be an object.")
		}
	}

	return nil
}

func beeboleErrorMessage(raw []byte) string {
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		if text := strings.TrimSpace(string(raw)); text != "" {
			return text
		}

		return ""
	}
	if text, ok := payload.(string); ok {
		return strings.TrimSpace(text)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	if message, ok := record["message"].(string); ok && strings.TrimSpace(message) != "" {
		return strings.TrimSpace(message)
	}
	if entries, ok := record["errors"].([]any); ok && len(entries) > 0 {
		if entry, ok := entries[0].(map[string]any); ok {
			if message, ok := entry["message"].(string); ok {
				return strings.TrimSpace(message)
			}
		}
	}

	return ""
}
