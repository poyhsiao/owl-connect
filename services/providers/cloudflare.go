package providers

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"app/services/contract"
)

// Shared helpers for Cloudflare providers: the {success, result, errors}
// envelope and its error message extraction.

func CloudflareEnvelope(raw []byte, status int) map[string]any {
	text := strings.TrimSpace(string(raw))
	if text == "" {
		if status >= 200 && status < 300 {
			return map[string]any{"success": true}
		}
		return map[string]any{"success": false, "errors": []any{map[string]any{"message": "cloudflare request failed with " + strconv.Itoa(status)}}}
	}
	var envelope map[string]any
	if err := json.Unmarshal([]byte(text), &envelope); err != nil {
		return map[string]any{"success": false, "errors": []any{map[string]any{"message": text}}}
	}

	return envelope
}

func CloudflareErrorMessage(envelope map[string]any) string {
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

func CloudflareObject(value any, label string) (map[string]any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "malformed %s response", label)
	}

	return record, nil
}

func CloudflareResultInfo(value any) any {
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

// cloudflareError maps a Cloudflare API failure onto the /v1 error codes.
func CloudflareError(status int, envelope map[string]any, validate bool) error {
	message := CloudflareErrorMessage(envelope)
	if message == "" {
		message = "cloudflare request failed with " + strconv.Itoa(status)
	}
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	}
	if validate && (status == 400 || status == 401 || status == 403 || status == 404) {
		return contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
	}
	if status >= 500 {
		return ProviderStatusError(http.StatusBadGateway, message)
	}

	return ProviderStatusError(status, message)
}

func CloudflareOptionalString(value any) (string, bool) {
	text, ok := value.(string)

	return text, ok
}

// cloudflareCurrentUser reads the /user result.
func CloudflareCurrentUser(envelope map[string]any) (map[string]any, error) {
	return CloudflareObject(envelope["result"], "cloudflare user")
}

// cloudflareTokenVerification reads a /tokens/verify result and rejects a
// token that is not active.
func CloudflareTokenVerification(envelope map[string]any) (map[string]any, error) {
	verification, err := CloudflareObject(envelope["result"], "cloudflare token verification")
	if err != nil {
		return nil, err
	}
	if status, ok := CloudflareOptionalString(verification["status"]); ok && status != "active" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "cloudflare token is not active: %s", status)
	}

	return verification, nil
}
