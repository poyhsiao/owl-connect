package ai

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const blandAIBaseURL = "https://api.bland.ai"

// blandAIExecutor implements the Bland AI account, call and voice actions.
type blandAIExecutor struct {
	client  *http.Client
	baseURL string
}

func NewBlandAIExecutor() *blandAIExecutor {
	return &blandAIExecutor{client: http.DefaultClient, baseURL: blandAIBaseURL}
}

func (e *blandAIExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Bland AI", providers.APIKeyHeader("authorization", ""))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "bland_ai.get_account":
		payload, err := e.request(ctx, auth, secret, "/v1/me", nil)
		if err != nil {
			return nil, err
		}
		return blandAIAccount(payload)
	case "bland_ai.list_calls":
		query, err := blandAICallQuery(req.Input)
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, secret, "/v1/calls", query)
		if err != nil {
			return nil, err
		}
		return blandAICallList(payload)
	case "bland_ai.get_call":
		callID, err := providers.ProviderInputString(req.Input, "callId")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, secret, "/v1/calls/"+providers.JSEncode(callID), nil)
		if err != nil {
			return nil, err
		}
		record, err := blandAIObject(payload, "Bland AI call details response")
		if err != nil {
			return nil, err
		}
		call, err := blandAICall(record)
		if err != nil {
			return nil, err
		}
		transcripts, err := blandAITranscripts(record["transcripts"])
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"call":                   call,
			"transcripts":            transcripts,
			"concatenatedTranscript": blandAINullableString(record["concatenated_transcript"]),
		}, nil
	case "bland_ai.list_voices":
		payload, err := e.request(ctx, auth, secret, "/v1/voices", nil)
		if err != nil {
			return nil, err
		}
		record, err := blandAIObject(payload, "Bland AI voices response")
		if err != nil {
			return nil, err
		}
		voices, err := blandAIArray(record["voices"], "Bland AI voices")
		if err != nil {
			return nil, err
		}
		normalized := make([]any, len(voices))
		for index, item := range voices {
			normalized[index], err = blandAIVoice(item)
			if err != nil {
				return nil, err
			}
		}
		return map[string]any{"voices": normalized, "raw": record}, nil
	case "bland_ai.get_voice":
		voiceID, err := providers.ProviderInputString(req.Input, "voiceId")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, secret, "/v1/voices/"+providers.JSEncode(voiceID), nil)
		if err != nil {
			return nil, err
		}
		record, err := blandAIObject(payload, "Bland AI voice response")
		if err != nil {
			return nil, err
		}
		voice := any(record)
		if nested, ok := record["voice"]; ok && nested != nil {
			voice = nested
		}
		normalized, err := blandAIVoice(voice)
		if err != nil {
			return nil, err
		}
		return map[string]any{"voice": normalized}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *blandAIExecutor) request(ctx context.Context, auth providers.APIKeyAuth, secret, path string, query url.Values) (any, error) {
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if parseErr != nil {
		if status < 200 || status >= 300 {
			payload = string(raw)
		} else {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Bland AI returned invalid JSON")
		}
	}
	if status < 200 || status >= 300 {
		message := blandAIErrorMessage(payload)
		if message == "" {
			message = "Bland AI request failed with status " + strconv.Itoa(status)
		}
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(message, secret))
	}

	return payload, nil
}

