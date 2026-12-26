package comms

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const crispDefaultBaseURL = "https://api.crisp.chat/v1"

type crispCredential struct {
	TokenIdentifier string `json:"tokenIdentifier"`
	WebsiteID       string `json:"websiteId"`
	TokenTier       string `json:"tokenTier"`
}

type crispExecutor struct {
	client  *http.Client
	baseURL string
}

func NewCrispExecutor() *crispExecutor {
	return &crispExecutor{client: http.DefaultClient, baseURL: crispDefaultBaseURL}
}

func (e *crispExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "crisp.get_website":
	case "crisp.list_conversations", "crisp.get_conversation", "crisp.list_conversation_messages", "crisp.send_text_message":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	_, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Crisp", providers.APIKeyHeader("", ""))
	if err != nil {
		return nil, err
	}
	var credential crispCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Crisp Connection credential must be JSON.")
	}
	credential.TokenIdentifier = strings.TrimSpace(credential.TokenIdentifier)
	credential.WebsiteID = strings.TrimSpace(credential.WebsiteID)
	if credential.TokenIdentifier == "" || credential.WebsiteID == "" || strings.ContainsAny(credential.WebsiteID, "/\\") {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Crisp Connection credential needs tokenIdentifier and websiteId.")
	}
	tier := strings.TrimSpace(credential.TokenTier)
	if tier == "" {
		tier = "website"
	}
	if tier != "website" && tier != "plugin" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "tokenTier must be website or plugin.")
	}
	authorization := "Basic " + base64.StdEncoding.EncodeToString([]byte(credential.TokenIdentifier+":"+secret))
	websitePath := "/website/" + providers.JSEncode(credential.WebsiteID)

	call := providers.ProviderCall{
		Method: http.MethodGet,
		URL:    strings.TrimRight(e.baseURL, "/") + websitePath,
		Headers: map[string]string{
			"Authorization": authorization,
			"X-Crisp-Tier":  tier,
		},
	}
	switch req.ActionID {
	case "crisp.list_conversations":
		page, ok, err := providers.ProviderOptionalInt(req.Input, "pageNumber")
		if err != nil || (ok && page < 1) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "pageNumber must be a positive integer.")
		}
		if !ok {
			page = 1
		}
		query := url.Values{}
		crispSetQuery(query, "per_page", req.Input["perPage"])
		crispSetQuery(query, "search_query", req.Input["searchQuery"])
		for name, field := range map[string]string{
			"include_empty":       "includeEmpty",
			"filter_unread":       "filterUnread",
			"filter_resolved":     "filterResolved",
			"filter_not_resolved": "filterNotResolved",
			"filter_assigned":     "filterAssigned",
			"filter_unassigned":   "filterUnassigned",
		} {
			if flag, ok := req.Input[field].(bool); ok {
				if flag {
					query.Set(name, "1")
				} else {
					query.Set(name, "0")
				}
			}
		}
		call.URL = strings.TrimRight(e.baseURL, "/") + websitePath + "/conversations/" + strconv.Itoa(page) + crispQuerySuffix(query)
	case "crisp.get_conversation":
		sessionID, err := providers.ProviderInputString(req.Input, "sessionId")
		if err != nil {
			return nil, err
		}
		call.URL = strings.TrimRight(e.baseURL, "/") + websitePath + "/conversation/" + providers.JSEncode(sessionID)
	case "crisp.list_conversation_messages":
		sessionID, err := providers.ProviderInputString(req.Input, "sessionId")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		crispSetQuery(query, "timestamp_before", req.Input["timestampBefore"])
		crispSetQuery(query, "timestamp_after", req.Input["timestampAfter"])
		crispSetQuery(query, "timestamp_around", req.Input["timestampAround"])
		call.URL = strings.TrimRight(e.baseURL, "/") + websitePath + "/conversation/" + providers.JSEncode(sessionID) + "/messages" + crispQuerySuffix(query)
	case "crisp.send_text_message":
		sessionID, err := providers.ProviderInputString(req.Input, "sessionId")
		if err != nil {
			return nil, err
		}
		content, err := providers.ProviderInputString(req.Input, "content")
		if err != nil {
			return nil, err
		}
		origin := "chat"
		if value, ok := req.Input["origin"]; ok && value != nil {
			text, ok := value.(string)
			if !ok || (text != "chat" && text != "email") {
				return nil, contract.Errorf(contract.ErrInvalidInput, "origin must be chat or email.")
			}
			origin = text
		}
		call.Method = http.MethodPost
		call.URL = strings.TrimRight(e.baseURL, "/") + websitePath + "/conversation/" + providers.JSEncode(sessionID) + "/message"
		call.Body = map[string]any{"type": "text", "from": "operator", "origin": origin, "content": content}
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "Crisp returned invalid JSON")
	}
	envelope, ok := payload.(map[string]any)
	if !ok {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "Crisp response payload must be an object")
	}
	reason, _ := envelope["reason"].(string)
	if status < 200 || status >= 300 || envelope["error"] == true {
		message := providers.ProviderRedactKey(strings.TrimSpace(reason), secret)
		return nil, providers.ProviderStatusError(status, message)
	}

	data, _ := envelope["data"].(map[string]any)
	switch req.ActionID {
	case "crisp.get_website":
		if data == nil {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "Crisp website response must be an object")
		}
		website := map[string]any{
			"websiteId": crispString(data["website_id"], credential.WebsiteID),
			"logo":      crispNullableString(data["logo"]),
			"raw":       data,
		}
		crispCopyFields(website, data, map[string]string{
			"name": "name", "domain": "domain", "verified": "verified", "institutional": "institutional",
		})
		return map[string]any{"website": website}, nil
	case "crisp.get_conversation":
		return map[string]any{"conversation": crispNormalizeConversation(data)}, nil
	case "crisp.list_conversations":
		items, ok := envelope["data"].([]any)
		if !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "Crisp response data must be an array")
		}
		conversations := make([]any, 0, len(items))
		for _, item := range items {
			conversations = append(conversations, crispNormalizeConversation(item))
		}
		return map[string]any{"conversations": conversations}, nil
	case "crisp.list_conversation_messages":
		items, ok := envelope["data"].([]any)
		if !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "Crisp response data must be an array")
		}
		messages := make([]any, 0, len(items))
		for _, item := range items {
			message, ok := item.(map[string]any)
			if !ok {
				return nil, providers.ProviderStatusError(http.StatusBadGateway, "Crisp message response must be an object")
			}
			normalized := map[string]any{
				"content": message["content"],
				"raw":     message,
			}
			crispCopyFields(normalized, message, map[string]string{
				"session_id": "sessionId", "website_id": "websiteId", "type": "type",
				"from": "from", "origin": "origin", "fingerprint": "fingerprint", "timestamp": "timestamp",
			})
			if user, ok := message["user"].(map[string]any); ok {
				normalizedUser := map[string]any{}
				crispCopyFields(normalizedUser, user, map[string]string{"user_id": "userId", "nickname": "nickname"})
				if len(normalizedUser) > 0 {
					normalized["user"] = normalizedUser
				}
			}
			messages = append(messages, normalized)
		}
		return map[string]any{"messages": messages}, nil
	default:
		result := map[string]any{"reason": crispString(reason, "dispatched")}
		if data != nil {
			if fingerprint, ok := data["fingerprint"].(float64); ok {
				result["fingerprint"] = fingerprint
			}
		}
		return result, nil
	}
}

