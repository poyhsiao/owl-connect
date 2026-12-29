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

const notionAPIBaseURL = "https://api.notion.com/v1"

type NotionRoute struct {
	Method        string
	Path          string
	PathKeys      []string
	PathMap       map[string]string
	Query         []string
	QueryMap      map[string]string
	FixedQuery    map[string]string
	Body          []string
	BodyMap       map[string]string
	FixedBody     map[string]any
	BodyObject    string
	ExtraRequired []string
	OutputKey     string
	QueryJSON     []string
	QueryCSV      []string
	BodyCSV       []string
}

var notionRequiredFields = map[string][]string{
	"notion.append_block":               []string{"pageId", "text"},
	"notion.append_block_children":      []string{"blockId", "children"},
	"notion.create_comment":             []string{"rich_text"},
	"notion.create_data_source":         []string{"parent", "properties"},
	"notion.create_database":            []string{"parent"},
	"notion.create_page":                nil,
	"notion.delete_block":               []string{"blockId"},
	"notion.get_current_user":           nil,
	"notion.get_page":                   []string{"pageId"},
	"notion.list_block_children":        []string{"blockId"},
	"notion.list_comments":              []string{"blockId"},
	"notion.list_data_source_templates": []string{"dataSourceId"},
	"notion.list_users":                 nil,
	"notion.list_views":                 nil,
	"notion.move_page":                  []string{"pageId", "parent"},
	"notion.query_data_source":          []string{"dataSourceId"},
	"notion.retrieve_block":             []string{"blockId"},
	"notion.retrieve_data_source":       []string{"dataSourceId"},
	"notion.retrieve_database":          []string{"databaseId"},
	"notion.retrieve_page":              []string{"pageId"},
	"notion.retrieve_page_markdown":     []string{"pageId"},
	"notion.retrieve_page_property":     []string{"pageId", "propertyId"},
	"notion.retrieve_user":              []string{"userId"},
	"notion.retrieve_view":              []string{"viewId"},
	"notion.search":                     []string{"query"},
	"notion.update_block":               []string{"blockId"},
	"notion.update_data_source":         []string{"dataSourceId"},
	"notion.update_database":            []string{"databaseId"},
	"notion.update_page":                []string{"pageId"},
	"notion.update_page_markdown":       []string{"pageId", "type"},
	"notion.update_view":                []string{"viewId"},
}

