package productivity

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const sliteAPIBaseURL = "https://api.slite.com"

type sliteExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSliteExecutor() *sliteExecutor {
	return &sliteExecutor{client: http.DefaultClient, baseURL: sliteAPIBaseURL}
}

func (e *sliteExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Slite", providers.APIKeyHeader("x-slite-api-key", ""))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}

	method := http.MethodGet
	var path string
	query := url.Values{}
	var body map[string]any
	var transform func(map[string]any) (any, error)

	switch strings.TrimPrefix(req.ActionID, "slite.") {
	case "list_notes":
		path = "/v1/notes"
		sliteSetQuery(query, input, "ownerId", "parentNoteId", "orderBy", "cursor")
		transform = func(record map[string]any) (any, error) {
			notes, err := sliteRecords(record, "notes")
			if err != nil {
				return nil, err
			}
			items := make([]any, 0, len(notes))
			for _, note := range notes {
				item, err := sliteNormalizeNote(note)
				if err != nil {
					return nil, err
				}
				items = append(items, item)
			}
			return map[string]any{
				"hasNextPage": sliteRequiredBool(record, "hasNextPage"),
				"nextCursor":  sliteNullableString(record["nextCursor"]),
				"total":       sliteRequiredNumber(record, "total"),
				"notes":       items,
			}, nil
		}
	case "get_note":
		noteID, err := providers.ProviderInputString(input, "noteId")
		if err != nil {
			return nil, err
		}
		path = "/v1/notes/" + providers.JSEncode(noteID)
		sliteSetQuery(query, input, "format")
		transform = func(record map[string]any) (any, error) {
			note, err := sliteNormalizeNote(record)
			if err != nil {
				return nil, err
			}
			content, err := sliteRequiredString(record, "content")
			if err != nil {
				return nil, err
			}
			note["content"] = content
			return note, nil
		}
	case "create_note":
		method, path = http.MethodPost, "/v1/notes"
		title, err := providers.ProviderInputString(input, "title")
		if err != nil {
			return nil, err
		}
		attributes, err := sliteNullableStringArray(input["attributes"])
		if err != nil {
			return nil, err
		}
		body = sliteCompact(map[string]any{
			"title":        title,
			"parentNoteId": sliteTrimmedString(input["parentNoteId"]),
			"templateId":   sliteTrimmedString(input["templateId"]),
			"markdown":     sliteTrimmedString(input["markdown"]),
			"html":         sliteTrimmedString(input["html"]),
			"attributes":   attributes,
		})
		transform = func(record map[string]any) (any, error) { return sliteNormalizeNote(record) }
	case "update_note":
		noteID, err := providers.ProviderInputString(input, "noteId")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPut, "/v1/notes/"+providers.JSEncode(noteID)
		attributes, err := sliteNullableStringArray(input["attributes"])
		if err != nil {
			return nil, err
		}
		body = sliteCompact(map[string]any{
			"title":      sliteTrimmedString(input["title"]),
			"markdown":   sliteTrimmedString(input["markdown"]),
			"html":       sliteTrimmedString(input["html"]),
			"attributes": attributes,
		})
		if len(body) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Provide at least one of title, markdown, html, or attributes.")
		}
		transform = func(record map[string]any) (any, error) { return sliteNormalizeNote(record) }
	case "delete_note":
		noteID, err := providers.ProviderInputString(input, "noteId")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodDelete, "/v1/notes/"+providers.JSEncode(noteID)
		transform = func(map[string]any) (any, error) { return map[string]any{"success": true}, nil }
	case "search_notes":
		path = "/v1/search-notes"
		sliteSetQuery(query, input, "query", "parentNoteId", "depth", "reviewState", "page", "hitsPerPage",
			"highlightPreTag", "highlightPostTag", "lastEditedAfter", "lastUpdatedAfter", "includeArchived")
		transform = func(record map[string]any) (any, error) {
			hits, err := sliteRecords(record, "hits")
			if err != nil {
				return nil, err
			}
			items := make([]any, 0, len(hits))
			for _, hit := range hits {
				item, err := sliteNormalizeSearchHit(hit)
				if err != nil {
					return nil, err
				}
				items = append(items, item)
			}
			return map[string]any{
				"nbPages": sliteRequiredNumber(record, "nbPages"),
				"page":    sliteRequiredNumber(record, "page"),
				"hits":    items,
			}, nil
		}
	case "search_groups":
		path = "/v1/groups"
		query, err := sliteRequiredQuery(input, "query")
		if err != nil {
			return nil, err
		}
		if cursor, ok := sliteTrimmedString(input["cursor"]).(string); ok {
			query.Set("cursor", cursor)
		}
		transform = func(record map[string]any) (any, error) {
			groups, err := sliteRecords(record, "groups")
			if err != nil {
				return nil, err
			}
			items := make([]any, 0, len(groups))
			for _, group := range groups {
				item, err := sliteNormalizeGroup(group)
				if err != nil {
					return nil, err
				}
				items = append(items, item)
			}
			return map[string]any{
				"groups":      items,
				"total":       sliteRequiredNumber(record, "total"),
				"hasNextPage": sliteRequiredBool(record, "hasNextPage"),
				"nextCursor":  sliteNullableString(record["nextCursor"]),
			}, nil
		}
	case "get_group":
		groupID, err := providers.ProviderInputString(input, "groupId")
		if err != nil {
			return nil, err
		}
		path = "/v1/groups/" + providers.JSEncode(groupID)
		transform = func(record map[string]any) (any, error) { return sliteNormalizeGroup(record) }
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	payload, err := providers.DoJSONAPIRequest(ctx, e.client, auth, secret, "Slite", providers.JSONAPIRequest{
		Method:  method,
		BaseURL: e.baseURL,
		Path:    path,
		Query:   query,
		Body:    body,
	})
	if err != nil {
		return nil, err
	}
	record, ok := payload.(map[string]any)
	if !ok {
		if payload == nil && req.ActionID == "slite.delete_note" {
			return map[string]any{"success": true}, nil
		}
		return nil, contract.Errorf(contract.ErrProviderRequest, "Slite returned a non-object JSON response.")
	}
	return transform(record)
}

