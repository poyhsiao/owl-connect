package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const customgptDefaultBaseURL = "https://app.customgpt.ai"

type customgptExecutor struct {
	client  *http.Client
	baseURL string
}

func NewCustomgptExecutor() *customgptExecutor {
	return &customgptExecutor{client: http.DefaultClient, baseURL: customgptDefaultBaseURL}
}

func (e *customgptExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	method := http.MethodGet
	path := ""
	query := url.Values{}
	body := any(nil)
	switch req.ActionID {
	case "customgpt.list_agents":
		path = "/api/v1/projects"
		customgptPickQuery(query, req.Input, "page", "duration", "order", "orderBy", "width", "height", "name")
	case "customgpt.get_agent":
		id, err := customgptProjectID(req.Input)
		if err != nil {
			return nil, err
		}
		path = "/api/v1/projects/" + id
		customgptPickQuery(query, req.Input, "width", "height")
	case "customgpt.list_conversations":
		id, err := customgptProjectID(req.Input)
		if err != nil {
			return nil, err
		}
		path = "/api/v1/projects/" + id + "/conversations"
		customgptPickQuery(query, req.Input, "page", "order", "orderBy", "userFilter", "name", "lastUpdatedAfter")
	case "customgpt.create_conversation":
		id, err := customgptProjectID(req.Input)
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/api/v1/projects/"+id+"/conversations"
		payload := map[string]any{}
		if name, ok := req.Input["name"].(string); ok && strings.TrimSpace(name) != "" {
			payload["name"] = name
		}
		body = payload
	case "customgpt.send_message":
		id, err := customgptProjectID(req.Input)
		if err != nil {
			return nil, err
		}
		sessionID, err := customgptSessionID(req.Input)
		if err != nil {
			return nil, err
		}
		prompt, err := providers.ProviderInputString(req.Input, "prompt")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/api/v1/projects/"+id+"/conversations/"+providers.JSEncode(sessionID)+"/messages"
		customgptPickQuery(query, req.Input, "lang", "externalId")
		// The upstream API maps externalId to the query parameter external_id.
		if value := query.Get("externalId"); value != "" {
			query.Del("externalId")
			query.Set("external_id", value)
		}
		multipart := &providers.MultipartBody{Parts: []providers.MultipartPart{{Name: "prompt", Content: []byte(prompt)}}}
		for from, to := range map[string]string{
			"customPersona": "custom_persona", "chatbotModel": "chatbot_model",
			"responseSource": "response_source", "customContext": "custom_context",
			"agentCapability": "agent_capability",
		} {
			if value, ok := req.Input[from].(string); ok && value != "" {
				multipart.Parts = append(multipart.Parts, providers.MultipartPart{Name: to, Content: []byte(value)})
			}
		}
		if labels, ok := req.Input["labels"].([]any); ok {
			for _, label := range labels {
				if text, ok := label.(string); ok && text != "" {
					multipart.Parts = append(multipart.Parts, providers.MultipartPart{Name: "labels[0][]", Content: []byte(text)})
				}
			}
		}
		if exclusive, ok := req.Input["labelsExclusive"].(bool); ok {
			multipart.Parts = append(multipart.Parts, providers.MultipartPart{Name: "labels_exclusive", Content: []byte(strconv.FormatBool(exclusive))})
		}
		if overrides, ok := req.Input["actionOverrides"].(map[string]any); ok {
			if raw, err := json.Marshal(overrides); err == nil {
				multipart.Parts = append(multipart.Parts, providers.MultipartPart{Name: "action_overrides", Content: raw})
			}
		}
		body = multipart
	case "customgpt.list_messages":
		id, err := customgptProjectID(req.Input)
		if err != nil {
			return nil, err
		}
		sessionID, err := customgptSessionID(req.Input)
		if err != nil {
			return nil, err
		}
		path = "/api/v1/projects/" + id + "/conversations/" + providers.JSEncode(sessionID) + "/messages"
		customgptPickQuery(query, req.Input, "page", "order")
		if value, ok := req.Input["includeInsights"].(bool); ok {
			query.Set("includeInsights", strconv.FormatBool(value))
		}
	case "customgpt.list_documents":
		id, err := customgptProjectID(req.Input)
		if err != nil {
			return nil, err
		}
		path = "/api/v1/projects/" + id + "/pages"
		customgptPickQuery(query, req.Input, "order", "search", "crawlStatus", "indexStatus")
		if value, ok, err := providers.ProviderOptionalInt(req.Input, "page"); err != nil {
			return nil, err
		} else if ok {
			query.Set("page", strconv.Itoa(value))
		}
		if value, ok, err := providers.ProviderOptionalInt(req.Input, "limit"); err != nil {
			return nil, err
		} else if ok {
			query.Set("limit", strconv.Itoa(value))
		}
		if value := query.Get("crawlStatus"); value != "" {
			query.Del("crawlStatus")
			query.Set("crawl_status", value)
		}
		if value := query.Get("indexStatus"); value != "" {
			query.Del("indexStatus")
			query.Set("index_status", value)
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "CustomGPT", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	call := providers.ProviderCall{
		Method:  method,
		URL:     strings.TrimRight(e.baseURL, "/") + path + customgptQuerySuffix(query),
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	}
	if multipart, ok := body.(*providers.MultipartBody); ok {
		call.Multipart = multipart
	} else {
		call.Body = body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "CustomGPT returned invalid JSON")
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(customgptErrorMessage(payload, status), secret))
	}
	record, _ := payload.(map[string]any)
	data, _ := record["data"].(map[string]any)
	if data == nil {
		data = map[string]any{}
	}

	switch req.ActionID {
	case "customgpt.list_agents", "customgpt.list_conversations", "customgpt.list_messages":
		items, _ := data["data"].([]any)
		return map[string]any{
			"agents":        customgptListField(items, req.ActionID, "agents"),
			"conversations": customgptListField(items, req.ActionID, "conversations"),
			"messages":      customgptListField(items, req.ActionID, "messages"),
			"pagination":    customgptPagination(data),
			"raw":           data,
		}, nil
	case "customgpt.get_agent":
		return map[string]any{"agent": data, "raw": data}, nil
	case "customgpt.create_conversation":
		sessionID, _ := data["session_id"].(string)
		return map[string]any{"conversation": data, "sessionId": customgptNullableString(sessionID), "raw": data}, nil
	case "customgpt.send_message":
		result := map[string]any{
			"message":  data,
			"response": customgptNullableString(data["openai_response"]),
			"citations": func() any {
				if value, ok := data["citations"]; ok && value != nil {
					return value
				}
				return nil
			}(),
			"raw": data,
		}
		if id, ok, err := providers.ProviderOptionalInt(data, "id"); err == nil && ok {
			result["messageId"] = float64(id)
		} else {
			result["messageId"] = nil
		}
		return result, nil
	default:
		pages, _ := data["pages"].(map[string]any)
		if pages == nil {
			pages = map[string]any{}
		}
		documents, _ := pages["data"].([]any)
		return map[string]any{
			"project":    customgptNullableObject(data["project"]),
			"documents":  customgptObjects(documents),
			"pagination": customgptPagination(pages),
			"raw":        data,
		}, nil
	}
}

