package ai

import (
	"context"
	"encoding/csv"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const textrazorBaseURL = "https://api.textrazor.com"

var textrazorDefaultExtractors = []string{
	"entities", "topics", "words", "phrases", "dependency-trees", "relations", "entailments", "senses",
}

type textrazorExecutor struct {
	client  *http.Client
	baseURL string
}

func NewTextrazorExecutor() *textrazorExecutor {
	return &textrazorExecutor{client: http.DefaultClient, baseURL: textrazorBaseURL}
}

func (e *textrazorExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "TextRazor", providers.APIKeyHeader("X-TextRazor-Key", ""))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}

	method := http.MethodGet
	path := ""
	var body any
	headers := map[string]string{"accept": "application/json", auth.HeaderName: auth.HeaderValue}
	switch req.ActionID {
	case "textrazor.account_info":
		path = "/account/"
	case "textrazor.analyze_content", "textrazor.extract_entities", "textrazor.classify_text":
		return e.analyze(ctx, req.ActionID, input, headers, secret)
	case "textrazor.custom_classifier_manager":
		return e.classifierManager(ctx, input, headers, secret)
	case "textrazor.dictionary_manager":
		return e.dictionaryManager(ctx, input, headers, secret)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	return textrazorCall(ctx, e.client, e.baseURL, method, path, nil, headers, body, secret)
}

func (e *textrazorExecutor) analyze(ctx context.Context, action string, input map[string]any, headers map[string]string, secret string) (any, error) {
	text, err := providers.ProviderInputString(input, "text")
	if err != nil {
		return nil, err
	}
	form := url.Values{}
	form.Set("text", text)
	extractors := textrazorJoinStrings(input["extractors"])
	switch action {
	case "textrazor.analyze_content":
		if extractors == "" {
			extractors = strings.Join(textrazorDefaultExtractors, ",")
		}
	case "textrazor.extract_entities":
		extractors = "entities"
		textrazorSetForm(form, "entities.allowOverlap", input["entities_allow_overlap"])
		textrazorSetForm(form, "entities.filterDbpediaTypes", textrazorJoinStrings(input["entities_filter_dbpedia_types"]))
		textrazorSetForm(form, "entities.filterFreebaseTypes", textrazorJoinStrings(input["entities_filter_freebase_types"]))
		textrazorSetForm(form, "entities.dictionaries", textrazorJoinStrings(input["entity_dictionaries"]))
	case "textrazor.classify_text":
		extractors = "categories"
		classifiers := textrazorJoinStrings(input["classifiers"])
		if classifiers == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "classifiers is required.")
		}
		form.Set("classifiers", classifiers)
	}
	form.Set("extractors", extractors)
	textrazorSetForm(form, "cleanup.mode", input["cleanup_mode"])
	textrazorSetForm(form, "languageOverride", input["language_override"])
	textrazorSetForm(form, "cleanup.useMetadata", input["cleanup_use_metadata"])
	textrazorSetForm(form, "cleanup.returnCleaned", input["cleanup_return_cleaned"])

	callHeaders := map[string]string{
		"accept": headers["accept"], "X-TextRazor-Key": secret,
		"content-type": "application/x-www-form-urlencoded; charset=utf-8",
	}
	payload, err := textrazorCall(ctx, e.client, e.baseURL, http.MethodPost, "/", nil, callHeaders, form, secret)
	if err != nil {
		return nil, err
	}
	if record, ok := payload.(map[string]any); ok && record["ok"] == false {
		message := providers.ProviderOptionalString(record, "error")
		if message == "" {
			message = providers.ProviderOptionalString(record, "message")
		}
		if message == "" {
			message = "TextRazor analysis failed"
		}
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s", providers.ProviderRedactKey(message, secret))
	}
	return payload, nil
}

func (e *textrazorExecutor) classifierManager(ctx context.Context, input map[string]any, headers map[string]string, secret string) (any, error) {
	operation := providers.ProviderOptionalString(input, "operation")
	classifierID, err := providers.ProviderInputString(input, "classifier_id")
	if err != nil {
		return nil, err
	}
	path := "/categories/" + providers.JSEncode(classifierID)
	switch operation {
	case "create_update":
		items, ok := input["categories"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "categories must be an array.")
		}
		rows := make([][]string, 0, len(items))
		for _, item := range items {
			record, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "categories must contain objects.")
			}
			id, err := providers.ProviderInputString(record, "category_id")
			if err != nil {
				return nil, err
			}
			query, err := providers.ProviderInputString(record, "query")
			if err != nil {
				return nil, err
			}
			rows = append(rows, []string{id, providers.ProviderOptionalString(record, "label"), query})
		}
		var buf strings.Builder
		writer := csv.NewWriter(&buf)
		if err := writer.WriteAll(rows); err != nil {
			return nil, err
		}
		csvHeaders := map[string]string{
			"accept": headers["accept"], "X-TextRazor-Key": secret, "content-type": "text/csv; charset=utf-8",
		}
		if _, err := textrazorCall(ctx, e.client, e.baseURL, http.MethodPut, path, nil, csvHeaders, textrazorRawBody(buf.String()), secret); err != nil {
			return nil, err
		}
		return map[string]any{"success": true, "classifierId": classifierID, "categoryCount": len(rows)}, nil
	case "delete":
		if _, err := textrazorCall(ctx, e.client, e.baseURL, http.MethodDelete, path, nil, headers, nil, secret); err != nil {
			return nil, err
		}
		return map[string]any{"success": true, "classifierId": classifierID}, nil
	case "get_categories":
		return textrazorCall(ctx, e.client, e.baseURL, http.MethodGet, path+"/_all", textrazorLimitOffset(input), headers, nil, secret)
	case "get_category", "delete_category":
		categoryID, err := providers.ProviderInputString(input, "category_id")
		if err != nil {
			return nil, err
		}
		method := http.MethodGet
		if operation == "delete_category" {
			method = http.MethodDelete
		}
		result, err := textrazorCall(ctx, e.client, e.baseURL, method, path+"/"+providers.JSEncode(categoryID), nil, headers, nil, secret)
		if err != nil {
			return nil, err
		}
		if method == http.MethodDelete {
			return map[string]any{"success": true, "classifierId": classifierID, "categoryId": categoryID}, nil
		}
		return result, nil
	default:
		return nil, contract.Errorf(contract.ErrInvalidInput, "unknown custom classifier operation: %s", operation)
	}
}

