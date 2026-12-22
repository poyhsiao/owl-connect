package ai

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const wejamAIBaseURL = "https://api.wejam.ai"

var wejamAIExportResources = map[string]bool{
	"users": true, "teams": true, "missions": true, "tracks": true, "sprints": true,
	"track-assignments": true, "mission-assignments": true, "sessions": true,
	"real-call-sessions": true, "scorecards": true,
}

// wejamAIExecutor implements the Jam data export action.
type wejamAIExecutor struct {
	client  *http.Client
	baseURL string
}

func NewWejamAIExecutor() *wejamAIExecutor {
	return &wejamAIExecutor{client: http.DefaultClient, baseURL: wejamAIBaseURL}
}

func (e *wejamAIExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if req.ActionID != "wejam_ai.export_data" {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "Jam", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}
	resource, ok := req.Input["resource"].(string)
	if !ok || !wejamAIExportResources[resource] {
		return nil, contract.Errorf(contract.ErrInvalidInput, "resource must be a supported Jam data-export resource.")
	}
	query := url.Values{}
	for _, name := range []string{"page", "limit"} {
		value, ok, err := providers.ProviderOptionalInt(req.Input, name)
		if err != nil {
			return nil, err
		}
		if ok {
			query.Set(name, strconv.Itoa(value))
		}
	}
	endpoint := e.baseURL + "/api/v1/data-exports/" + resource
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     endpoint,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, auth.HeaderValue)
	}

	payload := wejamAIPayload(raw, status)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(wejamAIErrorMessage(payload, status), auth.HeaderValue))
	}

	return wejamAINormalize(resource, payload)
}

func wejamAIPayload(raw []byte, status int) any {
	if strings.TrimSpace(string(raw)) == "" {
		return nil
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		if status < 200 || status >= 300 {
			return string(raw)
		}

		return wejamAIInvalidJSON{}
	}

	return payload
}

// wejamAIInvalidJSON marks a malformed success body so normalization reports
// it as an invalid Jam JSON response.
type wejamAIInvalidJSON struct{}

func wejamAIErrorMessage(payload any, status int) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	if record, ok := payload.(map[string]any); ok {
		if messages, ok := record["message"].([]any); ok {
			parts := make([]string, 0, len(messages))
			for _, item := range messages {
				if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
					parts = append(parts, strings.TrimSpace(text))
				}
			}
			if len(parts) > 0 {
				return strings.Join(parts, "; ")
			}
		}
		for _, name := range []string{"error", "message", "detail"} {
			if text, ok := record[name].(string); ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
		}
	}

	return fmt.Sprintf("Jam request failed with status %d", status)
}

func wejamAINormalize(resource string, payload any) (map[string]any, error) {
	if _, ok := payload.(wejamAIInvalidJSON); ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "invalid Jam JSON response.")
	}
	body, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Jam data-export response is invalid.")
	}
	meta, ok := body["meta"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Jam data-export response meta is invalid.")
	}
	rawData, ok := body["data"].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Jam data-export response data is invalid.")
	}
	data := make([]any, 0, len(rawData))
	for _, item := range rawData {
		record, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Jam data-export response data is invalid.")
		}
		data = append(data, record)
	}

	normalizedMeta := map[string]any{}
	for _, name := range []string{"total", "page", "limit"} {
		number, ok := meta[name].(float64)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Jam meta.%s must be a number.", name)
		}
		normalizedMeta[name] = number
	}
	hasNext, ok := meta["hasNext"].(bool)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Jam meta.hasNext must be a boolean.")
	}
	normalizedMeta["hasNext"] = hasNext

	return map[string]any{"resource": resource, "data": data, "meta": normalizedMeta}, nil
}
