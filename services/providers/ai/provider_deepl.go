package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const (
	deeplBaseURL       = "https://api.deepl.com"
	deeplFreeBaseURL   = "https://api-free.deepl.com"
	deeplTranslatePath = "/v2/translate"
	deeplLanguagesPath = "/v2/languages"
	deeplUsagePath     = "/v2/usage"
)

// DeepLExecutor implements the DeepL language, usage and translation actions.
type DeepLExecutor struct {
	Client  *http.Client
	BaseURL string
}

func NewDeepLExecutor() *DeepLExecutor {
	return &DeepLExecutor{}
}

func (e *DeepLExecutor) baseURL(apiKey string) string {
	if e.BaseURL != "" {
		return e.BaseURL
	}
	if strings.HasSuffix(apiKey, ":fx") {
		return deeplFreeBaseURL
	}

	return deeplBaseURL
}

func (e *DeepLExecutor) client() *http.Client {
	if e.Client != nil {
		return e.Client
	}

	return http.DefaultClient
}

func (e *DeepLExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "deepl.list_supported_languages", "deepl.get_usage", "deepl.translate_text":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "DeepL", providers.APIKeyHeader("Authorization", "DeepL-Auth-Key "))
	if err != nil {
		return nil, err
	}
	apiKey := strings.TrimPrefix(auth.HeaderValue, "DeepL-Auth-Key ")

	switch req.ActionID {
	case "deepl.list_supported_languages":
		return e.listSupportedLanguages(ctx, auth, apiKey, req.Input)
	case "deepl.get_usage":
		return e.getUsage(ctx, auth, apiKey)
	default:
		return e.translateText(ctx, auth, apiKey, req.Input)
	}
}

func (e *DeepLExecutor) listSupportedLanguages(ctx context.Context, auth providers.APIKeyAuth, apiKey string, input map[string]any) (any, error) {
	languageType := "source"
	query := url.Values{}
	if providers.ProviderOptionalString(input, "type") == "target" {
		languageType = "target"
		query.Set("type", "target")
	}

	path := deeplLanguagesPath
	if encoded := query.Encode(); encoded != "" {
		path += "?" + encoded
	}
	payload, err := e.request(ctx, auth, apiKey, http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}
	languages, err := deeplNormalizeLanguages(payload, languageType)
	if err != nil {
		return nil, err
	}

	return map[string]any{"type": languageType, "languages": languages}, nil
}

func (e *DeepLExecutor) getUsage(ctx context.Context, auth providers.APIKeyAuth, apiKey string) (any, error) {
	payload, err := e.request(ctx, auth, apiKey, http.MethodGet, deeplUsagePath, nil)
	if err != nil {
		return nil, err
	}
	usage, err := deeplNormalizeUsage(payload)
	if err != nil {
		return nil, err
	}

	return map[string]any{"usage": usage}, nil
}

func (e *DeepLExecutor) translateText(ctx context.Context, auth providers.APIKeyAuth, apiKey string, input map[string]any) (any, error) {
	body, err := deeplTranslateBody(input)
	if err != nil {
		return nil, err
	}
	payload, err := e.request(ctx, auth, apiKey, http.MethodPost, deeplTranslatePath, body)
	if err != nil {
		return nil, err
	}
	translations, err := deeplNormalizeTranslations(payload)
	if err != nil {
		return nil, err
	}

	return map[string]any{"translations": translations}, nil
}

func (e *DeepLExecutor) request(ctx context.Context, auth providers.APIKeyAuth, apiKey, method, path string, body map[string]any) (any, error) {
	raw, status, err := providers.DoProviderCall(ctx, e.client(), providers.ProviderCall{
		Method:  method,
		URL:     e.baseURL(apiKey) + path,
		Body:    body,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, err
	}

	payload := deeplPayload(raw)
	if status < 200 || status >= 300 {
		return nil, deeplStatusError(status, deeplErrorMessage(payload))
	}

	return payload, nil
}

func deeplPayload(raw []byte) any {
	if len(raw) == 0 {
		return nil
	}

	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return string(raw)
	}

	return payload
}

func deeplStatusError(status int, message string) error {
	if message == "" {
		message = fmt.Sprintf("DeepL request failed with status %d", status)
	}

	switch status {
	case http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden:
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	case http.StatusNotFound:
		return contract.Errorf(contract.ErrProviderRequest, "%s", message)
	case http.StatusTooManyRequests, 456:
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	default:
		return contract.Errorf(contract.ErrProviderRequest, "%s", message)
	}
}

func deeplErrorMessage(payload any) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	record, _ := payload.(map[string]any)
	if message := deeplNonEmptyString(record["message"]); message != "" {
		return message
	}
	if detail := deeplNonEmptyString(record["detail"]); detail != "" {
		return detail
	}
	if nested, ok := record["error"].(map[string]any); ok {
		if message := deeplNonEmptyString(nested["message"]); message != "" {
			return message
		}
	}

	return ""
}

