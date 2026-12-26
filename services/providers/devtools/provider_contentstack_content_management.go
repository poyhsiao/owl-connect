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

const contentstackManagementAPIBaseURL = "https://api.contentstack.io/v3"

type contentstackContentManagementExecutor struct {
	client  *http.Client
	baseURL string
}

func NewContentstackContentManagementExecutor() *contentstackContentManagementExecutor {
	return &contentstackContentManagementExecutor{client: http.DefaultClient, baseURL: contentstackManagementAPIBaseURL}
}

func (e *contentstackContentManagementExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "contentstack_content_management.list_content_types", "contentstack_content_management.get_content_type",
		"contentstack_content_management.list_entries", "contentstack_content_management.get_entry",
		"contentstack_content_management.create_entry", "contentstack_content_management.update_entry":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Contentstack Content Management", providers.APIKeyHeader("Authorization", ""))
	if err != nil {
		return nil, err
	}
	var credential struct {
		StackApiKey string `json:"stackApiKey"`
		Branch      string `json:"branch"`
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Contentstack Content Management Connection credential must be JSON with apiKey and stackApiKey.")
	}
	stackAPIKey := strings.TrimSpace(credential.StackApiKey)
	if stackAPIKey == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Contentstack Content Management Connection credential needs a stackApiKey.")
	}
	branch := strings.TrimSpace(credential.Branch)
	if value := providers.ProviderOptionalString(req.Input, "branch"); value != "" {
		branch = value
	}

	method := http.MethodGet
	var path string
	var body map[string]any
	query := url.Values{}
	pairs := map[string][][2]string{
		"contentstack_content_management.list_content_types": {
			{"query", "query"}, {"limit", "limit"}, {"skip", "skip"}, {"include_count", "includeCount"},
			{"include_branch", "includeBranch"}, {"include_global_field_schema", "includeGlobalFieldSchema"},
		},
		"contentstack_content_management.get_content_type": {
			{"include_branch", "includeBranch"}, {"include_global_field_schema", "includeGlobalFieldSchema"},
		},
		"contentstack_content_management.list_entries": {
			{"locale", "locale"}, {"query", "query"}, {"limit", "limit"}, {"skip", "skip"},
			{"include_count", "includeCount"}, {"include_branch", "includeBranch"},
		},
		"contentstack_content_management.get_entry": {
			{"locale", "locale"}, {"include_branch", "includeBranch"},
		},
		"contentstack_content_management.create_entry": {{"locale", "locale"}},
		"contentstack_content_management.update_entry": {{"locale", "locale"}},
	}[req.ActionID]

	switch req.ActionID {
	case "contentstack_content_management.list_content_types":
		path = "/content_types"
	case "contentstack_content_management.get_content_type":
		uid, err := providers.ProviderInputString(req.Input, "contentTypeUid")
		if err != nil {
			return nil, err
		}
		path = "/content_types/" + providers.JSEncode(uid)
	case "contentstack_content_management.list_entries":
		uid, err := providers.ProviderInputString(req.Input, "contentTypeUid")
		if err != nil {
			return nil, err
		}
		path = "/content_types/" + providers.JSEncode(uid) + "/entries"
	case "contentstack_content_management.get_entry":
		uid, err := providers.ProviderInputString(req.Input, "contentTypeUid")
		if err != nil {
			return nil, err
		}
		entryUID, err := providers.ProviderInputString(req.Input, "entryUid")
		if err != nil {
			return nil, err
		}
		path = "/content_types/" + providers.JSEncode(uid) + "/entries/" + providers.JSEncode(entryUID)
	case "contentstack_content_management.create_entry":
		method = http.MethodPost
		uid, err := providers.ProviderInputString(req.Input, "contentTypeUid")
		if err != nil {
			return nil, err
		}
		body, err = contentstackManagementEntryBody(req.Input)
		if err != nil {
			return nil, err
		}
		path = "/content_types/" + providers.JSEncode(uid) + "/entries"
	case "contentstack_content_management.update_entry":
		method = http.MethodPut
		uid, err := providers.ProviderInputString(req.Input, "contentTypeUid")
		if err != nil {
			return nil, err
		}
		entryUID, err := providers.ProviderInputString(req.Input, "entryUid")
		if err != nil {
			return nil, err
		}
		body, err = contentstackManagementEntryBody(req.Input)
		if err != nil {
			return nil, err
		}
		path = "/content_types/" + providers.JSEncode(uid) + "/entries/" + providers.JSEncode(entryUID)
	}
	for _, pair := range pairs {
		if value := contentstackQueryValue(req.Input[pair[1]]); value != "" {
			query.Set(pair[0], value)
		}
	}

	headers := map[string]string{
		auth.HeaderName: auth.HeaderValue,
		"api_key":       stackAPIKey,
	}
	if branch != "" {
		headers["branch"] = branch
	}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Body: body, Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, message := contentstackDecode(raw, status)
	if status < 200 || status >= 300 {
		message = providers.ProviderRedactKey(providers.ProviderRedactKey(message, secret), stackAPIKey)
		return nil, providers.ProviderStatusError(status, message)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Contentstack Content Management response must be a JSON object.")
	}
	result := map[string]any{"raw": record}
	switch req.ActionID {
	case "contentstack_content_management.list_content_types", "contentstack_content_management.list_entries":
		pair := map[string][2]string{
			"contentstack_content_management.list_content_types": {"content_types", "contentTypes"},
			"contentstack_content_management.list_entries":       {"entries", "entries"},
		}[req.ActionID]
		items, ok := record[pair[0]].([]any)
		if !ok {
			items = []any{}
		}
		for _, item := range items {
			if _, ok := item.(map[string]any); !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Contentstack Content Management item must be an object.")
			}
		}
		result[pair[1]] = items
		count, _, _ := providers.ProviderOptionalInt(record, "count")
		result["count"] = count
		if _, exists := record["count"]; !exists {
			result["count"] = nil
		}
	case "contentstack_content_management.get_content_type":
		item, ok := record["content_type"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Contentstack content type is missing.")
		}
		result["contentType"] = item
	case "contentstack_content_management.get_entry", "contentstack_content_management.create_entry", "contentstack_content_management.update_entry":
		item, ok := record["entry"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Contentstack entry is missing.")
		}
		result["entry"] = item
	}
	return result, nil
}

func contentstackManagementEntryBody(input map[string]any) (map[string]any, error) {
	entry, ok := input["entry"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "entry must be an object.")
	}
	return map[string]any{"entry": entry}, nil
}
