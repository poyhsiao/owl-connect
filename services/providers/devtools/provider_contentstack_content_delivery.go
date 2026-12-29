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

const contentstackDeliveryAPIBaseURL = "https://cdn.contentstack.io/v3"

type contentstackContentDeliveryExecutor struct {
	client  *http.Client
	baseURL string
}

func NewContentstackContentDeliveryExecutor() *contentstackContentDeliveryExecutor {
	return &contentstackContentDeliveryExecutor{client: http.DefaultClient, baseURL: contentstackDeliveryAPIBaseURL}
}

func (e *contentstackContentDeliveryExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "contentstack_content_delivery.list_content_types", "contentstack_content_delivery.get_content_type",
		"contentstack_content_delivery.list_entries", "contentstack_content_delivery.get_entry",
		"contentstack_content_delivery.list_assets":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Contentstack Content Delivery", providers.APIKeyHeader("api_key", ""))
	if err != nil {
		return nil, err
	}
	var credential struct {
		DeliveryToken string `json:"deliveryToken"`
		Branch        string `json:"branch"`
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Contentstack Content Delivery Connection credential must be JSON with apiKey and deliveryToken.")
	}
	if strings.TrimSpace(credential.DeliveryToken) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Contentstack Content Delivery Connection credential needs a deliveryToken.")
	}
	branch := strings.TrimSpace(credential.Branch)
	if value := providers.ProviderOptionalString(req.Input, "branch"); value != "" {
		branch = value
	}

	var path string
	query := url.Values{}
	pairs := map[string][][2]string{
		"contentstack_content_delivery.list_content_types": {
			{"query", "query"}, {"limit", "limit"}, {"skip", "skip"}, {"include_count", "includeCount"},
			{"include_branch", "includeBranch"}, {"include_global_field_schema", "includeGlobalFieldSchema"},
		},
		"contentstack_content_delivery.get_content_type": {
			{"include_branch", "includeBranch"}, {"include_global_field_schema", "includeGlobalFieldSchema"},
		},
		"contentstack_content_delivery.list_entries": {
			{"environment", "environment"}, {"locale", "locale"}, {"query", "query"}, {"limit", "limit"},
			{"skip", "skip"}, {"include_count", "includeCount"}, {"include_metadata", "includeMetadata"},
			{"include_publish_details", "includePublishDetails"}, {"include_fallback", "includeFallback"},
			{"include_branch", "includeBranch"}, {"asc", "asc"}, {"desc", "desc"},
		},
		"contentstack_content_delivery.get_entry": {
			{"environment", "environment"}, {"locale", "locale"}, {"query", "query"},
			{"include_metadata", "includeMetadata"}, {"include_publish_details", "includePublishDetails"},
			{"include_fallback", "includeFallback"}, {"include_branch", "includeBranch"},
		},
		"contentstack_content_delivery.list_assets": {
			{"environment", "environment"}, {"locale", "locale"}, {"query", "query"}, {"limit", "limit"},
			{"skip", "skip"}, {"include_count", "includeCount"}, {"include_metadata", "includeMetadata"},
			{"include_fallback", "includeFallback"}, {"include_branch", "includeBranch"},
			{"include_dimension", "includeDimension"}, {"asc", "asc"}, {"desc", "desc"},
		},
	}[req.ActionID]

	switch req.ActionID {
	case "contentstack_content_delivery.list_content_types":
		path = "/content_types"
	case "contentstack_content_delivery.get_content_type":
		uid, err := providers.ProviderInputString(req.Input, "contentTypeUid")
		if err != nil {
			return nil, err
		}
		path = "/content_types/" + providers.JSEncode(uid)
	case "contentstack_content_delivery.list_entries":
		uid, err := providers.ProviderInputString(req.Input, "contentTypeUid")
		if err != nil {
			return nil, err
		}
		path = "/content_types/" + providers.JSEncode(uid) + "/entries"
	case "contentstack_content_delivery.get_entry":
		uid, err := providers.ProviderInputString(req.Input, "contentTypeUid")
		if err != nil {
			return nil, err
		}
		entryUID, err := providers.ProviderInputString(req.Input, "entryUid")
		if err != nil {
			return nil, err
		}
		path = "/content_types/" + providers.JSEncode(uid) + "/entries/" + providers.JSEncode(entryUID)
	case "contentstack_content_delivery.list_assets":
		path = "/assets"
	}
	for _, pair := range pairs {
		if value := contentstackQueryValue(req.Input[pair[1]]); value != "" {
			query.Set(pair[0], value)
		}
	}
	if req.ActionID == "contentstack_content_delivery.list_entries" || req.ActionID == "contentstack_content_delivery.get_entry" {
		for name, key := range map[string]string{"only[BASE][]": "includeFields", "except[BASE][]": "excludeFields"} {
			for _, value := range contentstackStringList(req.Input[key]) {
				query.Add(name, value)
			}
		}
	}

	headers := map[string]string{
		auth.HeaderName: auth.HeaderValue,
		"access_token":  credential.DeliveryToken,
	}
	if branch != "" {
		headers["branch"] = branch
	}
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet, URL: target, Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, message := contentstackDecode(raw, status)
	if status < 200 || status >= 300 {
		message = providers.ProviderRedactKey(providers.ProviderRedactKey(message, secret), credential.DeliveryToken)
		return nil, providers.ProviderStatusError(status, message)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Contentstack Content Delivery response must be a JSON object.")
	}
	result := map[string]any{"raw": record}
	switch req.ActionID {
	case "contentstack_content_delivery.list_content_types", "contentstack_content_delivery.list_entries", "contentstack_content_delivery.list_assets":
		pair := map[string][2]string{
			"contentstack_content_delivery.list_content_types": {"content_types", "contentTypes"},
			"contentstack_content_delivery.list_entries":       {"entries", "entries"},
			"contentstack_content_delivery.list_assets":        {"assets", "assets"},
		}[req.ActionID]
		items, ok := record[pair[0]].([]any)
		if !ok {
			items = []any{}
		}
		for _, item := range items {
			if _, ok := item.(map[string]any); !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Contentstack Content Delivery item must be an object.")
			}
		}
		result[pair[1]] = items
		count, _, _ := providers.ProviderOptionalInt(record, "count")
		result["count"] = count
		if _, exists := record["count"]; !exists {
			result["count"] = nil
		}
	case "contentstack_content_delivery.get_content_type":
		item, ok := record["content_type"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Contentstack content type is missing.")
		}
		result["contentType"] = item
	case "contentstack_content_delivery.get_entry":
		item, ok := record["entry"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Contentstack entry is missing.")
		}
		result["entry"] = item
	}
	return result, nil
}

