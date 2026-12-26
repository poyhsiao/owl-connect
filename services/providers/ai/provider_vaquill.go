package ai

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const vaquillAPIBaseURL = "https://api.vaquill.ai"

type vaquillOperation struct {
	method   string
	path     string
	query    []string
	pathKeys []string
}

var vaquillOperations = map[string]vaquillOperation{
	"search_statutes":         {http.MethodPost, "/api/v1/us/statutes/search", []string{}, []string{}},
	"get_section":             {http.MethodGet, "/api/v1/us/statutes/section/{act_id}", []string{}, []string{"act_id"}},
	"resolve_citation":        {http.MethodGet, "/api/v1/us/statutes/resolve", []string{"cite", "state", "corpusType"}, []string{}},
	"resolve_citations":       {http.MethodPost, "/api/v1/us/statutes/resolve", []string{}, []string{}},
	"get_related_sections":    {http.MethodGet, "/api/v1/us/statutes/section/{act_id}/related", []string{"limit"}, []string{"act_id"}},
	"get_sections":            {http.MethodPost, "/api/v1/us/statutes/sections", []string{}, []string{}},
	"get_section_body":        {http.MethodGet, "/api/v1/us/statutes/section/{act_id}/body", []string{"format", "structured", "asOf"}, []string{"act_id"}},
	"count_statutes":          {http.MethodPost, "/api/v1/us/statutes/count", []string{}, []string{}},
	"get_coverage":            {http.MethodGet, "/api/v1/us/statutes/coverage", []string{"state"}, []string{}},
	"list_divisions":          {http.MethodGet, "/api/v1/us/statutes/divisions", []string{"corpusType", "state", "titleNumber", "code", "chapter", "part", "article", "excludeRepealed", "actStatus", "cursor"}, []string{}},
	"get_section_changes":     {http.MethodGet, "/api/v1/us/statutes/section/{act_id}/changes", []string{"limit", "sinceId", "beforeId", "changeKind", "order"}, []string{"act_id"}},
	"get_section_enactments":  {http.MethodGet, "/api/v1/us/statutes/section/{act_id}/enactments", []string{}, []string{"act_id"}},
	"extract_citations":       {http.MethodPost, "/api/v1/us/statutes/extract-citations", []string{}, []string{}},
	"get_citing_sections":     {http.MethodGet, "/api/v1/us/statutes/section/{act_id}/cited-by", []string{"limit"}, []string{"act_id"}},
	"get_definitions":         {http.MethodGet, "/api/v1/us/statutes/section/{act_id}/definitions", []string{}, []string{"act_id"}},
	"compare_states":          {http.MethodGet, "/api/v1/us/statutes/section/{act_id}/cross-state", []string{"limit"}, []string{"act_id"}},
	"get_pricing":             {http.MethodGet, "/api/v1/api-credits/pricing", []string{"region"}, []string{}},
	"list_boards":             {http.MethodGet, "/api/v1/boards", []string{"corpusType", "state", "limit", "offset"}, []string{}},
	"list_watches":            {http.MethodGet, "/api/v1/watches", []string{"limit", "offset"}, []string{}},
	"create_watch":            {http.MethodPost, "/api/v1/watches", []string{}, []string{}},
	"test_watch":              {http.MethodPost, "/api/v1/watches/{watch_id}/test", []string{}, []string{"watch_id"}},
	"update_watch":            {http.MethodPatch, "/api/v1/watches/{watch_id}", []string{}, []string{"watch_id"}},
	"delete_watch":            {http.MethodDelete, "/api/v1/watches/{watch_id}", []string{}, []string{"watch_id"}},
	"get_watch_changes":       {http.MethodGet, "/api/v1/watches/{watch_id}/changes", []string{"limit", "sinceId", "beforeId", "since", "changeKind", "order"}, []string{"watch_id"}},
	"get_watch_diff":          {http.MethodGet, "/api/v1/watches/{watch_id}/changes/{change_id}/diff", []string{}, []string{"watch_id", "change_id"}},
	"get_watch_deliveries":    {http.MethodGet, "/api/v1/watches/{watch_id}/deliveries", []string{"limit"}, []string{"watch_id"}},
	"get_balance":             {http.MethodGet, "/api/v1/credits/balance", []string{}, []string{}},
	"get_session_law_changes": {http.MethodGet, "/api/v1/us/session-laws/changes", []string{"sinceId", "jurisdiction", "limit"}, []string{}},
	"get_session_laws":        {http.MethodPost, "/api/v1/us/session-laws/batch", []string{}, []string{}},
	"search_session_laws":     {http.MethodPost, "/api/v1/us/session-laws/search", []string{}, []string{}},
	"list_session_laws":       {http.MethodGet, "/api/v1/us/session-laws/list", []string{"jurisdiction", "session", "series", "instrumentType", "approvedFrom", "approvedTo", "effectiveFrom", "effectiveTo", "hasText", "textStatus", "isLaw", "enactmentOutcome", "updatedSince", "q", "cursor", "limit"}, []string{}},
	"get_session_law_body":    {http.MethodGet, "/api/v1/us/session-laws/{session_law_id}/body", []string{"cursor", "startChar", "expectTextSha256"}, []string{"session_law_id"}},
	"get_session_law":         {http.MethodGet, "/api/v1/us/session-laws/{session_law_id}", []string{"jurisdiction"}, []string{"session_law_id"}},
}

