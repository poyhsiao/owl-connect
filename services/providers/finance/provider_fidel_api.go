package finance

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

const fidelAPIDefaultBaseURL = "https://api.fidel.uk/v1"

type fidelAPIExecutor struct {
	client  *http.Client
	baseURL string
}

func NewFidelAPIExecutor() *fidelAPIExecutor {
	return &fidelAPIExecutor{client: http.DefaultClient, baseURL: fidelAPIDefaultBaseURL}
}

func (e *fidelAPIExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Fidel API", providers.APIKeyHeader("Fidel-Key", ""))
	if err != nil {
		return nil, err
	}

	path := ""
	query := url.Values{}
	entity := ""
	listKey := ""
	switch req.ActionID {
	case "fidel_api.list_brands":
		path, entity, listKey = "/brands", "brand", "brands"
		if err := fidelAPIPagination(req.Input, query); err != nil {
			return nil, err
		}
		if name := providers.ProviderOptionalString(req.Input, "name"); name != "" {
			query.Set("name", name)
		}
	case "fidel_api.get_brand":
		id, err := providers.ProviderInputString(req.Input, "brandId")
		if err != nil {
			return nil, err
		}
		path, entity = "/brands/"+providers.JSEncode(id), "brand"
	case "fidel_api.list_cards", "fidel_api.list_transactions":
		programID, err := providers.ProviderInputString(req.Input, "programId")
		if err != nil {
			return nil, err
		}
		if req.ActionID == "fidel_api.list_cards" {
			path, entity, listKey = "/programs/"+providers.JSEncode(programID)+"/cards", "card", "cards"
		} else {
			path, entity, listKey = "/programs/"+providers.JSEncode(programID)+"/transactions", "transaction", "transactions"
			for _, key := range []string{"from", "to"} {
				if value := providers.ProviderOptionalString(req.Input, key); value != "" {
					query.Set(key, value)
				}
			}
		}
		if err := fidelAPIPagination(req.Input, query); err != nil {
			return nil, err
		}
	case "fidel_api.get_card":
		id, err := providers.ProviderInputString(req.Input, "cardId")
		if err != nil {
			return nil, err
		}
		path, entity = "/cards/"+providers.JSEncode(id), "card"
	case "fidel_api.get_transaction":
		id, err := providers.ProviderInputString(req.Input, "transactionId")
		if err != nil {
			return nil, err
		}
		path, entity = "/transactions/"+providers.JSEncode(id), "transaction"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"Fidel-Key": auth.HeaderValue, "Content-Type": "application/json"},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(fidelAPIErrorMessage(value), secret))
	}
	envelope, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Fidel API returned invalid JSON.")
	}
	items, ok := envelope["items"].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Fidel API response did not include items.")
	}
	normalized := make([]any, 0, len(items))
	for _, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Fidel API returned an invalid %s.", entity)
		}
		normalized = append(normalized, fidelAPINormalize(entity, record))
	}

	out := map[string]any{
		"resource":    fidelAPIString(envelope["resource"], "/v1"+path),
		"status":      fidelAPIInt(envelope["status"], status),
		"executionMs": fidelAPINullableInt(envelope["execution"]),
	}
	if listKey != "" {
		out["count"] = fidelAPIInt(envelope["count"], len(normalized))
		out[listKey] = normalized
		out["nextCursor"] = fidelAPINextCursor(envelope["last"])
	} else {
		if len(normalized) == 0 {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Fidel API returned no %s items.", entity)
		}
		out[entity] = normalized[0]
	}

	return out, nil
}

func fidelAPIPagination(input map[string]any, query url.Values) error {
	limit, ok, err := providers.ProviderOptionalInt(input, "limit")
	if err != nil {
		return err
	}
	if ok {
		if limit < 1 {
			return contract.Errorf(contract.ErrInvalidInput, "limit must be a positive integer.")
		}
		query.Set("limit", strconv.Itoa(limit))
	}
	for _, key := range []string{"start", "order"} {
		if value := providers.ProviderOptionalString(input, key); value != "" {
			query.Set(key, value)
		}
	}

	return nil
}

