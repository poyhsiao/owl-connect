package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const jamieDefaultBaseURL = "https://beta-api.meetjamie.ai"

type jamieExecutor struct {
	client  *http.Client
	baseURL string
}

func NewJamieExecutor() *jamieExecutor {
	return &jamieExecutor{client: http.DefaultClient, baseURL: jamieDefaultBaseURL}
}

func (e *jamieExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var credential struct {
		APIKey   string `json:"apiKey"`
		KeyScope string `json:"keyScope"`
	}
	if strings.TrimSpace(req.Credentials) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Jamie Connection has no api_key credential.")
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Jamie Connection credential must be JSON with an apiKey.")
	}
	apiKey := strings.TrimSpace(credential.APIKey)
	keyScope := strings.ToLower(strings.TrimSpace(credential.KeyScope))
	if apiKey == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Jamie Connection credential needs an apiKey.")
	}
	if keyScope != "personal" && keyScope != "workspace" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Jamie Connection credential needs keyScope personal or workspace.")
	}

	action := strings.TrimPrefix(req.ActionID, "jamie.")
	routeSet := "me"
	if keyScope == "workspace" {
		routeSet = "workspace"
	}
	input := make(map[string]any)
	switch action {
	case "list_meetings":
		if keyScope == "personal" && req.Input["userEmail"] != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Jamie userEmail filter requires a workspace API key.")
		}
		if keyScope == "workspace" && req.Input["tag"] != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Jamie tag filter requires a personal API key.")
		}
		input = jamieCompactFields(req.Input, []string{"limit", "cursor", "startDate", "endDate", "userEmail", "tag"})
	case "get_meeting":
		meetingID, err := providers.ProviderInputString(req.Input, "meetingId")
		if err != nil {
			return nil, err
		}
		input["meetingId"] = meetingID
	case "list_tasks":
		if keyScope == "personal" && req.Input["userEmail"] != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Jamie userEmail filter requires a workspace API key.")
		}
		input = jamieCompactFields(req.Input, []string{"limit", "cursor", "startDate", "endDate", "userEmail", "completed", "meetingId"})
	case "search_meetings":
		if keyScope != "personal" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Jamie search_meetings requires a personal API key.")
		}
		query, err := providers.ProviderInputString(req.Input, "query")
		if err != nil {
			return nil, err
		}
		input["query"] = query
		for _, field := range []string{"startDate", "endDate"} {
			if value := providers.ProviderOptionalString(req.Input, field); value != "" {
				input[field] = value
			}
		}
	case "list_tags":
		if keyScope != "personal" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Jamie list_tags requires a personal API key.")
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	route := map[string]string{
		"list_meetings":   "meetings.list",
		"get_meeting":     "meetings.get",
		"list_tasks":      "tasks.list",
		"search_meetings": "meetings.search",
		"list_tags":       "tags.list",
	}[action]
	path := "/v1/" + routeSet + "/" + route
	requestURL := strings.TrimRight(e.baseURL, "/") + path
	if len(input) > 0 {
		encoded, err := json.Marshal(map[string]any{"json": input})
		if err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "The request body is not JSON serializable.")
		}
		requestURL += "?input=" + url.QueryEscape(string(encoded))
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet, URL: requestURL, Headers: map[string]string{"x-api-key": apiKey},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	object, err := providers.ProviderJSONObject(raw, "Jamie")
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderStringOrEmpty(object["error"])
		if message == "" {
			message = providers.ProviderStringOrEmpty(object["message"])
		}
		if message == "" {
			message = http.StatusText(status)
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), apiKey)
	}
	result, ok := object["result"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Jamie response missing result.data.json.")
	}
	data, ok := result["data"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Jamie response missing result.data.json.")
	}
	value, ok := data["json"]
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Jamie response missing result.data.json.")
	}
	if action == "get_meeting" {
		return map[string]any{"meeting": value}, nil
	}
	if record, ok := value.(map[string]any); ok {
		switch action {
		case "list_meetings", "list_tasks":
			key := "meetings"
			if action == "list_tasks" {
				key = "tasks"
			}
			items, _ := record[key].([]any)
			if items == nil {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Jamie %s must be an array.", key)
			}
			return map[string]any{key: items, "nextCursor": record["nextCursor"]}, nil
		case "search_meetings":
			items, _ := record["results"].([]any)
			if items == nil {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Jamie results must be an array.")
			}
			return map[string]any{"results": items}, nil
		case "list_tags":
			items, _ := record["tags"].([]any)
			if items == nil {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Jamie tags must be an array.")
			}
			return map[string]any{"tags": items}, nil
		}
	}
	return value, nil
}

func jamieCompactFields(input map[string]any, fields []string) map[string]any {
	out := make(map[string]any)
	for _, field := range fields {
		if value, exists := input[field]; exists && value != nil {
			out[field] = value
		}
	}
	return out
}