func crispSetQuery(query url.Values, name string, value any) {
	if value == nil {
		return
	}
	switch typed := value.(type) {
	case string:
		if strings.TrimSpace(typed) != "" {
			query.Set(name, typed)
		}
	case float64:
		query.Set(name, strconv.FormatFloat(typed, 'f', -1, 64))
	case int:
		query.Set(name, strconv.Itoa(typed))
	}
}

func crispQuerySuffix(query url.Values) string {
	if len(query) == 0 {
		return ""
	}
	return "?" + query.Encode()
}

func crispNormalizeConversation(value any) map[string]any {
	conversation, ok := value.(map[string]any)
	if !ok {
		return map[string]any{"raw": value}
	}
	normalized := map[string]any{"lastMessage": crispNullableString(conversation["last_message"]), "raw": conversation}
	crispCopyFields(normalized, conversation, map[string]string{
		"session_id": "sessionId", "website_id": "websiteId", "state": "state",
		"status": "status", "created_at": "createdAt", "updated_at": "updatedAt",
	})
	if meta, ok := conversation["meta"].(map[string]any); ok {
		normalized["visitor"] = map[string]any{
			"nickname": crispNullableString(meta["nickname"]),
			"email":    crispNullableString(meta["email"]),
		}
	}
	if unread, ok := conversation["unread"].(map[string]any); ok {
		counters := map[string]any{}
		crispCopyFields(counters, unread, map[string]string{"operator": "operator", "visitor": "visitor"})
		normalized["unread"] = counters
	}
	return normalized
}

func crispCopyFields(target, source map[string]any, mapping map[string]string) {
	for from, to := range mapping {
		if value, ok := source[from]; ok && value != nil {
			target[to] = value
		}
	}
}

func crispString(value any, fallback string) string {
	if text, ok := value.(string); ok && strings.TrimSpace(text) != "" {
		return text
	}
	return fallback
}

func crispNullableString(value any) any {
	if text, ok := value.(string); ok {
		return text
	}
	return nil
}
