package knowledge

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"

	"app/services/contract"
	"app/services/providers"
)

const handelsregisterAIBaseURL = "https://handelsregister.ai/api"

// handelsregisterAIExecutor implements the German company register actions.
type handelsregisterAIExecutor struct {
	client  *http.Client
	baseURL string
}

func NewHandelsregisterAIExecutor() *handelsregisterAIExecutor {
	return &handelsregisterAIExecutor{client: http.DefaultClient, baseURL: handelsregisterAIBaseURL}
}

func (e *handelsregisterAIExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "handelsregister_ai.search_organizations":
		query := url.Values{}
		handelsregisterAppendString(query, "q", req.Input["q"])
		handelsregisterAppendNumber(query, "skip", req.Input["skip"])
		handelsregisterAppendNumber(query, "limit", req.Input["limit"])
		handelsregisterAppendString(query, "ai_mode", req.Input["ai_mode"])
		if filters, ok := req.Input["filters"]; ok {
			raw, err := json.Marshal(filters)
			if err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "filters is not JSON serializable.")
			}
			query.Set("filters", string(raw))
		}

		return e.request(ctx, req, "/v1/search-organizations", query)
	case "handelsregister_ai.fetch_organization":
		q, err := providers.ProviderInputString(req.Input, "q")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		query.Set("q", q)
		features := []string{}
		if items, ok := req.Input["features"].([]any); ok {
			for _, item := range items {
				if feature, ok := item.(string); ok {
					query.Add("feature", feature)
					features = append(features, feature)
				}
			}
		}
		handelsregisterAppendString(query, "ai_search", req.Input["ai_search"])
		handelsregisterAppendString(query, "realtime_mode", req.Input["realtime_mode"])
		if req.Input["realtime_mode"] == "handelsregister-default" &&
			(handelsregisterContains(features, "related_persons") || handelsregisterContains(features, "publications")) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "realtime_mode cannot be combined with related_persons or publications.")
		}

		return e.request(ctx, req, "/v1/fetch-organization", query)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *handelsregisterAIExecutor) request(ctx context.Context, req contract.ExecuteRequest, path string, query url.Values) (any, error) {
	auth, err := providers.ResolveAPIKey(req.Credentials, "Handelsregister AI", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}
	endpoint := e.baseURL + path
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

	payload := any(map[string]any{})
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &payload); err != nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Handelsregister AI returned invalid JSON.")
		}
	}
	if status < 200 || status >= 300 {
		return nil, handelsregisterStatusError(status, providers.ProviderRedactKey(handelsregisterErrorMessage(payload), auth.HeaderValue))
	}

	return payload, nil
}

func handelsregisterStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return providers.ProviderStatusError(status, message)
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return providers.ProviderStatusError(http.StatusBadGateway, message)
	}
	if status < 500 {
		return providers.ProviderStatusError(http.StatusBadRequest, message)
	}

	return providers.ProviderStatusError(http.StatusBadGateway, message)
}

func handelsregisterErrorMessage(payload any) string {
	if record, ok := payload.(map[string]any); ok {
		if message, ok := record["error"].(string); ok {
			return message
		}
		if message, ok := record["message"].(string); ok {
			return message
		}
		if details, ok := record["detail"].([]any); ok && len(details) > 0 {
			if detail, ok := details[0].(map[string]any); ok {
				if message, ok := detail["msg"].(string); ok {
					return message
				}
			}
		}
	}

	return "Handelsregister AI request failed"
}

func handelsregisterAppendString(query url.Values, name string, value any) {
	if text, ok := value.(string); ok {
		query.Add(name, text)
	}
}

func handelsregisterAppendNumber(query url.Values, name string, value any) {
	if number, ok := value.(float64); ok {
		query.Add(name, strconv.FormatFloat(number, 'f', -1, 64))
	}
}

func handelsregisterContains(items []string, target string) bool {
	for _, item := range items {
		if item == target {
			return true
		}
	}

	return false
}