func blandAIErrorMessage(payload any) string {
	if text, ok := payload.(string); ok {
		return strings.TrimSpace(text)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, field := range []string{"message", "error", "detail"} {
		if text := blandAIString(record[field]); text != "" {
			return text
		}
	}

	return ""
}

func blandAICallQuery(input map[string]any) (url.Values, error) {
	query := url.Values{}
	for name, key := range map[string]string{
		"fromNumber":      "from_number",
		"toNumber":        "to_number",
		"sortBy":          "sort_by",
		"startDate":       "start_date",
		"endDate":         "end_date",
		"createdAt":       "created_at",
		"timezone":        "timezone",
		"updateStartDate": "update_start_date",
		"updateEndDate":   "update_end_date",
		"batchId":         "batch_id",
		"answeredBy":      "answered_by",
		"campaignId":      "campaign_id",
	} {
		if value := providers.ProviderOptionalString(input, name); value != "" {
			query.Set(key, value)
		}
	}
	for name, key := range map[string]string{"from": "from", "to": "to", "limit": "limit"} {
		value, ok, err := providers.ProviderOptionalInt(input, name)
		if err != nil {
			return nil, err
		}
		if ok {
			query.Set(key, strconv.Itoa(value))
		}
	}
	for name, key := range map[string]string{"durationGt": "duration_gt", "durationLt": "duration_lt"} {
		value, ok, err := providers.ProviderOptionalNumber(input, name)
		if err != nil {
			return nil, err
		}
		if ok {
			query.Set(key, strconv.FormatFloat(value, 'f', -1, 64))
		}
	}
	for name, key := range map[string]string{"ascending": "ascending", "completed": "completed", "inbound": "inbound"} {
		if value, ok := input[name].(bool); ok {
			query.Set(key, strconv.FormatBool(value))
		}
	}

	return query, nil
}

func blandAIAccount(payload any) (map[string]any, error) {
	record, err := blandAIObject(payload, "Bland AI account response")
	if err != nil {
		return nil, err
	}
	billing, err := blandAIObject(record["billing"], "Bland AI account billing")
	if err != nil {
		return nil, err
	}
	status := blandAIString(record["status"])
	if status == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Bland AI response did not include status")
	}
	var currentBalance, refillTo any
	if value, ok := billing["current_balance"].(float64); ok {
		currentBalance = value
	}
	if value, ok := billing["refill_to"].(float64); ok {
		refillTo = value
	}

	return map[string]any{
		"status":         status,
		"billing":        billing,
		"currentBalance": currentBalance,
		"refillTo":       refillTo,
		"totalCalls":     blandAINullableInteger(record["total_calls"]),
		"raw":            record,
	}, nil
}

func blandAICallList(payload any) (map[string]any, error) {
	record, err := blandAIObject(payload, "Bland AI calls response")
	if err != nil {
		return nil, err
	}
	items, err := blandAIArray(record["calls"], "Bland AI calls")
	if err != nil {
		return nil, err
	}
	calls := make([]any, len(items))
	for index, item := range items {
		if calls[index], err = blandAICall(item); err != nil {
			return nil, err
		}
	}

	return map[string]any{
		"totalCount": blandAINullableInteger(record["total_count"]),
		"count":      blandAINullableInteger(record["count"]),
		"calls":      calls,
		"raw":        record,
	}, nil
}

func blandAICall(value any) (map[string]any, error) {
	record, err := blandAIObject(value, "Bland AI call response")
	if err != nil {
		return nil, err
	}
	callID := blandAIProviderString(record["call_id"])
	if callID == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Bland AI response did not include call_id")
	}
	var callLength any
	if number, ok := record["call_length"].(float64); ok {
		callLength = number
	}

	return map[string]any{
		"callId":       callID,
		"createdAt":    blandAINullableString(record["created_at"]),
		"startedAt":    blandAINullableString(record["started_at"]),
		"endedAt":      blandAINullableString(record["end_at"]),
		"callLength":   callLength,
		"fromNumber":   blandAINullableString(record["from"]),
		"toNumber":     blandAINullableString(record["to"]),
		"completed":    blandAINullableBool(record["completed"]),
		"inbound":      blandAINullableBool(record["inbound"]),
		"queueStatus":  blandAINullableString(record["queue_status"]),
		"status":       blandAINullableString(record["status"]),
		"answeredBy":   blandAINullableString(record["answered_by"]),
		"errorMessage": blandAINullableString(record["error_message"]),
		"batchId":      blandAINullableString(record["batch_id"]),
		"recordingUrl": blandAINullableString(record["recording_url"]),
		"summary":      blandAINullableString(record["summary"]),
		"raw":          record,
	}, nil
}