type vaquillExecutor struct {
	client  *http.Client
	baseURL string
}

func NewVaquillExecutor() *vaquillExecutor {
	return &vaquillExecutor{client: http.DefaultClient, baseURL: vaquillAPIBaseURL}
}

func (e *vaquillExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Vaquill", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	action := strings.TrimPrefix(req.ActionID, "vaquill.")
	op, ok := vaquillOperations[action]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	input = vaquillNormalizeInput(action, input)
	if action == "create_watch" {
		if err := vaquillValidateWatch(input); err != nil {
			return nil, err
		}
	}

	path := op.path
	reserved := map[string]bool{}
	for _, key := range op.pathKeys {
		value := providers.ProviderStringValue(input[key])
		if value == "." || value == ".." || strings.Contains(value, "/") || strings.TrimSpace(value) == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a single path segment.", key)
		}
		path = strings.ReplaceAll(path, "{"+key+"}", providers.JSEncode(value))
		reserved[key] = true
	}
	query := url.Values{}
	for _, key := range op.query {
		reserved[key] = true
		value := input[key]
		if value == nil {
			continue
		}
		items := []any{value}
		if array, ok := value.([]any); ok {
			items = array
		}
		for _, item := range items {
			query.Add(key, providers.ProviderStringValue(item))
		}
	}
	var body map[string]any
	if op.method == http.MethodPost || op.method == http.MethodPatch {
		body = map[string]any{}
		for key, value := range input {
			if !reserved[key] && value != nil {
				body[key] = value
			}
		}
	}

	target := providers.ProviderURL(e.baseURL, path, query)
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: op.method, URL: target, Body: body,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue, "accept": "application/json", "content-type": "application/json"},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	secrets := vaquillSecrets(input, secret)
	if status == http.StatusNoContent && action == "delete_watch" {
		return map[string]any{"deleted": true}, nil
	}
	if status < 200 || status >= 300 {
		message := vaquillErrorMessage(raw, secrets)
		if message == "" {
			message = "Vaquill request failed"
		}
		return nil, providers.ProviderRedactAll(providers.ProviderStatusError(status, message), secrets...)
	}
	record, err := providers.ProviderJSONObject(raw, "Vaquill")
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secrets...)
	}
	return record, nil
}

func vaquillNormalizeInput(action string, input map[string]any) map[string]any {
	out := make(map[string]any, len(input))
	for key, value := range input {
		out[key] = value
	}
	for _, key := range []string{"state", "jurisdiction"} {
		switch typed := out[key].(type) {
		case string:
			out[key] = strings.ToLower(typed)
		case []any:
			items := make([]any, 0, len(typed))
			for _, item := range typed {
				if text, ok := item.(string); ok {
					items = append(items, strings.ToLower(text))
				} else {
					items = append(items, item)
				}
			}
			out[key] = items
		}
	}
	if action == "list_divisions" {
		if text, ok := out["corpusType"].(string); ok {
			out["corpusType"] = strings.ToUpper(text)
		}
	}
	return out
}

func vaquillValidateWatch(input map[string]any) error {
	channel := providers.ProviderOptionalString(input, "channel")
	if channel == "" {
		channel = "webhook"
	}
	if channel != "email" && strings.TrimSpace(providers.ProviderOptionalString(input, "webhookUrl")) == "" {
		return contract.Errorf(contract.ErrInvalidInput, "webhookUrl is required for webhook and both channels.")
	}
	if channel != "webhook" && strings.TrimSpace(providers.ProviderOptionalString(input, "emailAddress")) == "" {
		return contract.Errorf(contract.ErrInvalidInput, "emailAddress is required for email and both channels.")
	}
	return nil
}

func vaquillSecrets(input map[string]any, apiKey string) []string {
	secrets := []string{apiKey}
	if text := providers.ProviderOptionalString(input, "webhookSecret"); text != "" {
		secrets = append(secrets, text)
	}
	if auth, ok := input["webhookAuth"].(map[string]any); ok {
		if text := providers.ProviderOptionalString(auth, "secret"); text != "" {
			secrets = append(secrets, text)
		}
	}
	return secrets
}

func vaquillErrorMessage(raw []byte, secrets []string) string {
	payload, _ := providers.ProviderJSONValue(raw)
	message := providers.ProviderErrorMessage(payload)
	if message == "" {
		message = providers.ProviderRESTMessage(raw)
	}
	for _, secret := range secrets {
		message = providers.ProviderRedactKey(message, secret)
	}
	return message
}
