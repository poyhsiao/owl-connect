package services

import (
	"encoding/json"
	"strconv"
	"strings"
)

// Shared helpers for Cloudflare providers: the {success, result, errors}
// envelope and its error message extraction.

func cloudflareEnvelope(raw []byte, status int) map[string]any {
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return map[string]any{"success": false, "errors": []any{map[string]any{"message": "cloudflare request failed with " + strconv.Itoa(status)}}}
	}
	var envelope map[string]any
	if err := json.Unmarshal([]byte(text), &envelope); err != nil {
		return map[string]any{"success": false, "errors": []any{map[string]any{"message": text}}}
	}

	return envelope
}

func cloudflareErrorMessage(envelope map[string]any) string {
	items := []any{}
	if errors, ok := envelope["errors"].([]any); ok {
		items = append(items, errors...)
	}
	if messages, ok := envelope["messages"].([]any); ok {
		items = append(items, messages...)
	}
	for _, item := range items {
		record, _ := item.(map[string]any)
		if message, ok := record["message"].(string); ok && message != "" {
			return message
		}
		if chain, ok := record["error_chain"].([]any); ok {
			for _, chainItem := range chain {
				chainRecord, _ := chainItem.(map[string]any)
				if message, ok := chainRecord["message"].(string); ok && message != "" {
					return message
				}
			}
		}
	}

	return ""
}

func cloudflareObject(value any, label string) (map[string]any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, runtimeErr(ErrProviderRequest, "malformed %s response", label)
	}

	return record, nil
}

func cloudflareResultInfo(value any) any {
	info, ok := value.(map[string]any)
	if !ok {
		return nil
	}
	out := map[string]any{}
	for field, name := range map[string]string{"page": "page", "per_page": "perPage", "count": "count", "total_count": "totalCount", "total_pages": "totalPages"} {
		if number, ok := info[field].(float64); ok && number == float64(int64(number)) {
			out[name] = int64(number)
		}
	}

	return out
}
