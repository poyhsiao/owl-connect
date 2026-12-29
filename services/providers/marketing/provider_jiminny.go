package marketing

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	jiminnyUSBaseURL = "https://app.jiminny.com/customer/api/v1"
	jiminnyEUBaseURL = "https://app.jiminny.eu/customer/api/v1"
)

type jiminnyActionConfig struct {
	path      string
	queryKeys []string
	outputKey string
	kind      string // "object", "array", "generated", "page", "users", "topArray", "organization"
	statusKey string
}

var jiminnyActions = map[string]jiminnyActionConfig{
	"get_current_organization":    {path: "/me", outputKey: "organization", kind: "organization"},
	"list_users":                  {path: "/getUsers", outputKey: "users", kind: "users"},
	"list_activities":             {path: "/getActivities", outputKey: "activities", kind: "page", queryKeys: jiminnyPageQueryKeys},
	"get_activity":                {path: "/getActivity", outputKey: "activity", kind: "object", queryKeys: []string{"activityId"}},
	"get_transcription":           {path: "/getTranscription", outputKey: "segments", kind: "array", queryKeys: []string{"activityId"}},
	"get_summary":                 {path: "/getSummary", outputKey: "summary", statusKey: "summaryStatus", kind: "generated", queryKeys: []string{"activityId"}},
	"get_action_items":            {path: "/getActionItems", outputKey: "actionItems", statusKey: "actionItemsStatus", kind: "generated", queryKeys: []string{"activityId"}},
	"list_topic_triggers":         {path: "/getTriggers", outputKey: "topicTriggers", kind: "topArray"},
	"list_matched_topic_triggers": {path: "/getMatchedTriggers", outputKey: "matchedTopicTriggers", kind: "array", queryKeys: []string{"activityId"}},
	"list_questions":              {path: "/getQuestions", outputKey: "questions", kind: "array", queryKeys: []string{"activityId"}},
	"get_ai_scorecard":            {path: "/getAiScorecard", outputKey: "aiScorecard", kind: "object", queryKeys: []string{"activityId"}},
	"list_ai_scorecards":          {path: "/getAiScorecards", outputKey: "scorecardResults", kind: "page", queryKeys: []string{"fromDate", "toDate", "page"}},
	"list_listens":                {path: "/listens", outputKey: "listens", kind: "page", queryKeys: []string{"fromDate", "toDate", "userId"}},
	"list_automated_call_scoring": {path: "/automated-call-scoring", outputKey: "scoringResults", kind: "page", queryKeys: jiminnyPageQueryKeys},
	"list_comments":               {path: "/comments", outputKey: "comments", kind: "page", queryKeys: []string{"fromDate", "toDate", "userId"}},
	"list_coaching_feedback":      {path: "/coaching-feedback", outputKey: "coachingFeedback", kind: "page", queryKeys: []string{"fromDate", "toDate", "coachId", "coacheeId"}},
}

var jiminnyPageQueryKeys = []string{
	"fromDate", "toDate", "updatedFrom", "updatedTo", "status", "page",
	"accountId", "opportunityId", "activityId", "userId", "coachId", "coacheeId",
}

// JiminnyExecutor implements the Jiminny customer API actions.
type JiminnyExecutor struct {
	Client  *http.Client
	BaseURL string
}

func NewJiminnyExecutor() *JiminnyExecutor {
	return &JiminnyExecutor{Client: http.DefaultClient, BaseURL: jiminnyUSBaseURL}
}

func (e *JiminnyExecutor) baseURL(credentials string) (string, error) {
	if strings.TrimSpace(e.BaseURL) != "" {
		return strings.TrimRight(e.BaseURL, "/"), nil
	}
	return jiminnyResolveBaseURL(credentials)
}

func jiminnyResolveBaseURL(credentials string) (string, error) {
	var credential struct {
		APIKey     string `json:"apiKey"`
		Region     string `json:"region"`
		APIBaseURL string `json:"apiBaseUrl"`
	}
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Jiminny Connection credential must be JSON with an apiKey.")
	}
	region := strings.ToLower(strings.TrimSpace(credential.Region))
	switch region {
	case "", "us", "com":
		switch strings.TrimSpace(credential.APIBaseURL) {
		case "", jiminnyUSBaseURL:
			return jiminnyUSBaseURL, nil
		case jiminnyEUBaseURL:
			return jiminnyEUBaseURL, nil
		default:
			return "", contract.Errorf(contract.ErrInvalidInput, "Jiminny apiBaseUrl must be an official US or EU API URL.")
		}
	case "eu":
		return jiminnyEUBaseURL, nil
	default:
		return "", contract.Errorf(contract.ErrInvalidInput, "Jiminny region must be us or eu.")
	}
}