var notionRoutes = map[string]NotionRoute{
	"notion.append_block": {
		Method: "PATCH",
		Path:   "/blocks/{pageId}/children",
		PathMap: map[string]string{
			"pageId": "pageId",
		},
	},
	"notion.append_block_children": {
		Method: "PATCH",
		Path:   "/blocks/{blockId}/children",
		PathMap: map[string]string{
			"blockId": "blockId",
		},
	},
	"notion.create_comment": {
		Method: "POST",
		Path:   "/comments",
	},
	"notion.create_data_source": {
		Method: "POST",
		Path:   "/data_sources",
	},
	"notion.create_database": {
		Method: "POST",
		Path:   "/databases",
	},
	"notion.create_page": {
		Method: "POST",
		Path:   "/pages",
	},
	"notion.delete_block": {
		Method: "DELETE",
		Path:   "/blocks/{blockId}",
		PathMap: map[string]string{
			"blockId": "blockId",
		},
	},
	"notion.get_current_user": {
		Method: "GET",
		Path:   "/users/me",
	},
	"notion.get_page": {
		Method: "GET",
		Path:   "/pages/{pageId}",
		PathMap: map[string]string{
			"pageId": "pageId",
		},
	},
	"notion.list_block_children": {
		Method: "GET",
		Path:   "/blocks/{blockId}/children",
		PathMap: map[string]string{
			"blockId": "blockId",
		},
		QueryMap: map[string]string{
			"page_size":    "pageSize",
			"start_cursor": "startCursor",
		},
	},
	"notion.list_comments": {
		Method: "GET",
		Path:   "/comments",
		QueryMap: map[string]string{
			"block_id":     "blockId",
			"page_size":    "pageSize",
			"start_cursor": "startCursor",
		},
	},
	"notion.list_data_source_templates": {
		Method: "GET",
		Path:   "/data_sources/{dataSourceId}/templates",
		PathMap: map[string]string{
			"dataSourceId": "dataSourceId",
		},
		QueryMap: map[string]string{
			"page_size":    "pageSize",
			"start_cursor": "startCursor",
		},
	},
	"notion.list_users": {
		Method: "GET",
		Path:   "/users",
		QueryMap: map[string]string{
			"page_size":    "pageSize",
			"start_cursor": "startCursor",
		},
	},
	"notion.list_views": {
		Method: "GET",
		Path:   "/views",
		QueryMap: map[string]string{
			"data_source_id": "dataSourceId",
			"database_id":    "databaseId",
			"page_size":      "pageSize",
			"start_cursor":   "startCursor",
		},
	},
	"notion.move_page": {
		Method: "POST",
		Path:   "/pages/{pageId}/move",
		PathMap: map[string]string{
			"pageId": "pageId",
		},
	},
	"notion.query_data_source": {
		Method: "POST",
		Path:   "/data_sources/{dataSourceId}/query",
		PathMap: map[string]string{
			"dataSourceId": "dataSourceId",
		},
	},
	"notion.retrieve_block": {
		Method: "GET",
		Path:   "/blocks/{blockId}",
		PathMap: map[string]string{
			"blockId": "blockId",
		},
	},
	"notion.retrieve_data_source": {
		Method: "GET",
		Path:   "/data_sources/{dataSourceId}",
		PathMap: map[string]string{
			"dataSourceId": "dataSourceId",
		},
	},
	"notion.retrieve_database": {
		Method: "GET",
		Path:   "/databases/{databaseId}",
		PathMap: map[string]string{
			"databaseId": "databaseId",
		},
	},
	"notion.retrieve_page": {
		Method: "GET",
		Path:   "/pages/{pageId}",
		PathMap: map[string]string{
			"pageId": "pageId",
		},
	},
	"notion.retrieve_page_markdown": {
		Method: "GET",
		Path:   "/pages/{pageId}/markdown",
		PathMap: map[string]string{
			"pageId": "pageId",
		},
		QueryMap: map[string]string{
			"include_transcript": "includeTranscript",
		},
	},
	"notion.retrieve_page_property": {
		Method: "GET",
		Path:   "/pages/{pageId}/properties/{propertyId}",
		PathMap: map[string]string{
			"pageId":     "pageId",
			"propertyId": "propertyId",
		},
		QueryMap: map[string]string{
			"page_size":    "pageSize",
			"start_cursor": "startCursor",
		},
	},
	"notion.retrieve_user": {
		Method: "GET",
		Path:   "/users/{userId}",
		PathMap: map[string]string{
			"userId": "userId",
		},
	},
	"notion.retrieve_view": {
		Method: "GET",
		Path:   "/views/{viewId}",
		PathMap: map[string]string{
			"viewId": "viewId",
		},
	},
	"notion.search": {
		Method: "POST",
		Path:   "/search",
	},
	"notion.update_block": {
		Method: "PATCH",
		Path:   "/blocks/{blockId}",
		PathMap: map[string]string{
			"blockId": "blockId",
		},
	},
	"notion.update_data_source": {
		Method: "PATCH",
		Path:   "/data_sources/{dataSourceId}",
		PathMap: map[string]string{
			"dataSourceId": "dataSourceId",
		},
	},
	"notion.update_database": {
		Method: "PATCH",
		Path:   "/databases/{databaseId}",
		PathMap: map[string]string{
			"databaseId": "databaseId",
		},
	},
	"notion.update_page": {
		Method: "PATCH",
		Path:   "/pages/{pageId}",
		PathMap: map[string]string{
			"pageId": "pageId",
		},
	},
	"notion.update_page_markdown": {
		Method: "PATCH",
		Path:   "/pages/{pageId}/markdown",
		PathMap: map[string]string{
			"pageId": "pageId",
		},
	},
	"notion.update_view": {
		Method: "PATCH",
		Path:   "/views/{viewId}",
		PathMap: map[string]string{
			"viewId": "viewId",
		},
	},
}

type NotionExecutor struct {
	client  *http.Client
	baseURL string
}

func NewNotionExecutor() *NotionExecutor {
	return &NotionExecutor{client: http.DefaultClient, baseURL: notionAPIBaseURL}
}

