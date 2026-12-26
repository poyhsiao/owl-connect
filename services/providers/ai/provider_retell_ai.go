package ai

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	"app/services/contract"
	"app/services/providers"
)

const retellAIBaseURL = "https://api.retellai.com"

type retellAIExecutor struct {
	client  *http.Client
	baseURL string
}

func NewRetellAIExecutor() *retellAIExecutor {
	return &retellAIExecutor{client: http.DefaultClient, baseURL: retellAIBaseURL}
}

func (e *retellAIExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Retell AI", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	method, path, query := http.MethodGet, "", url.Values{}
	var body any
	switch req.ActionID {
	case "retell_ai.list_voices":
		path = "/list-voices"
	case "retell_ai.get_voice":
		id, err := providers.ProviderInputString(input, "voiceId")
		if err != nil {
			return nil, err
		}
		path = "/get-voice/" + providers.JSEncode(id)
	case "retell_ai.list_voice_agents":
		method, path = http.MethodPost, "/v2/list-agents"
		retellAISetQuery(query, input, "limit", "limit", "paginationKey", "pagination_key", "sortOrder", "sort_order")
		body = map[string]any{"filter_criteria": map[string]any{"channel": map[string]any{"type": "string", "op": "eq", "value": "voice"}}}
	case "retell_ai.get_voice_agent":
		id, err := providers.ProviderInputString(input, "agentId")
		if err != nil {
			return nil, err
		}
		path = "/get-agent/" + providers.JSEncode(id)
		if value, ok := input["version"]; ok && value != nil {
			query.Set("version", providers.ProviderQueryString(value))
		}
	case "retell_ai.list_phone_numbers":
		path = "/v2/list-phone-numbers"
		retellAISetQuery(query, input, "limit", "limit", "paginationKey", "pagination_key", "sortOrder", "sort_order")
	case "retell_ai.get_phone_number":
		phone, err := providers.ProviderInputString(input, "phoneNumber")
		if err != nil {
			return nil, err
		}
		path = "/get-phone-number/" + providers.JSEncode(phone)
	case "retell_ai.list_calls":
		method, path = http.MethodPost, "/v3/list-calls"
		callBody := map[string]any{}
		for _, key := range []string{"limit", "skip", "pagination_key", "sort_order", "include_total"} {
			if value, ok := input[key]; ok && value != nil {
				callBody[key] = value
			}
		}
		for out, in := range map[string]string{"pagination_key": "paginationKey", "sort_order": "sortOrder", "include_total": "includeTotal"} {
			if value, ok := input[in]; ok && value != nil {
				callBody[out] = value
			}
		}
		filter := map[string]any{}
		if ids := retellAIStringList(input["agentIds"]); len(ids) > 0 {
			agents := make([]any, 0, len(ids))
			for _, id := range ids {
				agents = append(agents, map[string]any{"agent_id": id})
			}
			filter["agent"] = agents
		}
		for field, key := range map[string]string{"call_id": "callIds", "call_status": "callStatuses", "call_type": "callTypes", "direction": "directions"} {
			if values := retellAIStringList(input[key]); len(values) > 0 {
				filter[field] = map[string]any{"type": "enum", "op": "in", "value": values}
			}
		}
		if len(filter) > 0 {
			callBody["filter_criteria"] = filter
		}
		body = callBody
	case "retell_ai.get_call":
		id, err := providers.ProviderInputString(input, "callId")
		if err != nil {
			return nil, err
		}
		path = "/v2/get-call/" + providers.JSEncode(id)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: map[string]string{auth.HeaderName: auth.HeaderValue}, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(retellAIStatusError(status, payload), secret)
	}
	switch req.ActionID {
	case "retell_ai.list_voices":
		items, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Retell AI voices response must be an array.")
		}
		voices := make([]any, 0, len(items))
		for _, item := range items {
			voices = append(voices, retellAINormalize(item, map[string]string{
				"voiceId": "voice_id", "voiceName": "voice_name", "provider": "provider", "gender": "gender",
				"accent": "accent", "age": "age", "previewAudioUrl": "preview_audio_url",
			}))
		}
		return map[string]any{"voices": voices, "raw": items}, nil
	case "retell_ai.get_voice":
		return map[string]any{"voice": retellAINormalize(payload, map[string]string{
			"voiceId": "voice_id", "voiceName": "voice_name", "provider": "provider", "gender": "gender",
			"accent": "accent", "age": "age", "previewAudioUrl": "preview_audio_url",
		})}, nil
	case "retell_ai.get_voice_agent":
		return map[string]any{"agent": retellAINormalize(payload, map[string]string{
			"agentId": "agent_id", "version": "version", "agentName": "agent_name", "voiceId": "voice_id",
			"isPublished": "is_published", "lastModificationTimestamp": "last_modification_timestamp",
		})}, nil
	case "retell_ai.get_phone_number":
		return map[string]any{"phoneNumber": retellAINormalizePhoneNumber(payload)}, nil
	case "retell_ai.get_call":
		return map[string]any{"call": retellAINormalizeCall(payload)}, nil
	case "retell_ai.list_voice_agents", "retell_ai.list_phone_numbers", "retell_ai.list_calls":
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Retell AI list response must be an object.")
		}
		items, _ := record["items"].([]any)
		normalized := make([]any, 0, len(items))
		for _, item := range items {
			switch req.ActionID {
			case "retell_ai.list_voice_agents":
				normalized = append(normalized, retellAINormalize(item, map[string]string{
					"agentId": "agent_id", "agentName": "agent_name", "channel": "channel",
					"userModifiedTimestamp": "user_modified_timestamp", "tags": "tags",
				}))
			case "retell_ai.list_phone_numbers":
				normalized = append(normalized, retellAINormalizePhoneNumber(item))
			case "retell_ai.list_calls":
				normalized = append(normalized, retellAINormalizeCall(item))
			}
		}
		out := map[string]any{
			"paginationKey": record["pagination_key"],
			"hasMore":       record["has_more"],
			"raw":           record,
		}
		switch req.ActionID {
		case "retell_ai.list_voice_agents":
			out["agents"] = normalized
		case "retell_ai.list_phone_numbers":
			out["phoneNumbers"] = normalized
		case "retell_ai.list_calls":
			out["calls"] = normalized
			out["total"] = record["total"]
		}
		if out["paginationKey"] == nil {
			out["paginationKey"] = nil
		}
		if record["has_more"] == nil {
			out["hasMore"] = false
		}

		return out, nil
	}

	return payload, nil
}