func blandAITranscripts(value any) ([]any, error) {
	items, err := blandAIArray(value, "Bland AI call transcripts")
	if err != nil {
		return nil, err
	}
	transcripts := make([]any, len(items))
	for index, item := range items {
		record, err := blandAIObject(item, "Bland AI transcript response")
		if err != nil {
			return nil, err
		}
		text := blandAIString(record["text"])
		if text == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Bland AI response did not include text")
		}
		transcripts[index] = map[string]any{
			"id":        blandAINullableString(record["id"]),
			"createdAt": blandAINullableString(record["created_at"]),
			"text":      text,
			"user":      blandAINullableString(record["user"]),
			"raw":       record,
		}
	}

	return transcripts, nil
}

func blandAIVoice(value any) (map[string]any, error) {
	record, err := blandAIObject(value, "Bland AI voice response")
	if err != nil {
		return nil, err
	}
	id := blandAIProviderString(record["id"])
	if id == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Bland AI response did not include id")
	}
	name := blandAIProviderString(record["name"])
	if name == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Bland AI response did not include name")
	}
	var ratings any
	if number, ok := record["ratings"].(float64); ok && number == math.Trunc(number) {
		ratings = int(number)
	}
	var averageRating, myRating any
	if number, ok := record["average_rating"].(float64); ok {
		averageRating = number
	}
	if number, ok := record["my_rating"].(float64); ok {
		myRating = number
	}

	return map[string]any{
		"id":                 id,
		"name":               name,
		"description":        blandAINullableString(record["description"]),
		"isPublic":           blandAINullableBool(record["public"]),
		"tags":               blandAIStringArray(record["tags"]),
		"userId":             blandAINullableString(record["user_id"]),
		"voiceId":            blandAINullableString(record["voice_id"]),
		"service":            blandAINullableString(record["service"]),
		"finetuned":          blandAINullableBool(record["finetuned"]),
		"isCreatorVoice":     blandAINullableBool(record["is_creator_voice"]),
		"ratings":            ratings,
		"averageRating":      averageRating,
		"myRating":           myRating,
		"creatorDisplayName": blandAINullableString(record["creator_display_name"]),
		"raw":                record,
	}, nil
}

func blandAIArray(value any, label string) ([]any, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s was not an array", label)
	}

	return items, nil
}

func blandAIObject(value any, label string) (map[string]any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s was not an object", label)
	}

	return record, nil
}

func blandAIProviderString(value any) string {
	if number, ok := value.(float64); ok {
		return strconv.FormatFloat(number, 'f', -1, 64)
	}

	return blandAIString(value)
}

func blandAIString(value any) string {
	text, _ := value.(string)

	return strings.TrimSpace(text)
}

func blandAINullableString(value any) any {
	if value == nil {
		return nil
	}
	text, ok := value.(string)
	if !ok {
		return nil
	}

	return text
}

func blandAINullableBool(value any) any {
	if boolean, ok := value.(bool); ok {
		return boolean
	}

	return nil
}

func blandAINullableInteger(value any) any {
	if number, ok := value.(float64); ok && number == math.Trunc(number) {
		return int(number)
	}

	return nil
}

func blandAIStringArray(value any) []string {
	items, ok := value.([]any)
	if !ok {
		return []string{}
	}
	values := make([]string, 0, len(items))
	for _, item := range items {
		if text, ok := item.(string); ok {
			values = append(values, text)
		}
	}

	return values
}

// blandAIProxy forwards caller requests to Bland AI with the stored API key
// in the authorization header.
type blandAIProxy struct {
	forward *providers.HTTPProxyExecutor
	baseURL string
}

func NewBlandAIProxy() *blandAIProxy {
	return &blandAIProxy{
		forward: &providers.HTTPProxyExecutor{
			MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
			Authorize:        func(apiKey string) (string, string) { return "authorization", apiKey },
		},
		baseURL: blandAIBaseURL,
	}
}

func (p *blandAIProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	_, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Bland AI", providers.APIKeyHeader("authorization", ""))
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": p.baseURL, "apiKey": secret})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Bland AI Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return p.forward.Proxy(ctx, req)
}