func (e *NotionExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := notionRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, tokenType, oauthValues, err := providers.ProviderOAuthCredential(req.Credentials, "Notion")
	if err != nil {
		return nil, err
	}
	_, _ = tokenType, oauthValues

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range notionRequiredFields[req.ActionID] {
		if err := notionRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := notionRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := notionPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := notionPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+segment+"}", value)
	}
	query := url.Values{}
	for key, value := range route.FixedQuery {
		query.Set(key, value)
	}
	for _, key := range route.Query {
		if value, ok := input[key]; ok && value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	for key, field := range route.QueryMap {
		if value, ok := input[field]; ok && value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	for _, key := range route.QueryJSON {
		if value, ok := input[key]; ok && value != nil {
			encoded, err := json.Marshal(value)
			if err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be JSON-serializable.", key)
			}
			query.Set(key, string(encoded))
		}
	}
	if req.ActionID == "notion.query_data_source" {
		if items, ok := input["filterProperties"].([]any); ok {
			for _, item := range items {
				if value := strings.TrimSpace(providers.ProviderStringValue(item)); value != "" {
					query.Add("filter_properties[]", value)
				}
			}
		}
	}

	for _, key := range route.QueryCSV {
		if value, ok := input[key]; ok && value != nil {
			if items, ok := value.([]any); ok {
				parts := make([]string, 0, len(items))
				for _, item := range items {
					parts = append(parts, providers.ProviderStringValue(item))
				}
				query.Set(key, strings.Join(parts, ","))
			} else {
				query.Set(key, providers.ProviderStringValue(value))
			}
		}
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	method := route.Method
	if method == "" {
		method = http.MethodGet
	}
	headers := map[string]string{"accept": "application/json", "authorization": tokenType + " " + secret}
	headers["notion-version"] = "2026-03-11"

	body, err := notionBody(req.ActionID, input)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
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
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(notionStatusError(status, providers.ProviderJSONErrorMessage(raw, "message", "error", "detail", "error_description", "title")), secret)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Notion"+" returned invalid JSON."), secret)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "Notion"+" returned invalid JSON."), secret)
		}
		payload = record[route.OutputKey]
	}
	if record, ok := payload.(map[string]any); ok {
		if _, hasOK := record["ok"]; !hasOK {
			switch req.ActionID {
			case "notion.get_page":
				children, err := notionFetch(ctx, e, headers, "/blocks/"+providers.ProviderStringValue(input["pageId"])+"/children", secret)
				if err != nil {
					return nil, err
				}
				payload = map[string]any{"page": payload, "block_children": children}
			case "notion.retrieve_page_markdown":
				pageID := providers.ProviderStringValue(input["pageId"])
				info, err := notionFetch(ctx, e, headers, "/pages/"+pageID, secret)
				if err != nil {
					return nil, err
				}
				lastEdited, _ := info.(map[string]any)["last_edited_time"].(string)
				markdown, _ := record["markdown"].(string)
				truncated, _ := record["truncated"].(bool)
				unknown, _ := record["unknown_block_ids"].([]any)
				if unknown == nil {
					unknown = []any{}
				}
				payload = map[string]any{"markdown": markdown, "truncated": truncated, "unknown_block_ids": unknown, "pageId": pageID, "lastEditedTime": lastEdited}
			}
		}
	}

	if payload == nil {
		return map[string]any{}, nil
	}
	return payload, nil
}

func notionBuildBody(input map[string]any, route NotionRoute, secret string) (any, error) {
	var payload map[string]any
	if route.BodyObject != "" {
		value, ok := input[route.BodyObject].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an object.", route.BodyObject)
		}
		payload = map[string]any{}
		for k, v := range value {
			payload[k] = v
		}
	} else {
		payload = map[string]any{}
	}
	for key, value := range route.FixedBody {
		payload[key] = value
	}
	for _, key := range route.Body {
		if value, ok := input[key]; ok && value != nil {
			payload[key] = value
		}
	}
	for key, field := range route.BodyMap {
		if value, ok := input[field]; ok && value != nil {
			payload[key] = value
		}
	}
	for _, key := range route.BodyCSV {
		if value, ok := payload[key].([]any); ok {
			parts := make([]string, 0, len(value))
			for _, item := range value {
				parts = append(parts, providers.ProviderStringValue(item))
			}
			payload[key] = strings.Join(parts, ",")
		}
	}

	if len(payload) == 0 {
		return nil, nil
	}
	return payload, nil
}

func notionRequireField(input map[string]any, name string) error {
	value, ok := input[name]
	if !ok || value == nil {
		return contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
	}
	switch typed := value.(type) {
	case string:
		if strings.TrimSpace(typed) == "" {
			return contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
		}
	case []any:
		if len(typed) == 0 {
			return contract.Errorf(contract.ErrInvalidInput, "%s must not be empty.", name)
		}
	case map[string]any:
		if len(typed) == 0 {
			return contract.Errorf(contract.ErrInvalidInput, "%s must not be empty.", name)
		}
	}
	return nil
}

func notionPathValue(input map[string]any, name string) (string, error) {
	if err := notionRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func notionStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}

func notionFetch(ctx context.Context, e *NotionExecutor, headers map[string]string, path, secret string) (any, error) {
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet, URL: strings.TrimRight(e.baseURL, "/") + path, Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(notionStatusError(status, providers.ProviderJSONErrorMessage(raw, "message", "error", "detail", "error_description")), secret)
	}
	value, parseErr := providers.ProviderJSONValue(raw)
	if parseErr != nil {
		return map[string]any{}, nil
	}
	return value, nil
}

func notionCompact(input map[string]any, keys []string) map[string]any {
	payload := map[string]any{}
	for _, key := range keys {
		if value, ok := input[key]; ok && value != nil {
			payload[key] = value
		}
	}
	return payload
}