func sliteSetQuery(query url.Values, input map[string]any, keys ...string) {
	for _, key := range keys {
		value := input[key]
		switch typed := value.(type) {
		case string:
			if trimmed := strings.TrimSpace(typed); trimmed != "" {
				query.Set(key, trimmed)
			}
		case bool:
			query.Set(key, strconv.FormatBool(typed))
		case int, float64:
			query.Set(key, providers.ProviderStringValue(typed))
		}
	}
}

func sliteRequiredQuery(input map[string]any, name string) (url.Values, error) {
	value, err := providers.ProviderInputString(input, name)
	if err != nil {
		return nil, err
	}
	query := url.Values{}
	query.Set(name, value)
	return query, nil
}

func sliteCompact(fields map[string]any) map[string]any {
	out := make(map[string]any, len(fields))
	for key, value := range fields {
		if value != nil {
			out[key] = value
		}
	}
	return out
}

func sliteTrimmedString(value any) any {
	text, ok := value.(string)
	if !ok || strings.TrimSpace(text) == "" {
		return nil
	}
	return strings.TrimSpace(text)
}

func sliteNullableStringArray(value any) (any, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, nil
	}
	out := make([]any, 0, len(items))
	for _, item := range items {
		if item == nil {
			out = append(out, nil)
			continue
		}
		text, ok := item.(string)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "attributes items must be strings or null")
		}
		out = append(out, strings.TrimSpace(text))
	}
	return out, nil
}

func sliteRecord(value any, label string) (map[string]any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Slite returned an invalid %s.", label)
	}
	return record, nil
}

func sliteRecords(record map[string]any, name string) ([]any, error) {
	items, ok := record[name].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Slite response missing %s.", name)
	}
	return items, nil
}

func sliteRequiredString(record map[string]any, name string) (string, error) {
	value, ok := record[name].(string)
	if !ok {
		return "", contract.Errorf(contract.ErrProviderRequest, "Slite response missing %s.", name)
	}
	return value, nil
}

func sliteRequiredNumber(record map[string]any, name string) float64 {
	value, _ := record[name].(float64)
	return value
}

func sliteRequiredBool(record map[string]any, name string) bool {
	value, _ := record[name].(bool)
	return value
}

func sliteNullableString(value any) any {
	if value == nil {
		return nil
	}
	text, _ := value.(string)
	return text
}

func sliteStringArray(value any) any {
	items, ok := value.([]any)
	if !ok {
		return nil
	}
	out := make([]any, 0, len(items))
	for _, item := range items {
		out = append(out, providers.ProviderStringValue(item))
	}
	return out
}

func sliteNormalizeNote(value any) (map[string]any, error) {
	note, err := sliteRecord(value, "note")
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	for _, key := range []string{"id", "title", "url", "createdAt", "updatedAt", "lastEditedAt"} {
		text, err := sliteRequiredString(note, key)
		if err != nil {
			return nil, err
		}
		out[key] = text
	}
	for _, key := range []string{"parentNoteId", "archivedAt", "iconColor", "iconShape", "reviewState"} {
		out[key] = sliteNullableString(note[key])
	}
	out["attributes"] = sliteStringArray(note["attributes"])
	out["columns"] = sliteStringArray(note["columns"])
	if note["owner"] == nil {
		out["owner"] = nil
	} else {
		owner, err := sliteRecord(note["owner"], "owner")
		if err != nil {
			return nil, err
		}
		userID := sliteNullableString(owner["userId"])
		groupID := sliteNullableString(owner["groupId"])
		if userID == nil && groupID == nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Slite response missing owner id.")
		}
		out["owner"] = map[string]any{"userId": userID, "groupId": groupID}
	}
	return out, nil
}

func sliteNormalizeSearchHit(value any) (map[string]any, error) {
	hit, err := sliteRecord(value, "search hit")
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	for _, key := range []string{"id", "title", "type", "highlight", "updatedAt", "lastEditedAt"} {
		text, err := sliteRequiredString(hit, key)
		if err != nil {
			return nil, err
		}
		out[key] = text
	}
	out["archivedAt"] = sliteNullableString(hit["archivedAt"])
	out["iconColor"] = sliteNullableString(hit["iconColor"])
	out["iconShape"] = sliteNullableString(hit["iconShape"])
	out["reviewState"] = sliteNullableString(hit["reviewState"])
	parents, err := sliteRecords(hit, "parentNotes")
	if err != nil {
		return nil, err
	}
	items := make([]any, 0, len(parents))
	for _, parent := range parents {
		record, err := sliteRecord(parent, "parentNotes[]")
		if err != nil {
			return nil, err
		}
		id, err := sliteRequiredString(record, "id")
		if err != nil {
			return nil, err
		}
		title, err := sliteRequiredString(record, "title")
		if err != nil {
			return nil, err
		}
		items = append(items, map[string]any{"id": id, "title": title})
	}
	out["parentNotes"] = items
	return out, nil
}

func sliteNormalizeGroup(value any) (map[string]any, error) {
	group, err := sliteRecord(value, "group")
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	for _, key := range []string{"id", "name", "description"} {
		text, err := sliteRequiredString(group, key)
		if err != nil {
			return nil, err
		}
		out[key] = text
	}
	return out, nil
}
