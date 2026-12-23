package ai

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

const attentionBaseURL = "https://api.attention.tech/v2"

// attentionExecutor implements the Attention conversation and user reads.
type attentionExecutor struct {
	client  *http.Client
	baseURL string
}

func NewAttentionExecutor() *attentionExecutor {
	return &attentionExecutor{client: http.DefaultClient, baseURL: attentionBaseURL}
}

func (e *attentionExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	method, path, params, body, err := attentionRequest(req.ActionID, req.Input)
	if err != nil {
		return nil, err
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Attention", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(params) > 0 {
		target += "?" + params.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue, "accept": "application/json"},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := attentionErrorMessage(payload, status)
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(message, secret))
	}
	if parseErr != nil {
		return nil, parseErr
	}

	return attentionOutput(req.ActionID, payload)
}

func attentionRequest(actionID string, input map[string]any) (string, string, url.Values, map[string]any, error) {
	name := strings.TrimPrefix(actionID, "attention.")
	params := url.Values{}
	switch name {
	case "list_conversations":
		attentionSetString(params, "fromDateTime", input, "fromDateTime")
		attentionSetString(params, "toDateTime", input, "toDateTime")
		attentionSetInt(params, "page", input, "page")
		attentionSetInt(params, "size", input, "size")
		attentionSetList(params, "filter[owner.id]", input, "ownerIds")
		attentionSetList(params, "filter[owner.email]", input, "ownerEmails")
		attentionSetString(params, "filter[title]", input, "title")
		attentionSetList(params, "filter[participants.email]", input, "participantEmails")
		attentionSetList(params, "filter[external_opportunity.id]", input, "externalOpportunityIds")
		attentionSetString(params, "filter[crm_field.entity_code]", input, "crmFieldEntityCode")
		attentionSetString(params, "filter[crm_field.field_name]", input, "crmFieldFieldName")
		attentionSetList(params, "filter[crm_field.values]", input, "crmFieldValues")
		attentionSetList(params, "filter[team.id]", input, "teamIds")
		for name, key := range map[string]string{
			"hideInternal": "filter[hide_internal]", "hideNonAnalyzed": "filter[hide_non_analyzed]",
			"hidePending": "filter[hide_pending]", "hideTranscript": "filter[hide_transcript]",
			"hideFailed": "filter[hide_failed]", "includeInternalParticipants": "filter[include_internal_participants]",
			"includeZoomMetadata": "filter[include_zoom_metadata]", "includeImportMetadata": "filter[include_import_metadata]",
			"detailedTranscript": "detailedTranscript", "withCrmRecords": "withCrmRecords",
			"withIntelligenceItems": "withIntelligenceItems",
		} {
			attentionSetBool(params, key, input, name)
		}

		return http.MethodGet, "/conversations/list", params, nil, nil
	case "get_conversation":
		id, err := providers.ProviderInputString(input, "id")
		if err != nil {
			return "", "", nil, nil, err
		}
		attentionSetString(params, "by", input, "by")
		for name, key := range map[string]string{
			"includeInternalParticipants": "filter[include_internal_participants]",
			"includeZoomMetadata":         "filter[include_zoom_metadata]",
			"includeImportMetadata":       "filter[include_import_metadata]",
			"detailedTranscript":          "detailedTranscript",
		} {
			attentionSetBool(params, key, input, name)
		}

		return http.MethodGet, "/conversations/" + providers.JSEncode(id), params, nil, nil
	case "list_users":
		attentionSetList(params, "filter[id]", input, "ids")
		attentionSetList(params, "filter[email]", input, "emails")
		attentionSetString(params, "teamUUID", input, "teamUUID")
		attentionSetBool(params, "includeDeleted", input, "includeDeleted")

		return http.MethodGet, "/users", params, nil, nil
	case "list_teams":
		return http.MethodGet, "/organizations/teams", nil, nil, nil
	case "ask_attention":
		prompt, err := providers.ProviderInputString(input, "prompt")
		if err != nil {
			return "", "", nil, nil, err
		}
		attentionSetBool(params, "include_timestamps", input, "includeTimestamps")
		attentionSetBool(params, "summarize", input, "summarize")
		body := map[string]any{
			"conversations_ids": attentionStringList(input["conversationIds"]),
			"deal_id":           providers.ProviderOptionalString(input, "dealId"),
			"prompt":            prompt,
		}

		return http.MethodPost, "/ask_attention/v2", params, body, nil
	default:
		return "", "", nil, nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", actionID)
	}
}

