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

const honeycombDefaultBaseURL = "https://api.honeycomb.io"

var honeycombAllowedOrigins = map[string]bool{
	"https://api.honeycomb.io":     true,
	"https://api.eu1.honeycomb.io": true,
}

type honeycombExecutor struct {
	client  *http.Client
	baseURL string // test override
}

func NewHoneycombExecutor() *honeycombExecutor {
	return &honeycombExecutor{client: http.DefaultClient}
}

func (e *honeycombExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Honeycomb", providers.APIKeyHeader("X-Honeycomb-Team", ""))
	if err != nil {
		return nil, err
	}
	baseURL := honeycombBaseURL(req.Credentials, e.baseURL)
	if baseURL == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Honeycomb Connection apiBaseUrl must be an official Honeycomb API URL.")
	}

	action := strings.TrimPrefix(req.ActionID, "honeycomb.")
	method := "GET"
	var path string
	var body any
	switch action {
	case "get_auth":
		path = "/1/auth"
	case "list_datasets":
		path = "/1/datasets"
	case "get_dataset":
		slug, err := providers.ProviderInputString(req.Input, "datasetSlug")
		if err != nil {
			return nil, err
		}
		path = "/1/datasets/" + providers.JSEncode(slug)
	case "list_markers":
		slug, err := providers.ProviderInputString(req.Input, "datasetSlug")
		if err != nil {
			return nil, err
		}
		path = "/1/markers/" + providers.JSEncode(slug)
	case "create_marker":
		method = "POST"
		slug, err := providers.ProviderInputString(req.Input, "datasetSlug")
		if err != nil {
			return nil, err
		}
		message, err := providers.ProviderInputString(req.Input, "message")
		if err != nil {
			return nil, err
		}
		markerType, err := providers.ProviderInputString(req.Input, "type")
		if err != nil {
			return nil, err
		}
		path = "/1/markers/" + providers.JSEncode(slug)
		payload := map[string]any{"message": message, "type": markerType}
		if value, ok, err := providers.ProviderOptionalNumber(req.Input, "startTime"); err != nil {
			return nil, err
		} else if ok {
			payload["start_time"] = value
		}
		if value, ok, err := providers.ProviderOptionalNumber(req.Input, "endTime"); err != nil {
			return nil, err
		} else if ok {
			payload["end_time"] = value
		}
		if value := providers.ProviderOptionalString(req.Input, "url"); value != "" {
			payload["url"] = value
		}
		body = payload
	case "list_boards":
		path = "/1/boards"
	case "get_board":
		id, err := providers.ProviderInputString(req.Input, "boardId")
		if err != nil {
			return nil, err
		}
		path = "/1/boards/" + providers.JSEncode(id)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	payload, err := providers.APIKeyCall(ctx, e.client, "Honeycomb", auth, secret, providers.ProviderCall{
		Method: method,
		URL:    baseURL + path,
		Body:   body,
	})
	if err != nil {
		return nil, err
	}

	switch action {
	case "list_datasets", "list_markers", "list_boards":
		items, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Honeycomb response must be an array.")
		}
		key := map[string]string{"list_datasets": "datasets", "list_markers": "markers", "list_boards": "boards"}[action]
		return map[string]any{key: honeycombNormalizeArray(items)}, nil
	case "get_auth":
		object, _ := payload.(map[string]any)
		if object == nil {
			object = map[string]any{}
		}
		environment := honeycombObject(object, "environment")
		team := honeycombObject(object, "team")
		return map[string]any{"authorization": map[string]any{
			"id": honeycombString(object, "id"), "type": honeycombString(object, "type"),
			"apiKeyAccess": honeycombObject(object, "api_key_access"),
			"environment":  map[string]any{"name": honeycombString(environment, "name"), "slug": honeycombString(environment, "slug")},
			"team":         map[string]any{"name": honeycombString(team, "name"), "slug": honeycombString(team, "slug")},
			"raw":          object,
		}}, nil
	default:
		object, _ := payload.(map[string]any)
		if object == nil {
			object = map[string]any{}
		}
		key := map[string]string{
			"get_dataset": "dataset", "create_marker": "marker", "get_board": "board",
		}[action]
		return map[string]any{key: honeycombNormalizeObject(action, object)}, nil
	}
}

func honeycombBaseURL(credentials, override string) string {
	if override != "" {
		return override
	}
	var raw struct {
		Base     string            `json:"apiBaseUrl"`
		Values   map[string]string `json:"values"`
		Metadata map[string]string `json:"metadata"`
	}
	_ = json.Unmarshal([]byte(credentials), &raw)
	base := raw.Base
	if base == "" {
		base = raw.Values["apiBaseUrl"]
	}
	if base == "" {
		base = raw.Metadata["apiBaseUrl"]
	}
	if strings.TrimSpace(base) == "" {
		return honeycombDefaultBaseURL
	}
	parsed, err := url.Parse(strings.TrimSpace(base))
	if err != nil || !honeycombAllowedOrigins[parsed.Scheme+"://"+parsed.Host] {
		return ""
	}

	return parsed.Scheme + "://" + parsed.Host
}

func honeycombObject(object map[string]any, key string) map[string]any {
	nested, _ := object[key].(map[string]any)
	if nested == nil {
		return map[string]any{}
	}

	return nested
}

func honeycombString(object map[string]any, key string) string {
	value, _ := object[key].(string)
	return value
}

func honeycombNormalizeArray(items []any) []any {
	out := make([]any, 0, len(items))
	for _, item := range items {
		object, ok := item.(map[string]any)
		if !ok {
			object = map[string]any{}
		}
		out = append(out, object)
	}

	return out
}

func honeycombNormalizeObject(action string, object map[string]any) any {
	switch action {
	case "get_dataset":
		return map[string]any{
			"name": honeycombString(object, "name"), "slug": object["slug"],
			"description": object["description"], "expandJsonDepth": object["expand_json_depth"],
			"regularColumnsCount": object["regular_columns_count"], "createdAt": object["created_at"],
			"lastWrittenAt": object["last_written_at"], "raw": object,
		}
	case "create_marker":
		return map[string]any{
			"id": object["id"], "message": object["message"], "type": object["type"],
			"startTime": object["start_time"], "endTime": object["end_time"], "url": object["url"],
			"color": object["color"], "createdAt": object["created_at"], "updatedAt": object["updated_at"],
			"raw": object,
		}
	default:
		links := honeycombObject(object, "links")
		tags := []any{}
		if items, ok := object["tags"].([]any); ok {
			for _, item := range items {
				if _, ok := item.(map[string]any); ok {
					tags = append(tags, item)
				}
			}
		}
		return map[string]any{
			"id": object["id"], "name": honeycombString(object, "name"),
			"description": object["description"], "type": object["type"],
			"boardUrl": links["board_url"], "tags": tags, "raw": object,
		}
	}
}
