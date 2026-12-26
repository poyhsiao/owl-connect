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

const readwiseAPIBaseURL = "https://readwise.io/api"

type readwiseExecutor struct {
	client  *http.Client
	baseURL string
}

func NewReadwiseExecutor() *readwiseExecutor {
	return &readwiseExecutor{client: http.DefaultClient, baseURL: readwiseAPIBaseURL}
}

func (e *readwiseExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Readwise", providers.APIKeyHeader("Authorization", "Token "))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}

	var method, path string
	query := url.Values{}
	var body any
	switch req.ActionID {
	case "readwise.create_highlights":
		highlights, ok := input["highlights"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "highlights must be an array.")
		}
		method, path, body = http.MethodPost, "/v2/highlights/", map[string]any{"highlights": highlights}
	case "readwise.export_highlights":
		path = "/v2/export/"
		readwiseSetQuery(query, input, map[string]string{"updatedAfter": "updatedAfter", "pageCursor": "pageCursor"})
	case "readwise.list_books":
		path = "/v2/books/"
		readwiseSetQuery(query, input, map[string]string{"page": "page", "pageSize": "page_size", "category": "category", "updatedAfter": "updated__gt", "updatedBefore": "updated__lt"})
	case "readwise.list_documents":
		path = "/v3/list/"
		readwiseSetQuery(query, input, map[string]string{"pageCursor": "pageCursor", "updatedAfter": "updatedAfter", "location": "location", "category": "category", "tag": "tag"})
	case "readwise.save_document":
		link, err := providers.ProviderInputString(input, "url")
		if err != nil {
			return nil, err
		}
		payload := map[string]any{"url": strings.TrimSpace(link)}
		for inputKey, bodyKey := range map[string]string{"title": "title", "author": "author", "summary": "summary", "savedUsing": "saved_using"} {
			if value := providers.ProviderOptionalString(input, inputKey); value != "" {
				payload[bodyKey] = value
			}
		}
		if value, ok := input["shouldCleanHtml"].(bool); ok {
			payload["should_clean_html"] = value
		}
		if tags, ok := input["tags"].([]any); ok {
			payload["tags"] = tags
		}
		method, path, body = http.MethodPost, "/v3/save/", payload
	case "readwise.update_document":
		id, err := providers.ProviderInputString(input, "documentId")
		if err != nil {
			return nil, err
		}
		payload := map[string]any{}
		for _, key := range []string{"location", "title", "author", "summary"} {
			if value := providers.ProviderOptionalString(input, key); value != "" {
				payload[key] = value
			}
		}
		if tags, ok := input["tags"].([]any); ok {
			payload["tags"] = tags
		}
		method, path, body = http.MethodPatch, "/v3/update/"+providers.JSEncode(strings.TrimSpace(id))+"/", payload
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if method == "" {
		method = http.MethodGet
	}
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: map[string]string{"Authorization": auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(readwiseStatusError(status, payload), secret)
	}
	if parseErr != nil {
		return nil, providers.ProviderRedactError(parseErr, secret)
	}

	switch req.ActionID {
	case "readwise.create_highlights":
		items, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Readwise returned an invalid highlights response.")
		}
		return map[string]any{"books": readwiseNormalizeList(items, readwiseNormalizeBook), "raw": items}, nil
	case "readwise.list_books", "readwise.export_highlights", "readwise.list_documents":
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Readwise returned an invalid list response.")
		}
		isDocument := req.ActionID == "readwise.list_documents"
		key := "books"
		if isDocument {
			key = "documents"
		}
		items, _ := record["results"].([]any)
		normalize := readwiseNormalizeBook
		if isDocument {
			normalize = readwiseNormalizeDocument
		}
		result := map[string]any{key: readwiseNormalizeList(items, normalize), "raw": record}
		if req.ActionID == "readwise.export_highlights" {
			result["count"] = providers.ProviderNullableNumber(record["count"])
			result["nextPageCursor"] = providers.ProviderNullableString(record["nextPageCursor"])
		} else if isDocument {
			result["count"] = providers.ProviderNullableNumber(record["count"])
			result["nextPageCursor"] = providers.ProviderNullableString(record["nextPageCursor"])
		} else {
			result["count"] = providers.ProviderNullableNumber(record["count"])
			result["next"] = providers.ProviderNullableString(record["next"])
			result["previous"] = providers.ProviderNullableString(record["previous"])
		}
		return result, nil
	default:
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Readwise returned an invalid save response.")
		}
		document := record
		for _, key := range []string{"document", "result", "saved_document"} {
			if nested, ok := record[key].(map[string]any); ok {
				document = nested
				break
			}
		}
		return map[string]any{"document": readwiseNormalizeDocument(document), "raw": record}, nil
	}
}

