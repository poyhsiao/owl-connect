package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const getnoteBaseURL = "https://openapi.biji.com"

type getnoteCredential struct {
	APIKey   string `json:"apiKey"`
	ClientID string `json:"clientId"`
}

type getnoteRoute struct {
	method    string
	path      string
	queryKeys []string
	bodyKeys  []string
}

var getnoteRoutes = map[string]getnoteRoute{
	"getnote.get_save_task":                    {http.MethodPost, "/open/api/v1/resource/note/task/progress", nil, []string{"taskId:task_id"}},
	"getnote.list_notes":                       {http.MethodGet, "/open/api/v1/resource/note/list", []string{"cursor"}, nil},
	"getnote.get_note":                         {http.MethodGet, "/open/api/v1/resource/note/detail", []string{"noteId:id", "imageQuality:image_quality"}, nil},
	"getnote.update_note":                      {http.MethodPost, "/open/api/v1/resource/note/update", nil, []string{"noteId:note_id", "title", "content", "tags"}},
	"getnote.delete_note":                      {http.MethodPost, "/open/api/v1/resource/note/delete", nil, []string{"noteId:note_id"}},
	"getnote.share_note":                       {http.MethodPost, "/open/api/v1/resource/note/sharing", nil, []string{"noteId:note_id", "excludeAudio:share_exclude_audio"}},
	"getnote.add_note_tags":                    {http.MethodPost, "/open/api/v1/resource/note/tags/add", nil, []string{"noteId:note_id", "tags"}},
	"getnote.remove_note_tag":                  {http.MethodPost, "/open/api/v1/resource/note/tags/delete", nil, []string{"noteId:note_id", "tagId:tag_id"}},
	"getnote.search_notes":                     {http.MethodPost, "/open/api/v1/resource/recall", nil, []string{"topicId:topic_id", "query", "topK:top_k"}},
	"getnote.list_knowledge_bases":             {http.MethodGet, "/open/api/v1/resource/knowledge/list", []string{"page"}, nil},
	"getnote.list_subscribed_knowledge_bases":  {http.MethodGet, "/open/api/v1/resource/knowledge/subscribe/list", []string{"page"}, nil},
	"getnote.create_knowledge_base":            {http.MethodPost, "/open/api/v1/resource/knowledge/create", nil, []string{"name", "description"}},
	"getnote.list_knowledge_base_notes":        {http.MethodGet, "/open/api/v1/resource/knowledge/notes", []string{"topicId:topic_id", "page"}, nil},
	"getnote.add_notes_to_knowledge_base":      {http.MethodPost, "/open/api/v1/resource/knowledge/note/batch-add", nil, []string{"topicId:topic_id", "noteIds:note_ids"}},
	"getnote.remove_notes_from_knowledge_base": {http.MethodPost, "/open/api/v1/resource/knowledge/note/remove", nil, []string{"topicId:topic_id", "noteIds:note_ids"}},
	"getnote.list_knowledge_base_bloggers":     {http.MethodGet, "/open/api/v1/resource/knowledge/bloggers", []string{"topicId:topic_id", "page"}, nil},
	"getnote.list_blogger_contents":            {http.MethodGet, "/open/api/v1/resource/knowledge/blogger/contents", []string{"topicId:topic_id", "followId:follow_id", "page"}, nil},
	"getnote.get_blogger_content":              {http.MethodGet, "/open/api/v1/resource/knowledge/blogger/content/detail", []string{"topicId:topic_id", "postId:post_id"}, nil},
	"getnote.list_knowledge_base_lives":        {http.MethodGet, "/open/api/v1/resource/knowledge/lives", []string{"topicId:topic_id", "page"}, nil},
	"getnote.get_live_detail":                  {http.MethodGet, "/open/api/v1/resource/knowledge/live/detail", []string{"topicId:topic_id", "liveId:live_id"}, nil},
	"getnote.follow_live":                      {http.MethodPost, "/open/api/v1/resource/knowledge/live/follow", nil, []string{"topicId:topic_id", "link", "platform"}},
}

var getnoteRequired = map[string][]string{
	"getnote.get_save_task":                    {"taskId"},
	"getnote.get_note":                         {"noteId"},
	"getnote.delete_note":                      {"noteId"},
	"getnote.share_note":                       {"noteId"},
	"getnote.add_note_tags":                    {"noteId"},
	"getnote.remove_note_tag":                  {"noteId", "tagId"},
	"getnote.search_notes":                     {"query"},
	"getnote.create_knowledge_base":            {"name"},
	"getnote.list_knowledge_base_notes":        {"topicId"},
	"getnote.add_notes_to_knowledge_base":      {"topicId"},
	"getnote.remove_notes_from_knowledge_base": {"topicId"},
	"getnote.list_knowledge_base_bloggers":     {"topicId"},
	"getnote.list_blogger_contents":            {"topicId", "followId"},
	"getnote.get_blogger_content":              {"topicId", "postId"},
	"getnote.list_knowledge_base_lives":        {"topicId"},
	"getnote.get_live_detail":                  {"topicId", "liveId"},
	"getnote.follow_live":                      {"topicId", "link"},
}

type getnoteExecutor struct {
	client  *http.Client
	baseURL string
}

func NewGetnoteExecutor() *getnoteExecutor {
	return &getnoteExecutor{client: http.DefaultClient, baseURL: getnoteBaseURL}
}