func attentionOutput(actionID string, payload any) (any, error) {
	switch strings.TrimPrefix(actionID, "attention.") {
	case "list_conversations":
		return attentionUnwrap(payload, "conversations"), nil
	case "list_users":
		return attentionUnwrap(payload, "users"), nil
	case "list_teams":
		return attentionUnwrap(payload, "teams"), nil
	case "get_conversation":
		return map[string]any{"conversation": payload}, nil
	case "ask_attention":
		return map[string]any{"answers": payload}, nil
	default:
		return payload, nil
	}
}

func attentionUnwrap(payload any, key string) map[string]any {
	record, ok := payload.(map[string]any)
	out := map[string]any{}
	if !ok {
		return out
	}
	if value, ok := record["data"]; ok {
		out[key] = value
	}
	for _, name := range []string{"links", "meta"} {
		if value, ok := record[name].(map[string]any); ok {
			out[name] = value
		}
	}

	return out
}

func attentionErrorMessage(payload any, status int) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return text
	}
	if record, ok := payload.(map[string]any); ok {
		for _, name := range []string{"detail", "message", "title"} {
			if text, ok := record[name].(string); ok && text != "" {
				return text
			}
		}
		if data, ok := record["data"].(map[string]any); ok {
			for _, name := range []string{"message", "detail"} {
				if text, ok := data[name].(string); ok && text != "" {
					return text
				}
			}
		}
	}

	return "attention request failed with status " + strconv.Itoa(status)
}

func attentionSetString(values url.Values, name string, input map[string]any, key string) {
	if value, ok := input[key].(string); ok {
		values.Set(name, value)
	}
}

func attentionSetBool(values url.Values, name string, input map[string]any, key string) {
	if value, ok := input[key].(bool); ok {
		values.Set(name, strconv.FormatBool(value))
	}
}

func attentionSetInt(values url.Values, name string, input map[string]any, key string) {
	if value, ok, err := providers.ProviderOptionalInt(input, key); err == nil && ok {
		values.Set(name, strconv.Itoa(value))
	}
}

func attentionSetList(values url.Values, name string, input map[string]any, key string) {
	if items, ok := input[key].([]any); ok {
		values.Set(name, strings.Join(attentionStringList(items), ","))
		return
	}
	if items, ok := input[key].([]string); ok {
		values.Set(name, strings.Join(items, ","))
	}
}

func attentionStringList(value any) []string {
	switch items := value.(type) {
	case []any:
		out := make([]string, 0, len(items))
		for _, item := range items {
			if text, ok := item.(string); ok {
				out = append(out, text)
			}
		}
		return out
	case []string:
		return items
	default:
		return []string{}
	}
}

// attentionProxy forwards caller requests to the Attention API with the stored
// bearer key.
type attentionProxy struct {
	forward *providers.HTTPProxyExecutor
	baseURL string
}

func NewAttentionProxy() *attentionProxy {
	return &attentionProxy{
		forward: &providers.HTTPProxyExecutor{
			MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
			Authorize:        func(apiKey string) (string, string) { return "Authorization", "Bearer " + apiKey },
			Headers: func(string) map[string]string {
				return map[string]string{"accept": "application/json"}
			},
		},
		baseURL: attentionBaseURL,
	}
}

func (p *attentionProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	auth, _, err := providers.ResolveAPIKeySecret(req.Credentials, "Attention", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": p.baseURL, "apiKey": auth.HeaderValue})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Attention Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return p.forward.Proxy(ctx, req)
}