func deeplNormalizeLanguages(payload any, languageType string) ([]any, error) {
	items, ok := payload.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "DeepL languages response must be an array")
	}

	languages := make([]any, 0, len(items))
	for index, item := range items {
		record, _ := item.(map[string]any)
		language := deeplNonEmptyString(record["language"])
		if language == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "DeepL response missing languages[%d].language", index)
		}
		name := deeplNonEmptyString(record["name"])
		if name == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "DeepL response missing languages[%d].name", index)
		}
		entry := map[string]any{"language": language, "name": name}
		if languageType == "target" {
			supports, _ := record["supports_formality"].(bool)
			entry["supports_formality"] = supports
		}
		languages = append(languages, entry)
	}

	return languages, nil
}

func deeplNormalizeUsage(payload any) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "DeepL usage response must be an object")
	}

	usage := map[string]any{}
	for _, field := range []string{"character_count", "character_limit"} {
		number, ok := deeplOptionalInteger(record[field])
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "DeepL response missing %s", field)
		}
		usage[field] = number
	}
	for _, field := range []string{
		"api_key_character_count", "api_key_character_limit", "document_count", "document_limit",
		"api_key_document_count", "api_key_document_limit", "team_document_count", "team_document_limit",
	} {
		if number, ok := deeplOptionalInteger(record[field]); ok {
			usage[field] = number
		}
	}
	for _, field := range []string{"start_time", "end_time"} {
		if text := deeplOptionalISODateTime(record[field]); text != "" {
			usage[field] = text
		}
	}
	if items, ok := record["products"].([]any); ok {
		products := make([]any, 0, len(items))
		for index, item := range items {
			product, err := deeplNormalizeUsageProduct(item, index)
			if err != nil {
				return nil, err
			}
			products = append(products, product)
		}
		usage["products"] = products
	}

	return usage, nil
}

func deeplNormalizeUsageProduct(payload any, index int) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "DeepL usage product at index %d must be an object", index)
	}

	productType := deeplNonEmptyString(record["product_type"])
	if productType == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "DeepL response missing products[%d].product_type", index)
	}
	product := map[string]any{"product_type": productType}
	for _, field := range []string{"api_key_character_count", "api_key_document_count", "character_count", "document_count"} {
		if number, ok := deeplOptionalInteger(record[field]); ok {
			product[field] = number
		}
	}

	return product, nil
}

func deeplNormalizeTranslations(payload any) ([]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "DeepL translation response missing translations array")
	}
	items, ok := record["translations"].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "DeepL translation response missing translations array")
	}

	translations := make([]any, 0, len(items))
	for index, item := range items {
		translation, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "DeepL translation at index %d must be an object", index)
		}
		text := deeplNonEmptyString(translation["text"])
		if text == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "DeepL response missing translations[%d].text", index)
		}
		entry := map[string]any{"text": text}
		for _, field := range []string{"detected_source_language", "model_type_used"} {
			if value := deeplNonEmptyString(translation[field]); value != "" {
				entry[field] = value
			}
		}
		if number, ok := deeplOptionalInteger(translation["billed_characters"]); ok {
			entry["billed_characters"] = number
		}
		translations = append(translations, entry)
	}

	return translations, nil
}

func deeplTranslateBody(input map[string]any) (map[string]any, error) {
	items, ok := input["texts"].([]any)
	if !ok || len(items) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "texts must be a non-empty array")
	}
	texts := make([]any, 0, len(items))
	for index, item := range items {
		text, ok := item.(string)
		if !ok || strings.TrimSpace(text) == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "texts[%d] is required", index)
		}
		texts = append(texts, text)
	}
	targetLanguage := deeplNonEmptyString(input["target_lang"])
	if targetLanguage == "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "target_lang is required")
	}

	body := map[string]any{"text": texts, "target_lang": targetLanguage}
	for _, field := range []string{"source_lang", "formality", "split_sentences"} {
		if value := deeplNonEmptyString(input[field]); value != "" {
			body[field] = value
		}
	}
	if context := deeplOptionalInputText(input["context"]); context != "" {
		body["context"] = context
	}
	for _, field := range []string{"preserve_formatting", "show_billed_characters"} {
		if value, ok := input[field].(bool); ok {
			body[field] = value
		}
	}

	return body, nil
}

func deeplOptionalInputText(value any) string {
	text, ok := value.(string)
	if !ok || strings.TrimSpace(text) == "" {
		return ""
	}

	return text
}

func deeplNonEmptyString(value any) string {
	text, ok := value.(string)
	if !ok {
		return ""
	}

	return strings.TrimSpace(text)
}

func deeplOptionalInteger(value any) (int, bool) {
	number, ok := value.(float64)
	if !ok || math.IsNaN(number) || math.IsInf(number, 0) || number != math.Trunc(number) {
		return 0, false
	}

	return int(number), true
}

func deeplOptionalISODateTime(value any) string {
	text := deeplNonEmptyString(value)
	if text == "" {
		return ""
	}
	if _, err := time.Parse(time.RFC3339, text); err != nil {
		return ""
	}

	return text
}
