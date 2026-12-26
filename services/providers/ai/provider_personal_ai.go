package ai

import (
	"context"
	"net/http"
	"strconv"

	"app/services/contract"
	"app/services/providers"
)

const personalAIBaseURL = "https://api.personal.ai"

type personalAIExecutor struct {
	client  *http.Client
	baseURL string
}

func NewPersonalAIExecutor() *personalAIExecutor {
	return &personalAIExecutor{client: http.DefaultClient, baseURL: personalAIBaseURL}
}

type personalAIRoute struct {
	path     string
	bodyKeys map[string]string
	required []string
	shape    string
}

var personalAIRoutes = map[string]personalAIRoute{
	"personal_ai.send_message": {
		path: "/v1/message", shape: "message",
		required: []string{"text", "domainName"},
		bodyKeys: map[string]string{
			"text": "Text", "context": "Context", "domainName": "DomainName", "userName": "UserName",
			"sessionId": "SessionId", "events": "Events", "sourceName": "SourceName",
			"isStack": "is_stack", "isDraft": "is_draft", "metadata": "Metadata",
		},
	},
	"personal_ai.send_instruction": {
		path: "/v1/instruction", shape: "message",
		required: []string{"text", "domainName", "command"},
		bodyKeys: map[string]string{
			"text": "Text", "context": "Context", "domainName": "DomainName", "userName": "UserName",
			"sessionId": "SessionId", "sourceName": "SourceName", "isMessage": "is_message",
		},
	},
	"personal_ai.upload_memory": {
		path: "/v1/memory", shape: "memory",
		required: []string{"text", "domainName", "sourceName"},
		bodyKeys: map[string]string{
			"text": "Text", "createdTime": "CreatedTime", "sourceName": "SourceName",
			"rawFeedText": "RawFeedText", "domainName": "DomainName", "tags": "Tags",
		},
	},
	"personal_ai.upload_text_document": {
		path: "/v1/upload-text", shape: "upload",
		required: []string{"text", "domainName"},
		bodyKeys: map[string]string{
			"text": "Text", "title": "Title", "startTime": "StartTime", "endTime": "EndTime",
			"domainName": "DomainName", "tags": "Tags", "isStack": "is_stack",
		},
	},
	"personal_ai.upload_url": {
		path: "/v1/upload-url", shape: "upload",
		required: []string{"url", "domainName"},
		bodyKeys: map[string]string{
			"url": "Url", "title": "Title", "domainName": "DomainName", "tags": "Tags",
			"isStack": "is_stack", "startTime": "StartTime", "endTime": "EndTime",
		},
	},
}

func (e *personalAIExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := personalAIRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Personal AI", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, name := range route.required {
		if _, err := providers.ProviderInputString(input, name); err != nil {
			return nil, err
		}
	}
	target := e.baseURL + route.path
	if req.ActionID == "personal_ai.send_instruction" {
		command, _ := providers.ProviderInputString(input, "command")
		target += "?cmd=" + providers.JSEncode(command)
	}
	body := map[string]any{}
	for source, targetKey := range route.bodyKeys {
		if value := input[source]; value != nil {
			body[targetKey] = value
		}
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     target,
		Body:    body,
		Headers: map[string]string{"x-api-key": auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secret)
	}
	payload, _ := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := providers.ProviderRedactKey(personalAIErrorMessage(payload, status), secret)
		if status == http.StatusBadRequest || status == http.StatusUnprocessableEntity || status == http.StatusUnauthorized || status == http.StatusForbidden {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s", message)
		}
		return nil, providers.ProviderStatusError(status, message)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "personal_ai returned invalid JSON.")
	}
	switch route.shape {
	case "message":
		return map[string]any{
			"aiMessage": providers.ProviderStringValue(record["ai_message"]),
			"aiScore":   providers.ProviderNullableNumber(record["ai_score"]),
			"aiName":    providers.ProviderNullableString(record["ai_name"]),
			"aiPicture": providers.ProviderNullableString(record["ai_picture"]),
			"sessionId": providers.ProviderNullableString(record["SessionId"]),
			"sourceApp": providers.ProviderNullableString(record["source_app"]),
			"raw":       record,
		}, nil
	case "upload":
		return map[string]any{"message": providers.ProviderStringValue(record["message"]), "raw": record}, nil
	default:
		memories := make([]any, 0)
		if payloads, ok := record["payload"].([]any); ok {
			for _, item := range payloads {
				group, ok := item.(map[string]any)
				if !ok {
					continue
				}
				data, ok := group["data"].([]any)
				if !ok {
					continue
				}
				for _, memory := range data {
					itemRecord, ok := memory.(map[string]any)
					if !ok {
						continue
					}
					copied := make(map[string]any, len(itemRecord)+1)
					for key, value := range itemRecord {
						if key != "start_time_utc" {
							copied[key] = value
						}
					}
					copied["startTimeUtc"] = providers.ProviderNullableString(itemRecord["start_time_utc"])
					memories = append(memories, copied)
				}
			}
		}
		return map[string]any{
			"type":     providers.ProviderNullableString(record["type"]),
			"memories": memories,
			"raw":      record,
		}, nil
	}
}

func personalAIErrorMessage(payload any, status int) string {
	if message := providers.ProviderErrorMessage(payload); message != "" {
		return message
	}
	return "personal_ai request failed with HTTP " + strconv.Itoa(status) + "."
}