func notionBody(action string, input map[string]any) (any, error) {
	switch action {
	case "notion.search":
		return notionCompact(input, []string{"query", "filter", "sort", "pageSize", "startCursor"}), nil
	case "notion.create_page":
		if _, hasMarkdown := input["markdown"]; hasMarkdown {
			if _, hasChildren := input["children"]; hasChildren {
				return nil, contract.Errorf(contract.ErrInvalidInput, "markdown cannot be used with children.")
			}
		}
		payload := notionCompact(input, []string{"properties", "children", "markdown", "icon", "cover", "template"})
		if parent, ok := input["parent"].(map[string]any); ok {
			if _, hasTitle := input["title"]; hasTitle {
				return nil, contract.Errorf(contract.ErrInvalidInput, "title cannot be used with parent; use properties instead.")
			}
			payload["parent"] = parent
			return payload, nil
		}
		parentID := strings.TrimSpace(providers.ProviderStringValue(input["parentId"]))
		title := strings.TrimSpace(providers.ProviderStringValue(input["title"]))
		if parentID == "" && payload["markdown"] == nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "parent, parentId + title, or markdown is required.")
		}
		if parentID != "" {
			if title == "" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "title is required with parentId.")
			}
			payload["parent"] = map[string]any{"page_id": parentID}
		}
		if title != "" {
			properties, _ := payload["properties"].(map[string]any)
			if properties == nil {
				properties = map[string]any{}
			}
			properties["title"] = map[string]any{"title": []any{map[string]any{
				"type": "text", "text": map[string]any{"content": title},
			}}}
			payload["properties"] = properties
		}
		return payload, nil
	case "notion.move_page":
		return map[string]any{"parent": input["parent"]}, nil
	case "notion.update_page":
		payload := notionCompact(input, []string{"properties", "icon", "cover", "template", "in_trash", "is_locked", "erase_content"})
		if title, ok := input["title"].(string); ok && strings.TrimSpace(title) != "" {
			properties, _ := payload["properties"].(map[string]any)
			if properties == nil {
				properties = map[string]any{}
			}
			properties["title"] = map[string]any{"title": []any{map[string]any{
				"type": "text", "text": map[string]any{"content": title},
			}}}
			payload["properties"] = properties
		}
		return payload, nil
	case "notion.append_block":
		text := providers.ProviderStringValue(input["text"])
		return map[string]any{"children": []any{map[string]any{
			"object": "block", "type": "paragraph",
			"paragraph": map[string]any{"rich_text": []any{map[string]any{
				"type": "text", "text": map[string]any{"content": text},
			}}},
		}}}, nil
	case "notion.append_block_children":
		children := input["children"]
		if children == nil {
			children = []any{}
		}
		payload := map[string]any{"children": children}
		if position, ok := input["position"]; ok && position != nil {
			payload["position"] = position
		}
		return payload, nil
	case "notion.update_block":
		payload := notionCompact(input, []string{"type", "paragraph", "heading_1", "heading_2", "heading_3", "bulleted_list_item", "numbered_list_item", "to_do", "toggle", "code", "quote", "callout", "in_trash", "archived"})
		return payload, nil
	case "notion.create_database":
		return notionCompact(input, []string{"parent", "title", "description", "is_inline", "initial_data_source", "icon", "cover"}), nil
	case "notion.update_database":
		return notionCompact(input, []string{"parent", "title", "description", "is_inline", "icon", "cover", "in_trash", "is_locked"}), nil
	case "notion.create_data_source":
		return notionCompact(input, []string{"parent", "properties", "title", "icon"}), nil
	case "notion.update_data_source":
		return notionCompact(input, []string{"title", "description", "icon", "properties", "in_trash", "parent"}), nil
	case "notion.query_data_source":
		return notionCompact(input, []string{"filter", "sorts", "pageSize", "startCursor", "is_archived", "result_type"}), nil
	case "notion.create_comment":
		_, hasParent := input["parent"]
		discussionID := strings.TrimSpace(providers.ProviderStringValue(input["discussion_id"]))
		if hasParent == (discussionID != "") {
			return nil, contract.Errorf(contract.ErrInvalidInput, "exactly one of parent or discussion_id is required.")
		}
		payload := notionCompact(input, []string{"parent", "discussion_id", "attachments", "display_name"})
		richText := input["rich_text"]
		if richText == nil {
			richText = []any{}
		}
		payload["rich_text"] = richText
		return payload, nil
	case "notion.update_page_markdown":
		return notionCompact(input, []string{"type", "insert_content", "replace_content_range", "update_content", "replace_content"}), nil
	case "notion.update_view":
		return notionCompact(input, []string{"name", "filter", "sorts", "quick_filters", "configuration"}), nil
	default:
		return nil, nil
	}
}
