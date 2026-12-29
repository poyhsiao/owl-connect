package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const keenIoDefaultBaseURL = "https://api.keen.io/3.0"

// KeenIoExecutor implements the Keen IO event and query API actions.
type KeenIoExecutor struct {
	Client  *http.Client
	BaseURL string
}

func NewKeenIoExecutor() *KeenIoExecutor {
	return &KeenIoExecutor{Client: http.DefaultClient, BaseURL: keenIoDefaultBaseURL}
}

func (e *KeenIoExecutor) baseURL() string {
	if strings.TrimSpace(e.BaseURL) == "" {
		return keenIoDefaultBaseURL
	}
	return strings.TrimRight(e.BaseURL, "/")
}

func (e *KeenIoExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var credential struct {
		APIKey    string `json:"apiKey"`
		ProjectID string `json:"projectId"`
	}
	if strings.TrimSpace(req.Credentials) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Keen IO Connection has no api_key credential.")
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Keen IO Connection credential must be JSON with an apiKey and projectId.")
	}
	apiKey := strings.TrimSpace(credential.APIKey)
	projectID := strings.TrimSpace(credential.ProjectID)
	if apiKey == "" || projectID == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Keen IO Connection credential needs an apiKey and projectId.")
	}
	action := strings.TrimPrefix(req.ActionID, "keen_io.")
	if action != "add_event" && action != "query_count" && action != "query_sum" {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	collection, err := providers.ProviderInputString(req.Input, "eventCollection")
	if err != nil {
		return nil, err
	}
	var path string
	var body map[string]any
	switch action {
	case "add_event":
		event, ok := req.Input["event"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "event must be an object.")
		}
		path = "/projects/" + url.PathEscape(projectID) + "/events/" + url.PathEscape(collection)
		body = event
	case "query_count", "query_sum":
		timeframe, err := providers.ProviderInputString(req.Input, "timeframe")
		if err != nil {
			return nil, err
		}
		body = map[string]any{"event_collection": collection, "timeframe": timeframe}
		if action == "query_sum" {
			target, err := providers.ProviderInputString(req.Input, "targetProperty")
			if err != nil {
				return nil, err
			}
			body["target_property"] = target
		}
		for _, pair := range [][2]string{{"groupBy", "group_by"}, {"interval", "interval"},
			{"timezone", "timezone"}, {"includeMetadata", "include_metadata"}} {
			if value, ok := req.Input[pair[0]]; ok && value != nil {
				body[pair[1]] = value
			}
		}
		if filters, ok := req.Input["filters"].([]any); ok {
			normalized := make([]any, 0, len(filters))
			for _, item := range filters {
				record, ok := item.(map[string]any)
				if !ok {
					return nil, contract.Errorf(contract.ErrInvalidInput, "filters items must be objects.")
				}
				propertyName, err := providers.ProviderInputString(record, "propertyName")
				if err != nil {
					return nil, err
				}
				operator, err := providers.ProviderInputString(record, "operator")
				if err != nil {
					return nil, err
				}
				normalized = append(normalized, map[string]any{
					"property_name": propertyName, "operator": operator, "property_value": record["propertyValue"],
				})
			}
			body["filters"] = normalized
		}
		path = "/projects/" + url.PathEscape(projectID) + "/queries/" + strings.TrimPrefix(action, "query_")
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	client := e.Client
	if client == nil {
		client = http.DefaultClient
	}
	raw, status, err := providers.DoProviderCall(ctx, client, providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     e.baseURL() + path,
		Headers: map[string]string{"Authorization": apiKey},
		Body:    body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	payload, err := providers.ProviderJSONObject(raw, "Keen IO")
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, keenIoErrorMessage(payload)), apiKey)
	}
	if action == "add_event" {
		if payload["created"] != true {
			return nil, contract.Errorf(contract.ErrProviderRequest, "invalid keen_io add_event response.")
		}
		return map[string]any{"created": true, "raw": payload}, nil
	}
	if _, ok := payload["result"]; !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "invalid keen_io %s response.", strings.TrimPrefix(action, "query_"))
	}
	return map[string]any{"result": payload["result"], "raw": payload}, nil
}

func keenIoErrorMessage(payload map[string]any) string {
	for _, key := range []string{"message", "error"} {
		if text, ok := payload[key].(string); ok && strings.TrimSpace(text) != "" {
			return text
		}
	}
	return ""
}
