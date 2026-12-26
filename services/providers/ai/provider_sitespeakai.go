package ai

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const sitespeakaiAPIBaseURL = "https://api.sitespeak.ai/v1"

type sitespeakaiExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSitespeakaiExecutor() *sitespeakaiExecutor {
	return &sitespeakaiExecutor{client: http.DefaultClient, baseURL: sitespeakaiAPIBaseURL}
}

func (e *sitespeakaiExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	secret, err := providers.ParseAPIKeyCredential(req.Credentials, "SiteSpeakAI")
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	base := strings.TrimRight(e.baseURL, "/")

	var method, path string
	var query url.Values
	var body map[string]any
	var transform func(any) (any, error)

	chatbotID := func() (string, error) {
		id, err := providers.ProviderInputString(input, "chatbot_id")
		if err != nil {
			return "", err
		}
		return providers.JSEncode(strings.TrimSpace(id)), nil
	}
	arrayFamily := func(suffix, key string) {
		method = http.MethodGet
		transform = func(payload any) (any, error) {
			items, ok := payload.([]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "SiteSpeakAI %s response must be an array.", suffix)
			}
			return map[string]any{key: items}, nil
		}
	}

	switch req.ActionID {
	case "sitespeakai.get_current_user":
		method, path = http.MethodGet, "/me"
		transform = func(payload any) (any, error) {
			object, ok := payload.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "SiteSpeakAI /me response is invalid.")
			}
			user, ok := object["user"].(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "SiteSpeakAI user is invalid.")
			}
			return map[string]any{"user": user}, nil
		}
	case "sitespeakai.list_chatbots":
		method, path = http.MethodGet, "/me/chatbots"
		arrayFamily("chatbots", "chatbots")
	case "sitespeakai.get_chatbot":
		id, err := chatbotID()
		if err != nil {
			return nil, err
		}
		method, path = http.MethodGet, "/"+id
		transform = func(payload any) (any, error) {
			object, ok := payload.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "SiteSpeakAI chatbot is invalid.")
			}
			return map[string]any{"chatbot": object}, nil
		}
	case "sitespeakai.list_sources", "sitespeakai.list_suggested_messages", "sitespeakai.list_leads", "sitespeakai.list_updated_answers":
		id, err := chatbotID()
		if err != nil {
			return nil, err
		}
		suffix, key := "sources", "sources"
		switch req.ActionID {
		case "sitespeakai.list_suggested_messages":
			suffix, key = "prompts", "prompts"
		case "sitespeakai.list_leads":
			suffix, key = "leads", "leads"
		case "sitespeakai.list_updated_answers":
			suffix, key = "finetunes", "finetunes"
		}
		path = "/" + id + "/" + suffix
		arrayFamily(suffix, key)
	case "sitespeakai.list_conversations":
		id, err := chatbotID()
		if err != nil {
			return nil, err
		}
		path = "/" + id + "/conversations"
		query = url.Values{}
		if value := providers.ProviderOptionalString(input, "conversation_id"); value != "" {
			query.Set("conversation_id", value)
		}
		if value, ok, err := providers.OptionalBool(input, "include_deleted"); err != nil {
			return nil, err
		} else if ok {
			query.Set("include_deleted", providers.ProviderStringValue(value))
		}
		if value, ok, err := providers.OptionalBool(input, "include_sources"); err != nil {
			return nil, err
		} else if ok {
			query.Set("include_sources", providers.ProviderStringValue(value))
		}
		if value, ok, err := providers.ProviderOptionalInt(input, "limit"); err != nil {
			return nil, err
		} else if ok {
			query.Set("limit", providers.ProviderStringValue(value))
		}
		if value := providers.ProviderOptionalString(input, "order"); value != "" {
			query.Set("order", value)
		}
		arrayFamily("conversations", "conversations")
	case "sitespeakai.query_chatbot":
		id, err := chatbotID()
		if err != nil {
			return nil, err
		}
		prompt, err := providers.ProviderInputString(input, "prompt")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/"+id+"/query"
		body = providers.ProviderPickMap(input, "conversation_id", "format")
		body["prompt"] = prompt
	case "sitespeakai.upsert_updated_answer":
		id, err := chatbotID()
		if err != nil {
			return nil, err
		}
		question, err := providers.ProviderInputString(input, "question")
		if err != nil {
			return nil, err
		}
		answer, err := providers.ProviderInputString(input, "suggested_answer")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/"+id+"/finetunes"
		body = map[string]any{"question": question, "suggested_answer": answer}
	case "sitespeakai.delete_updated_answer":
		id, err := chatbotID()
		if err != nil {
			return nil, err
		}
		finetuneID, err := providers.ProviderInputString(input, "finetune_id")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodDelete, "/"+id+"/finetunes/"+providers.JSEncode(strings.TrimSpace(finetuneID))
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := base + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{
		"accept":        "application/json",
		"Authorization": "Bearer " + secret,
		"user-agent":    providers.ProviderUserAgent,
	}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status >= 400 {
		return nil, providers.ProviderUpstreamError(raw, status, secret, "SiteSpeakAI")
	}
	if method == http.MethodDelete && strings.TrimSpace(string(raw)) == "" {
		return map[string]any{"success": true}, nil
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if transform != nil {
		out, err := transform(payload)
		return out, providers.ProviderRedactError(err, secret)
	}
	return payload, nil
}
