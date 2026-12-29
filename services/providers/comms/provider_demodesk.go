package comms

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const demodeskAPIBaseURL = "https://demodesk.com/api/v2"

type demodeskExecutor struct {
	client  *http.Client
	baseURL string
}

func NewDemodeskExecutor() *demodeskExecutor {
	return &demodeskExecutor{client: http.DefaultClient, baseURL: demodeskAPIBaseURL}
}

var demodeskActionNames = map[string]bool{
	"demodesk.get_current_user":                true,
	"demodesk.list_users":                      true,
	"demodesk.list_recordings":                 true,
	"demodesk.get_recording":                   true,
	"demodesk.get_recording_transcript":        true,
	"demodesk.batch_get_recording_transcripts": true,
	"demodesk.list_recording_summaries":        true,
	"demodesk.list_recording_scorecards":       true,
}

func (e *demodeskExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !demodeskActionNames[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Demodesk", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	method, path, accept := http.MethodGet, "", "application/json"
	var query url.Values
	var body any
	switch req.ActionID {
	case "demodesk.get_current_user":
		path = "/me"
	case "demodesk.list_users":
		path = "/users"
		query = url.Values{}
		for _, key := range []string{"search", "cursor", "limit"} {
			demodeskAddQuery(query, req.Input, key)
		}
	case "demodesk.list_recordings":
		path = "/recordings"
		query = url.Values{}
		for _, key := range []string{"cursor", "limit"} {
			demodeskAddQuery(query, req.Input, key)
		}
		if filters, ok := req.Input["filters"].(map[string]any); ok {
			for key, value := range filters {
				if items, ok := value.([]any); ok {
					for _, item := range items {
						query.Add("filter["+key+"][]", demodeskScalar(item))
					}
					continue
				}
				if text := demodeskScalar(value); text != "" {
					query.Set("filter["+key+"]", text)
				}
			}
		}
	case "demodesk.get_recording", "demodesk.list_recording_summaries", "demodesk.list_recording_scorecards":
		token, err := providers.ProviderInputString(req.Input, "token")
		if err != nil {
			return nil, err
		}
		encoded := providers.JSEncode(token)
		switch req.ActionID {
		case "demodesk.get_recording":
			path = "/recordings/" + encoded
		case "demodesk.list_recording_summaries":
			path = "/recordings/" + encoded + "/summaries"
		case "demodesk.list_recording_scorecards":
			path = "/recordings/" + encoded + "/scorecards"
		}
	case "demodesk.get_recording_transcript":
		token, err := providers.ProviderInputString(req.Input, "token")
		if err != nil {
			return nil, err
		}
		path = "/recordings/" + providers.JSEncode(token) + "/transcript"
		query = url.Values{}
		demodeskAddQuery(query, req.Input, "lang")
		demodeskAddQuery(query, req.Input, "format")
		if providers.ProviderOptionalString(req.Input, "format") == "plaintext" {
			accept = "text/plain"
		}
	case "demodesk.batch_get_recording_transcripts":
		tokens, ok := req.Input["recordingTokens"].([]any)
		if !ok || len(tokens) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "recordingTokens must be a non-empty array.")
		}
		method, path = http.MethodPost, "/transcripts/batch"
		body = demodeskPick(req.Input, "recordingTokens", "lang", "format")
	}

	headers := map[string]string{auth.HeaderName: auth.HeaderValue, "accept": accept}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status >= 400 {
		message := demodeskErrorMessage(raw)
		if message == "" {
			message = strings.TrimSpace(string(raw))
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}

	if req.ActionID == "demodesk.get_recording_transcript" {
		switch status {
		case http.StatusAccepted:
			return map[string]any{"status": "processing", "transcript": nil, "text": nil, "error": demodeskJSONOrNil(raw)}, nil
		case http.StatusNoContent:
			return map[string]any{"status": "empty", "transcript": nil, "text": nil, "error": nil}, nil
		}
		if accept == "text/plain" {
			return map[string]any{
				"status": "ready", "transcript": nil,
				"text": providers.ProviderRedactKey(string(raw), secret), "error": nil,
			}, nil
		}
		payload, err := providers.ProviderJSONObject(raw, "Demodesk transcript")
		if err != nil {
			return nil, providers.ProviderRedactError(err, secret)
		}
		return map[string]any{"status": "ready", "transcript": demodeskDataObject(payload), "text": nil, "error": nil}, nil
	}

	payload, err := providers.ProviderJSONObject(raw, "Demodesk")
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	dataObject := demodeskDataObject(payload)
	dataArray := demodeskDataArray(payload)
	meta := demodeskObject(payload["meta"])
	switch req.ActionID {
	case "demodesk.get_current_user":
		return map[string]any{"user": dataObject}, nil
	case "demodesk.list_users", "demodesk.list_recordings":
		metaValue, ok := payload["meta"].(map[string]any)
		if !ok || metaValue == nil {
			return nil, providers.ProviderRedactError(
				providers.ProviderStatusError(http.StatusBadGateway, "Demodesk response is missing the meta object."), secret)
		}
		meta := metaValue
		if _, present := meta["nextCursor"]; !present {
			meta["nextCursor"] = nil
		}
		outputKey := "users"
		if req.ActionID == "demodesk.list_recordings" {
			outputKey = "recordings"
		}
		return map[string]any{outputKey: dataArray, "meta": meta}, nil
	case "demodesk.get_recording":
		return map[string]any{"recording": dataObject}, nil
	case "demodesk.batch_get_recording_transcripts":
		return map[string]any{"results": dataArray, "meta": meta}, nil
	case "demodesk.list_recording_summaries":
		return map[string]any{"summaries": dataArray}, nil
	default:
		return map[string]any{"scorecards": dataArray}, nil
	}
}

func demodeskAddQuery(query url.Values, input map[string]any, key string) {
	if text := demodeskScalar(input[key]); text != "" {
		query.Set(key, text)
	}
}

func demodeskScalar(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case bool:
		return strconv.FormatBool(typed)
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case int:
		return strconv.Itoa(typed)
	default:
		return ""
	}
}

func demodeskPick(input map[string]any, keys ...string) map[string]any {
	out := make(map[string]any, len(keys))
	for _, key := range keys {
		if value, ok := input[key]; ok && value != nil {
			out[key] = value
		}
	}

	return out
}

func demodeskObject(value any) map[string]any {
	record, _ := value.(map[string]any)
	return record
}

func demodeskDataObject(payload any) map[string]any {
	return demodeskObject(demodeskObject(payload)["data"])
}

func demodeskDataArray(payload any) []any {
	items, _ := demodeskObject(payload)["data"].([]any)
	return items
}

func demodeskJSONOrNil(raw []byte) any {
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil
	}
	return value
}

func demodeskErrorMessage(raw []byte) string {
	record := demodeskJSONOrNil(raw)
	payload, ok := record.(map[string]any)
	if !ok {
		return strings.TrimSpace(string(raw))
	}
	if nested, ok := payload["error"].(map[string]any); ok {
		if message, ok := nested["message"].(string); ok && message != "" {
			return message
		}
		if code, ok := nested["code"].(string); ok && code != "" {
			return code
		}
	}
	if message, ok := payload["message"].(string); ok && message != "" {
		return message
	}

	return strings.TrimSpace(string(raw))
}