func fidelAPINormalize(entity string, record map[string]any) map[string]any {
	switch entity {
	case "brand":
		return map[string]any{
			"id":         fidelAPIRequiredString(record["id"]),
			"accountId":  fidelAPINullableString(record["accountId"]),
			"created":    fidelAPINullableString(record["created"]),
			"updated":    fidelAPINullableString(record["updated"]),
			"name":       fidelAPINullableString(record["name"]),
			"metadata":   fidelAPINullableObject(record["metadata"]),
			"logoUrl":    fidelAPINullableString(fidelAPIFirstPresent(record, "logoUrl", "logoURL")),
			"live":       fidelAPINullableBool(record["live"]),
			"consent":    fidelAPINullableBool(record["consent"]),
			"websiteUrl": fidelAPINullableString(fidelAPIFirstPresent(record, "websiteUrl", "websiteURL")),
		}
	case "card":
		return map[string]any{
			"id":           fidelAPIRequiredString(record["id"]),
			"accountId":    fidelAPINullableString(record["accountId"]),
			"countryCode":  fidelAPINullableString(record["countryCode"]),
			"created":      fidelAPINullableString(record["created"]),
			"expYear":      fidelAPINullableInt(record["expYear"]),
			"expDate":      fidelAPINullableString(record["expDate"]),
			"live":         fidelAPINullableBool(record["live"]),
			"lastNumbers":  fidelAPINullableString(record["lastNumbers"]),
			"expMonth":     fidelAPINullableInt(record["expMonth"]),
			"updated":      fidelAPINullableString(record["updated"]),
			"programId":    fidelAPINullableString(record["programId"]),
			"firstNumbers": fidelAPINullableString(record["firstNumbers"]),
			"scheme":       fidelAPINullableString(record["scheme"]),
			"type":         fidelAPINullableString(record["type"]),
		}
	default:
		return map[string]any{
			"id":                fidelAPIRequiredString(record["id"]),
			"programId":         fidelAPINullableString(record["programId"]),
			"accountId":         fidelAPINullableString(record["accountId"]),
			"created":           fidelAPINullableString(record["created"]),
			"updated":           fidelAPINullableString(record["updated"]),
			"amount":            fidelAPINullableNumber(record["amount"]),
			"currency":          fidelAPINullableString(record["currency"]),
			"authorizationCode": fidelAPINullableString(fidelAPIFirstPresent(record, "approvalCode", "authCode")),
			"auth":              fidelAPINullableBool(record["auth"]),
			"cleared":           fidelAPINullableBool(record["cleared"]),
			"wallet":            fidelAPINullableObject(record["wallet"]),
			"offer":             fidelAPINullableObject(record["offer"]),
			"datetime":          fidelAPINullableString(record["datetime"]),
			"card":              fidelAPINullableObject(record["card"]),
			"location":          fidelAPINullableObject(record["location"]),
			"brand":             fidelAPINullableObject(record["brand"]),
			"identifiers":       fidelAPINullableObject(record["identifiers"]),
			"cardPresent":       fidelAPINullableBool(record["cardPresent"]),
		}
	}
}

func fidelAPIRequiredString(value any) string {
	text, _ := value.(string)
	if text == "" {
		return ""
	}

	return text
}

func fidelAPINullableString(value any) any {
	if text, ok := value.(string); ok && strings.TrimSpace(text) != "" {
		return text
	}

	return nil
}

func fidelAPINullableBool(value any) any {
	if flag, ok := value.(bool); ok {
		return flag
	}

	return nil
}

func fidelAPINullableInt(value any) any {
	if number, ok := providers.ProviderInteger(value); ok {
		return number
	}

	return nil
}

func fidelAPINullableNumber(value any) any {
	switch v := value.(type) {
	case float64, int:
		return v
	default:
		return nil
	}
}

func fidelAPINullableObject(value any) any {
	if record, ok := value.(map[string]any); ok {
		return record
	}

	return nil
}

func fidelAPIInt(value any, fallback int) int {
	if number, ok := providers.ProviderInteger(value); ok {
		return number
	}

	return fallback
}

func fidelAPIString(value any, fallback string) string {
	if text, ok := value.(string); ok && text != "" {
		return text
	}

	return fallback
}

func fidelAPINextCursor(value any) any {
	if value == nil {
		return nil
	}
	if text, ok := value.(string); ok && text != "" {
		return text
	}
	if record, ok := value.(map[string]any); ok {
		encoded, err := json.Marshal(record)
		if err == nil {
			return string(encoded)
		}
	}

	return nil
}

func fidelAPIFirstPresent(record map[string]any, keys ...string) any {
	for _, key := range keys {
		if value, ok := record[key]; ok && value != nil {
			return value
		}
	}

	return nil
}

func fidelAPIErrorMessage(value any) string {
	record, ok := value.(map[string]any)
	if !ok {
		if text, ok := value.(string); ok {
			return strings.TrimSpace(text)
		}
		return ""
	}
	if body, ok := record["body"].(string); ok {
		if nested := fidelAPIErrorMessage(jsonString(body)); nested != "" {
			return nested
		}
	}
	if errRecord, ok := record["error"].(map[string]any); ok {
		for _, key := range []string{"message", "detail", "title"} {
			if message, ok := errRecord[key].(string); ok && strings.TrimSpace(message) != "" {
				return strings.TrimSpace(message)
			}
		}
	}
	for _, key := range []string{"message", "detail", "title"} {
		if message, ok := record[key].(string); ok && strings.TrimSpace(message) != "" {
			return strings.TrimSpace(message)
		}
	}

	return ""
}

func jsonString(value string) any {
	var parsed any
	if err := json.Unmarshal([]byte(value), &parsed); err != nil {
		return nil
	}

	return parsed
}