func customgptListField(items []any, action, field string) any {
	switch action {
	case "customgpt.list_agents", "customgpt.list_conversations", "customgpt.list_messages":
		if (field == "agents" && action == "customgpt.list_agents") ||
			(field == "conversations" && action == "customgpt.list_conversations") ||
			(field == "messages" && action == "customgpt.list_messages") {
			return customgptObjects(items)
		}
	}
	return nil
}

func customgptProjectID(input map[string]any) (string, error) {
	id, ok, err := providers.ProviderOptionalInt(input, "projectId")
	if err != nil || !ok || id <= 0 {
		return "", contract.Errorf(contract.ErrInvalidInput, "projectId must be a positive integer.")
	}
	return strconv.Itoa(id), nil
}

func customgptSessionID(input map[string]any) (string, error) {
	value, err := providers.ProviderInputString(input, "sessionId")
	if err != nil {
		return "", err
	}
	if value == "." || value == ".." {
		return "", contract.Errorf(contract.ErrInvalidInput, "sessionId cannot be a dot segment.")
	}
	return value, nil
}

func customgptPickQuery(query url.Values, input map[string]any, fields ...string) {
	for _, field := range fields {
		switch value := input[field].(type) {
		case string:
			if strings.TrimSpace(value) != "" {
				query.Set(field, value)
			}
		case float64:
			if value == float64(int(value)) {
				query.Set(field, strconv.Itoa(int(value)))
			}
		case int:
			query.Set(field, strconv.Itoa(value))
		}
	}
}

func customgptQuerySuffix(query url.Values) string {
	if len(query) == 0 {
		return ""
	}
	return "?" + query.Encode()
}

func customgptPagination(input map[string]any) map[string]any {
	result := map[string]any{}
	for from, to := range map[string]string{
		"current_page": "currentPage", "last_page": "lastPage", "per_page": "perPage", "total": "total",
	} {
		if value, ok, err := providers.ProviderOptionalInt(input, from); err == nil && ok {
			result[to] = float64(value)
		} else {
			result[to] = nil
		}
	}
	result["nextPageUrl"] = customgptNullableString(input["next_page_url"])
	result["previousPageUrl"] = customgptNullableString(input["prev_page_url"])
	return result
}

func customgptObjects(items []any) []any {
	result := make([]any, 0, len(items))
	for _, item := range items {
		if record, ok := item.(map[string]any); ok {
			result = append(result, record)
		} else {
			result = append(result, map[string]any{})
		}
	}
	return result
}

func customgptNullableString(value any) any {
	if text, ok := value.(string); ok {
		return text
	}
	return nil
}

func customgptNullableObject(value any) any {
	if record, ok := value.(map[string]any); ok {
		return record
	}
	return nil
}

func customgptErrorMessage(payload any, status int) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return fmt.Sprintf("CustomGPT request failed with HTTP %d", status)
	}
	if message, ok := record["message"].(string); ok && strings.TrimSpace(message) != "" {
		return strings.TrimSpace(message)
	}
	for _, key := range []string{"data", "error"} {
		if nested, ok := record[key].(map[string]any); ok {
			if message, ok := nested["message"].(string); ok && strings.TrimSpace(message) != "" {
				return strings.TrimSpace(message)
			}
		}
	}
	return fmt.Sprintf("CustomGPT request failed with HTTP %d", status)
}
