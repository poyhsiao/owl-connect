package knowledge

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const nationalizeBaseURL = "https://api.nationalize.io"

type nationalizeExecutor struct {
	client  *http.Client
	baseURL string
}

func NewNationalizeExecutor() *nationalizeExecutor {
	return &nationalizeExecutor{client: http.DefaultClient, baseURL: nationalizeBaseURL}
}

func (e *nationalizeExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "nationalize.predict_nationality":
		return e.predict(ctx, req, false)
	case "nationalize.predict_nationality_batch":
		return e.predict(ctx, req, true)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *nationalizeExecutor) predict(ctx context.Context, req contract.ExecuteRequest, batch bool) (any, error) {
	auth, err := providers.ResolveAPIKey(req.Credentials, "Nationalize", providers.APIKeyQuery("apikey"))
	if err != nil {
		return nil, err
	}

	query := url.Values{}
	query.Set(auth.QueryName, auth.QueryValue)
	var names []string
	if batch {
		names, err = nationalizeInputNames(req.Input)
		if err != nil {
			return nil, err
		}
		for _, name := range names {
			query.Add("name[]", name)
		}
	} else {
		name, err := providers.ProviderInputString(req.Input, "name")
		if err != nil {
			return nil, err
		}
		query.Set("name", name)
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet,
		URL:    e.baseURL + "/?" + query.Encode(),
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, auth.QueryValue)
	}

	payload, err := nationalizePayload(raw, status, auth.QueryValue)
	if err != nil {
		return nil, err
	}
	if !batch {
		return payload, nil
	}

	items, ok := payload.([]any)
	if !ok || len(items) != len(names) {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Nationalize returned an incomplete prediction batch.")
	}
	predictions := make([]any, 0, len(items))
	for _, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Nationalize returned an invalid prediction.")
		}
		predictions = append(predictions, record)
	}

	return map[string]any{"predictions": predictions}, nil
}

func nationalizeInputNames(input map[string]any) ([]string, error) {
	values, ok := input["names"].([]any)
	if !ok || len(values) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "names must be a non-empty array.")
	}
	names := make([]string, 0, len(values))
	for _, value := range values {
		name, ok := value.(string)
		if !ok || strings.TrimSpace(name) == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "names must contain non-empty strings.")
		}
		names = append(names, name)
	}

	return names, nil
}

// nationalizePayload decodes the response and maps the provider's error field,
// keeping its own message over the HTTP status text.
func nationalizePayload(raw []byte, status int, apiKey string) (any, error) {
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		if status >= 200 && status < 300 {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Nationalize returned a non-JSON response (HTTP %d).", status)
		}
		return nil, providers.ProviderStatusError(status, "Nationalize request failed with HTTP "+http.StatusText(status)+".")
	}

	message := ""
	if object, ok := payload.(map[string]any); ok {
		if value, ok := object["error"].(string); ok {
			message = strings.TrimSpace(value)
		}
	}
	if status >= 200 && status < 300 && message == "" {
		return payload, nil
	}
	if message == "" {
		message = "request failed with HTTP " + http.StatusText(status)
	}
	effectiveStatus := status
	if effectiveStatus >= 200 && effectiveStatus < 300 {
		effectiveStatus = http.StatusBadGateway
	}
	if status == http.StatusUnauthorized && message == "Invalid API key" {
		return nil, providers.ProviderStatusError(effectiveStatus, providers.ProviderRedactKey("Nationalize: Invalid API key", apiKey))
	}

	return nil, providers.ProviderStatusError(effectiveStatus, providers.ProviderRedactKey("Nationalize: "+message, apiKey))
}