func readwiseSetQuery(query url.Values, input map[string]any, mapping map[string]string) {
	for inputKey, queryKey := range mapping {
		if value, ok := input[inputKey]; ok && value != nil {
			query.Set(queryKey, providers.ProviderStringValue(value))
		}
	}
}

func readwiseNormalizeList(items []any, normalize func(map[string]any) map[string]any) []any {
	out := make([]any, 0, len(items))
	for _, item := range items {
		record, _ := item.(map[string]any)
		if record == nil {
			record = map[string]any{}
		}
		out = append(out, normalize(record))
	}

	return out
}

func readwisePick(record map[string]any, keys ...string) any {
	for _, key := range keys {
		if value, ok := record[key]; ok && value != nil {
			return value
		}
	}

	return nil
}

func readwiseNormalizeHighlight(record map[string]any) map[string]any {
	return map[string]any{
		"id":            readwisePick(record, "id"),
		"text":          providers.ProviderStringOrEmpty(record["text"]),
		"title":         providers.ProviderNullableString(record["title"]),
		"author":        providers.ProviderNullableString(record["author"]),
		"note":          providers.ProviderNullableString(record["note"]),
		"url":           providers.ProviderNullableString(record["url"]),
		"highlightedAt": readwisePick(record, "highlighted_at", "highlightedAt"),
		"updatedAt":     readwisePick(record, "updated_at", "updatedAt"),
		"raw":           record,
	}
}

func readwiseNormalizeBook(record map[string]any) map[string]any {
	highlights, _ := record["highlights"].([]any)
	return map[string]any{
		"id":            readwisePick(record, "user_book_id", "id"),
		"title":         providers.ProviderNullableString(record["title"]),
		"author":        providers.ProviderNullableString(record["author"]),
		"category":      providers.ProviderNullableString(record["category"]),
		"source":        providers.ProviderNullableString(record["source"]),
		"numHighlights": readwisePick(record, "num_highlights", "numHighlights"),
		"updatedAt":     readwisePick(record, "updated", "updated_at"),
		"highlights":    readwiseNormalizeList(highlights, readwiseNormalizeHighlight),
		"raw":           record,
	}
}

func readwiseNormalizeDocument(record map[string]any) map[string]any {
	return map[string]any{
		"id":        readwisePick(record, "id", "document_id"),
		"url":       providers.ProviderNullableString(record["url"]),
		"sourceUrl": readwisePick(record, "source_url", "sourceUrl"),
		"title":     providers.ProviderNullableString(record["title"]),
		"author":    providers.ProviderNullableString(record["author"]),
		"category":  providers.ProviderNullableString(record["category"]),
		"location":  providers.ProviderNullableString(record["location"]),
		"tags":      providers.ProviderNullableArray(record["tags"]),
		"createdAt": readwisePick(record, "created_at", "createdAt"),
		"updatedAt": readwisePick(record, "updated_at", "updatedAt"),
		"raw":       record,
	}
}

func readwiseStatusError(status int, payload any) error {
	message := ""
	if record, ok := payload.(map[string]any); ok {
		if text, ok := record["detail"].(string); ok && text != "" {
			message = text
		} else if text, ok := record["message"].(string); ok && text != "" {
			message = text
		} else if text, ok := record["error"].(string); ok && text != "" {
			message = text
		} else {
			for _, value := range record {
				if list, ok := value.([]any); ok {
					for _, item := range list {
						if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
							message = strings.TrimSpace(text)
							break
						}
					}
				}
				if message != "" {
					break
				}
			}
		}
	}
	if message == "" {
		message = "Readwise request failed with HTTP " + strconv.Itoa(status) + "."
	}

	return providers.ProviderStatusError(status, message)
}