func (e *textrazorExecutor) dictionaryManager(ctx context.Context, input map[string]any, headers map[string]string, secret string) (any, error) {
	operation := providers.ProviderOptionalString(input, "operation")
	dictionaryID := providers.ProviderOptionalString(input, "dictionary_id")
	path := "/entities/" + providers.JSEncode(dictionaryID)
	jsonHeaders := map[string]string{
		"accept": headers["accept"], "X-TextRazor-Key": secret, "content-type": "application/json",
	}
	switch operation {
	case "create":
		if _, err := textrazorCall(ctx, e.client, e.baseURL, http.MethodPut, path, nil, jsonHeaders, map[string]any{}, secret); err != nil {
			return nil, err
		}
		return map[string]any{"success": true, "dictionaryId": dictionaryID}, nil
	case "list":
		return textrazorCall(ctx, e.client, e.baseURL, http.MethodGet, "/entities/", nil, headers, nil, secret)
	case "get":
		return textrazorCall(ctx, e.client, e.baseURL, http.MethodGet, path, nil, headers, nil, secret)
	case "delete":
		if _, err := textrazorCall(ctx, e.client, e.baseURL, http.MethodDelete, path, nil, headers, nil, secret); err != nil {
			return nil, err
		}
		return map[string]any{"success": true, "dictionaryId": dictionaryID}, nil
	case "add_entries":
		entries, err := textrazorDictionaryEntries(input["entries"], false)
		if err != nil {
			return nil, err
		}
		if _, err := textrazorCall(ctx, e.client, e.baseURL, http.MethodPost, path+"/_all", nil, jsonHeaders, entries, secret); err != nil {
			return nil, err
		}
		return map[string]any{"success": true, "dictionaryId": dictionaryID, "entryCount": len(entries)}, nil
	case "get_entries":
		return textrazorCall(ctx, e.client, e.baseURL, http.MethodGet, path+"/_all", textrazorLimitOffset(input), headers, nil, secret)
	case "delete_entries":
		entries, err := textrazorDictionaryEntries(input["entries"], true)
		if err != nil {
			return nil, err
		}
		deleted := make([]any, 0, len(entries))
		for _, value := range entries {
			entry, ok := value.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "entries must contain objects.")
			}
			id := providers.ProviderOptionalString(entry, "id")
			if _, err := textrazorCall(ctx, e.client, e.baseURL, http.MethodDelete, path+"/"+providers.JSEncode(id), nil, headers, nil, secret); err != nil {
				return nil, err
			}
			deleted = append(deleted, id)
		}
		return map[string]any{"success": true, "dictionaryId": dictionaryID, "deletedEntryIds": deleted}, nil
	default:
		return nil, contract.Errorf(contract.ErrInvalidInput, "unknown dictionary operation: %s", operation)
	}
}

func textrazorDictionaryEntries(value any, requireID bool) ([]any, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "entries must be an array.")
	}
	entries := make([]any, 0, len(items))
	for _, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "entries must contain objects.")
		}
		entry := providers.ProviderPickMap(record, "id", "text", "data")
		if requireID {
			if providers.ProviderOptionalString(entry, "id") == "" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "delete_entries requires every entry to include id.")
			}
		} else if providers.ProviderOptionalString(entry, "text") == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "each dictionary entry requires text.")
		}
		entries = append(entries, entry)
	}
	return entries, nil
}

func textrazorLimitOffset(input map[string]any) url.Values {
	query := url.Values{}
	for _, key := range []string{"limit", "offset"} {
		if value, ok, err := providers.ProviderOptionalInt(input, key); err == nil && ok {
			query.Set(key, strconv.Itoa(value))
		}
	}
	return query
}

type textrazorRawBody string

func textrazorCall(ctx context.Context, client *http.Client, baseURL, method, path string, query url.Values, headers map[string]string, body any, secret string) (any, error) {
	target := strings.TrimRight(baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	call := providers.ProviderCall{Method: method, URL: target, Headers: headers}
	switch typed := body.(type) {
	case url.Values:
		call.Form = typed
	case textrazorRawBody:
		call.RawBody = string(typed)
	default:
		call.Body = body
	}
	payload, err := providers.ProviderRequestJSON(ctx, client, call, secret)
	if err != nil {
		return nil, err
	}
	if payload == nil {
		return map[string]any{}, nil
	}
	return payload, nil
}

func textrazorJoinStrings(value any) string {
	items, ok := value.([]any)
	if !ok {
		return ""
	}
	parts := make([]string, 0, len(items))
	for _, item := range items {
		parts = append(parts, providers.ProviderQueryString(item))
	}
	return strings.Join(parts, ",")
}

func textrazorSetForm(form url.Values, key string, value any) {
	if value == nil {
		return
	}
	switch typed := value.(type) {
	case bool:
		form.Set(key, strconv.FormatBool(typed))
	case string:
		if typed != "" {
			form.Set(key, typed)
		}
	}
}