func (e *getnoteExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var cred getnoteCredential
	if strings.TrimSpace(req.Credentials) == "" || json.Unmarshal([]byte(req.Credentials), &cred) != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Getnote Connection credential needs apiKey and clientId.")
	}
	cred.APIKey = strings.TrimSpace(cred.APIKey)
	cred.ClientID = strings.TrimSpace(cred.ClientID)
	if cred.APIKey == "" || cred.ClientID == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Getnote Connection credential needs apiKey and clientId.")
	}
	action := req.ActionID
	route, ok := getnoteRoutes[action]
	if action == "getnote.save_note" {
		route = getnoteRoute{method: http.MethodPost, path: "/open/api/v1/resource/note/save"}
	} else if action == "getnote.list_note_tags" {
		route = getnoteRoute{method: http.MethodGet, path: "/open/api/v1/resource/note/detail", queryKeys: []string{"noteId:id"}}
	} else if action == "getnote.search_notes" && providers.ProviderOptionalString(req.Input, "topicId") != "" {
		route.path = "/open/api/v1/resource/recall/knowledge"
	} else if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %q is not supported by getnote.", req.ActionID)
	}
	for _, field := range getnoteRequired[action] {
		if _, err := providers.ProviderInputString(req.Input, field); err != nil {
			return nil, err
		}
	}
	if action == "getnote.update_note" {
		if req.Input["title"] == nil && req.Input["content"] == nil && req.Input["tags"] == nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "at least one of title, content, or tags is required.")
		}
	}
	query := url.Values{}
	body := map[string]any{}
	for _, spec := range route.queryKeys {
		parts := strings.SplitN(spec, ":", 2)
		inputKey, queryKey := parts[0], parts[0]
		if len(parts) == 2 {
			queryKey = parts[1]
		}
		if value := getnoteValue(req.Input, inputKey); value != "" {
			query.Set(queryKey, value)
		}
	}
	for _, spec := range route.bodyKeys {
		parts := strings.SplitN(spec, ":", 2)
		inputKey, bodyKey := parts[0], parts[0]
		if len(parts) == 2 {
			bodyKey = parts[1]
		}
		if value, exists := req.Input[inputKey]; exists && value != nil && value != "" {
			body[bodyKey] = value
		}
	}
	if action == "getnote.save_note" {
		noteType := providers.ProviderOptionalString(req.Input, "noteType")
		if noteType == "" {
			if providers.ProviderOptionalString(req.Input, "linkUrl") != "" {
				noteType = "link"
			} else if v, ok := req.Input["imageUrls"].([]any); ok && len(v) > 0 {
				noteType = "img_text"
			} else {
				noteType = "text"
			}
		}
		if noteType == "link" && providers.ProviderOptionalString(req.Input, "linkUrl") == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "linkUrl is required when noteType is link.")
		}
		if noteType == "img_text" {
			if v, ok := req.Input["imageUrls"].([]any); !ok || len(v) == 0 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "imageUrls is required when noteType is img_text.")
			}
		}
		body = getnoteCompact(map[string]any{
			"note_type": noteType, "title": req.Input["title"], "content": req.Input["content"],
			"tags": req.Input["tags"], "parent_id": req.Input["parentId"], "link_url": req.Input["linkUrl"],
			"image_urls": req.Input["imageUrls"], "topic_id": req.Input["topicId"],
		})
	}
	headers := map[string]string{"accept": "application/json", "authorization": cred.APIKey, "x-client-id": cred.ClientID}
	method := route.method
	if method == http.MethodPost {
		headers["content-type"] = "application/json"
	}
	requestURL := e.baseURL + route.path
	if len(query) > 0 {
		requestURL += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: requestURL, Headers: headers, Body: body,
	})
	redact := func(err error) error {
		return providers.ProviderRedactError(providers.ProviderRedactError(err, cred.APIKey), cred.ClientID)
	}
	if err != nil {
		return nil, redact(err)
	}
	payload, decodeErr := providers.ProviderJSONObject(raw, "Getnote")
	if decodeErr != nil {
		return nil, redact(decodeErr)
	}
	if status < 200 || status >= 300 || payload["success"] == false {
		return nil, redact(getnoteError(status, payload))
	}
	data, _ := payload["data"].(map[string]any)
	if data == nil {
		data = map[string]any{}
	}
	out := map[string]any{"success": payload["success"] != false, "raw": data}
	for key, value := range data {
		if key != "raw" {
			out[key] = value
		}
	}
	return out, nil
}

func getnoteValue(input map[string]any, key string) string {
	switch typed := input[key].(type) {
	case string:
		return typed
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(typed)
	default:
		return ""
	}
}

func getnoteCompact(fields map[string]any) map[string]any {
	out := make(map[string]any, len(fields))
	for key, value := range fields {
		if value == nil || value == "" {
			continue
		}
		if items, ok := value.([]any); ok && len(items) == 0 {
			continue
		}
		out[key] = value
	}
	return out
}

func getnoteError(status int, payload map[string]any) error {
	message := "Getnote request failed"
	if errObject, ok := payload["error"].(map[string]any); ok {
		if text, ok := errObject["message"].(string); ok && strings.TrimSpace(text) != "" {
			message = strings.TrimSpace(text)
		}
	}
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	}
	return providers.ProviderStatusError(status, message)
}