func contentstackQueryValue(value any) string {
	switch typed := value.(type) {
	case nil:
		return ""
	case bool:
		return providers.ProviderStringValue(typed)
	case float64:
		return providers.ProviderStringValue(typed)
	case int:
		return providers.ProviderStringValue(typed)
	case string:
		return strings.TrimSpace(typed)
	case map[string]any:
		encoded, err := json.Marshal(typed)
		if err == nil {
			return string(encoded)
		}
		return ""
	default:
		return ""
	}
}

func contentstackStringList(value any) []string {
	items, ok := value.([]any)
	if !ok {
		return nil
	}
	result := make([]string, 0, len(items))
	for _, item := range items {
		if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
			result = append(result, text)
		}
	}
	return result
}

func contentstackDecode(raw []byte, status int) (any, string) {
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		if status < 200 || status >= 300 {
			return nil, strings.TrimSpace(string(raw))
		}
		return nil, "Contentstack returned invalid JSON."
	}
	if record, ok := value.(map[string]any); ok {
		for _, key := range []string{"error_message", "error_code", "message", "error"} {
			if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
				return value, strings.TrimSpace(text)
			}
		}
		return value, ""
	}
	if text, ok := value.(string); ok {
		return value, strings.TrimSpace(text)
	}
	return value, ""
}