func (e *JiminnyExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, apiKey, err := providers.ResolveAPIKeySecret(req.Credentials, "Jiminny", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	if _, err := jiminnyResolveBaseURL(req.Credentials); err != nil {
		return nil, err
	}
	baseURL, err := e.baseURL(req.Credentials)
	if err != nil {
		return nil, err
	}
	action := strings.TrimPrefix(req.ActionID, "jiminny.")
	config, ok := jiminnyActions[action]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if err := jiminnyValidate(action, req.Input); err != nil {
		return nil, err
	}

	query := url.Values{}
	for _, key := range config.queryKeys {
		if value, ok := jiminnyScalar(req.Input[key]); ok {
			query.Set(key, value)
		}
	}
	target := baseURL + config.path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	client := e.Client
	if client == nil {
		client = http.DefaultClient
	}
	raw, status, err := providers.DoProviderCall(ctx, client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"Authorization": auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	if status == http.StatusNoContent {
		return jiminnyEmptyResult(config), nil
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	if status < 200 || status >= 300 {
		message := jiminnyErrorMessage(payload)
		if status == http.StatusNotFound && config.kind == "generated" && strings.Contains(strings.ToLower(message), "being generated") {
			return map[string]any{config.outputKey: nil, config.statusKey: "generating"}, nil
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), apiKey)
	}
	return jiminnyResult(config, payload)
}

func jiminnyValidate(action string, input map[string]any) error {
	if action == "list_ai_scorecards" || action == "list_listens" || action == "list_coaching_feedback" {
		for _, key := range []string{"fromDate", "toDate"} {
			if _, err := providers.ProviderInputString(input, key); err != nil {
				return err
			}
		}
	}
	if status, ok := input["status"].(string); ok && status != "" {
		switch status {
		case "received", "sent", "delivered", "in-progress", "completed":
		default:
			return contract.Errorf(contract.ErrInvalidInput, "status must be received, sent, delivered, in-progress, or completed.")
		}
	}
	if page, ok, err := providers.ProviderOptionalInt(input, "page"); err != nil {
		return err
	} else if ok && page < 1 {
		return contract.Errorf(contract.ErrInvalidInput, "page must be a positive integer.")
	}
	return nil
}

func jiminnyScalar(value any) (string, bool) {
	switch typed := value.(type) {
	case string:
		if typed != "" {
			return typed, true
		}
	case float64:
		return providers.ProviderStringValue(typed), true
	case int:
		return providers.ProviderStringValue(typed), true
	case bool:
		return providers.ProviderStringValue(typed), true
	}
	return "", false
}

func jiminnyEmptyResult(config jiminnyActionConfig) any {
	if config.kind == "generated" {
		return map[string]any{config.outputKey: nil, config.statusKey: "not_available"}
	}
	if config.kind == "object" {
		return map[string]any{config.outputKey: nil}
	}
	out, _ := jiminnyResult(config, nil)
	return out
}

func jiminnyResult(config jiminnyActionConfig, payload any) (any, error) {
	switch config.kind {
	case "organization":
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Jiminny returned an invalid organization payload.")
		}
		return map[string]any{"organization": record}, nil
	case "users":
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Jiminny returned an invalid users payload.")
		}
		users := record["data"]
		if users == nil {
			users = []any{}
		}
		if _, ok := users.([]any); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Jiminny users data must be an array.")
		}
		out := map[string]any{"users": users}
		if links, ok := record["links"].(map[string]any); ok {
			out["links"] = links
		}
		return out, nil
	case "topArray", "array":
		items, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Jiminny %s response must be an array.", config.path)
		}
		return map[string]any{config.outputKey: items}, nil
	case "object":
		if payload == nil {
			return map[string]any{config.outputKey: nil}, nil
		}
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Jiminny %s response must be an object.", config.path)
		}
		return map[string]any{config.outputKey: record}, nil
	case "generated":
		if payload == nil {
			return map[string]any{config.outputKey: nil, config.statusKey: "not_available"}, nil
		}
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Jiminny %s response must be an object.", config.path)
		}
		generated := record[config.outputKey]
		if generated == nil {
			return map[string]any{config.outputKey: nil, config.statusKey: "not_available"}, nil
		}
		return map[string]any{config.outputKey: generated, config.statusKey: "available"}, nil
	case "page":
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Jiminny %s response must be an object.", config.path)
		}
		results := record["results"]
		if results == nil {
			results = []any{}
		}
		if _, ok := results.([]any); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Jiminny %s results must be an array.", config.path)
		}
		out := map[string]any{config.outputKey: results}
		if metadata, ok := record["metadata"].(map[string]any); ok {
			out["metadata"] = metadata
		}
		if failed, ok := record["failed"].([]any); ok {
			out["failed"] = failed
		}
		return out, nil
	}
	return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", config.path)
}

func jiminnyErrorMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return "Jiminny request failed"
	}
	for _, key := range []string{"message", "error"} {
		switch value := record[key].(type) {
		case string:
			if strings.TrimSpace(value) != "" {
				return value
			}
		case map[string]any:
			if text, ok := value["message"].(string); ok && strings.TrimSpace(text) != "" {
				return text
			}
		}
	}
	return "Jiminny request failed"
}