func retellAINormalize(value any, fields map[string]string) map[string]any {
	record, ok := value.(map[string]any)
	if !ok {
		return map[string]any{"raw": value}
	}
	out := map[string]any{"raw": record}
	for name, key := range fields {
		if v, exists := record[key]; exists {
			out[name] = v
		} else {
			out[name] = nil
		}
	}

	return out
}

func retellAINormalizePhoneNumber(value any) map[string]any {
	return retellAINormalize(value, map[string]string{
		"phoneNumber": "phone_number", "phoneNumberType": "phone_number_type",
		"phoneNumberPretty": "phone_number_pretty", "nickname": "nickname",
		"inboundWebhookUrl": "inbound_webhook_url", "lastModificationTimestamp": "last_modification_timestamp",
	})
}

func retellAINormalizeCall(value any) map[string]any {
	return retellAINormalize(value, map[string]string{
		"callId": "call_id", "callType": "call_type", "agentId": "agent_id", "agentName": "agent_name",
		"callStatus": "call_status", "direction": "direction", "fromNumber": "from_number", "toNumber": "to_number",
		"startTimestamp": "start_timestamp", "endTimestamp": "end_timestamp", "durationMs": "duration_ms",
	})
}

func retellAISetQuery(query url.Values, input map[string]any, keys ...string) {
	for i := 0; i < len(keys); i += 2 {
		if value, ok := input[keys[i]]; ok && value != nil {
			query.Set(keys[i+1], providers.ProviderQueryString(value))
		}
	}
}

func retellAIStringList(value any) []string {
	items, ok := value.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		out = append(out, providers.ProviderStringValue(item))
	}

	return out
}

func retellAIStatusError(status int, payload any) error {
	message := providers.ProviderRESTPayloadMessage(payload)
	if message == "" {
		message = "Retell AI request failed with HTTP " + strconv.Itoa(status)
	}
	if status == http.StatusTooManyRequests {
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	}
	if status >= 400 && status < 500 {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}

	return providers.ProviderStatusError(http.StatusBadGateway, message)
}
