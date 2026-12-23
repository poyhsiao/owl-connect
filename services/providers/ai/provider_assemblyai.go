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

const assemblyaiBaseURL = "https://api.assemblyai.com/v2"

// assemblyaiExecutor implements the AssemblyAI transcription actions.
type assemblyaiExecutor struct {
	client  *http.Client
	baseURL string
}

func NewAssemblyaiExecutor() *assemblyaiExecutor {
	return &assemblyaiExecutor{client: http.DefaultClient, baseURL: assemblyaiBaseURL}
}

func (e *assemblyaiExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	method, path, params, body, err := assemblyaiRequest(req.ActionID, req.Input)
	if err != nil {
		return nil, err
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "AssemblyAI", providers.APIKeyHeader("Authorization", ""))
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
		message := assemblyaiErrorMessage(payload, status)
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(message, secret))
	}
	if parseErr != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "AssemblyAI returned invalid JSON")
	}

	return assemblyaiOutput(req.ActionID, payload), nil
}

func assemblyaiRequest(actionID string, input map[string]any) (string, string, url.Values, map[string]any, error) {
	name := strings.TrimPrefix(actionID, "assemblyai.")
	params := url.Values{}
	switch name {
	case "create_transcript":
		audioURL, err := providers.ProviderInputString(input, "audioUrl")
		if err != nil {
			return "", "", nil, nil, err
		}
		body := map[string]any{"audio_url": audioURL}
		for name, key := range map[string]string{
			"speechModel": "speech_model", "languageCode": "language_code",
			"webhookUrl": "webhook_url", "webhookAuthHeaderName": "webhook_auth_header_name",
			"webhookAuthHeaderValue": "webhook_auth_header_value",
		} {
			if value := providers.ProviderOptionalString(input, name); value != "" {
				body[key] = value
			}
		}
		for name, key := range map[string]string{
			"languageDetection": "language_detection", "punctuate": "punctuate",
			"formatText": "format_text", "speakerLabels": "speaker_labels",
			"multichannel": "multichannel", "filterProfanity": "filter_profanity",
			"autoHighlights": "auto_highlights", "sentimentAnalysis": "sentiment_analysis",
			"entityDetection": "entity_detection",
		} {
			if value, ok := input[name].(bool); ok {
				body[key] = value
			}
		}
		for name, key := range map[string]string{
			"speakersExpected": "speakers_expected", "audioStartFrom": "audio_start_from", "audioEndAt": "audio_end_at",
		} {
			if value, ok, err := providers.ProviderOptionalInt(input, name); err != nil {
				return "", "", nil, nil, err
			} else if ok {
				body[key] = value
			}
		}

		return http.MethodPost, "/transcript", nil, body, nil
	case "get_transcript", "delete_transcript", "get_transcript_sentences", "get_transcript_paragraphs":
		id, err := providers.ProviderInputString(input, "transcriptId")
		if err != nil {
			return "", "", nil, nil, err
		}
		path := "/transcript/" + providers.JSEncode(id)
		method := http.MethodGet
		switch name {
		case "delete_transcript":
			method = http.MethodDelete
		case "get_transcript_sentences":
			path += "/sentences"
		case "get_transcript_paragraphs":
			path += "/paragraphs"
		}

		return method, path, nil, nil, nil
	case "list_transcripts":
		if limit, ok, err := providers.ProviderOptionalInt(input, "limit"); err != nil {
			return "", "", nil, nil, err
		} else if ok {
			if limit <= 0 {
				return "", "", nil, nil, contract.Errorf(contract.ErrInvalidInput, "limit must be a positive integer")
			}
			params.Set("limit", strconv.Itoa(limit))
		}
		for name, key := range map[string]string{
			"status": "status", "createdOn": "created_on", "beforeId": "before_id", "afterId": "after_id",
		} {
			if value := providers.ProviderOptionalString(input, name); value != "" {
				params.Set(key, value)
			}
		}

		return http.MethodGet, "/transcript", params, nil, nil
	default:
		return "", "", nil, nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", actionID)
	}
}

func assemblyaiOutput(actionID string, payload any) any {
	switch strings.TrimPrefix(actionID, "assemblyai.") {
	case "create_transcript", "get_transcript", "delete_transcript":
		return map[string]any{"transcript": assemblyaiNormalizeTranscript(payload)}
	case "list_transcripts":
		return assemblyaiNormalizeTranscriptList(payload)
	case "get_transcript_sentences":
		return assemblyaiNormalizeSegments(payload, "sentences")
	case "get_transcript_paragraphs":
		return assemblyaiNormalizeSegments(payload, "paragraphs")
	default:
		return payload
	}
}

func assemblyaiErrorMessage(payload any, status int) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	if object, ok := payload.(map[string]any); ok {
		for _, name := range []string{"error", "message", "detail"} {
			if text, ok := object[name].(string); ok && text != "" {
				return text
			}
		}
	}

	return "AssemblyAI request failed with status " + strconv.Itoa(status)
}

func assemblyaiNormalizeTranscript(payload any) map[string]any {
	object, _ := payload.(map[string]any)
	out := map[string]any{}
	for key, value := range object {
		out[key] = value
	}
	out["id"] = assemblyaiNullableString(object["id"])
	out["status"] = assemblyaiNullableString(object["status"])
	out["text"] = assemblyaiNullableString(object["text"])
	out["audio_url"] = assemblyaiNullableString(object["audio_url"])
	out["error"] = assemblyaiNullableString(object["error"])
	out["confidence"] = assemblyaiNullableNumber(object["confidence"])
	out["audio_duration"] = assemblyaiNullableNumber(object["audio_duration"])
	out["language_code"] = assemblyaiNullableString(object["language_code"])
	out["created"] = assemblyaiNullableString(object["created"])
	out["completed"] = assemblyaiNullableString(object["completed"])

	return out
}

func assemblyaiNormalizeTranscriptList(payload any) map[string]any {
	object, _ := payload.(map[string]any)
	transcripts := []any{}
	if items, ok := object["transcripts"].([]any); ok {
		for _, item := range items {
			transcripts = append(transcripts, assemblyaiNormalizeTranscript(item))
		}
	}

	return map[string]any{
		"transcripts": transcripts,
		"pageDetails": assemblyaiNormalizePageDetails(object["page_details"]),
		"raw":         object,
	}
}

func assemblyaiNormalizePageDetails(payload any) map[string]any {
	object, _ := payload.(map[string]any)
	out := map[string]any{}
	for key, value := range object {
		out[key] = value
	}
	out["limit"] = assemblyaiNullableInteger(object["limit"])
	out["result_count"] = assemblyaiNullableInteger(object["result_count"])
	out["current_url"] = assemblyaiNullableString(object["current_url"])
	out["prev_url"] = assemblyaiNullableString(object["prev_url"])
	out["next_url"] = assemblyaiNullableString(object["next_url"])

	return out
}

func assemblyaiNormalizeSegments(payload any, key string) map[string]any {
	object, _ := payload.(map[string]any)
	segments := []any{}
	if items, ok := object[key].([]any); ok {
		for _, item := range items {
			segments = append(segments, assemblyaiNormalizeTextSegment(item))
		}
	}

	return map[string]any{
		"id":            assemblyaiNullableString(object["id"]),
		"confidence":    assemblyaiNullableNumber(object["confidence"]),
		"audioDuration": assemblyaiNullableNumber(object["audio_duration"]),
		key:             segments,
		"raw":           object,
	}
}

func assemblyaiNormalizeTextSegment(payload any) map[string]any {
	object, _ := payload.(map[string]any)
	out := map[string]any{}
	for key, value := range object {
		out[key] = value
	}
	out["text"] = assemblyaiNullableString(object["text"])
	out["start"] = assemblyaiNullableInteger(object["start"])
	out["end"] = assemblyaiNullableInteger(object["end"])
	out["confidence"] = assemblyaiNullableNumber(object["confidence"])
	out["speaker"] = assemblyaiNullableString(object["speaker"])
	words := []any{}
	if items, ok := object["words"].([]any); ok {
		for _, item := range items {
			words = append(words, assemblyaiNormalizeWord(item))
		}
	}
	out["words"] = words

	return out
}

func assemblyaiNormalizeWord(payload any) map[string]any {
	object, _ := payload.(map[string]any)
	out := map[string]any{}
	for key, value := range object {
		out[key] = value
	}
	out["text"] = assemblyaiNullableString(object["text"])
	out["start"] = assemblyaiNullableInteger(object["start"])
	out["end"] = assemblyaiNullableInteger(object["end"])
	out["confidence"] = assemblyaiNullableNumber(object["confidence"])
	out["speaker"] = assemblyaiNullableString(object["speaker"])

	return out
}

func assemblyaiNullableString(value any) any {
	if text, ok := value.(string); ok {
		return text
	}

	return nil
}

func assemblyaiNullableNumber(value any) any {
	switch number := value.(type) {
	case float64:
		return number
	case int:
		return float64(number)
	default:
		return nil
	}
}

func assemblyaiNullableInteger(value any) any {
	if number, ok := value.(float64); ok && number == float64(int64(number)) {
		return int(number)
	}

	return nil
}

// assemblyaiProxy forwards caller requests to the AssemblyAI API with the
// stored key.
type assemblyaiProxy struct {
	forward *providers.HTTPProxyExecutor
	baseURL string
}

func NewAssemblyaiProxy() *assemblyaiProxy {
	return &assemblyaiProxy{
		forward: &providers.HTTPProxyExecutor{
			MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
			Authorize:        func(apiKey string) (string, string) { return "Authorization", apiKey },
			Headers: func(string) map[string]string {
				return map[string]string{"accept": "application/json"}
			},
		},
		baseURL: assemblyaiBaseURL,
	}
}

func (p *assemblyaiProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	auth, _, err := providers.ResolveAPIKeySecret(req.Credentials, "AssemblyAI", providers.APIKeyHeader("Authorization", ""))
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": p.baseURL, "apiKey": auth.HeaderValue})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The AssemblyAI Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return p.forward.Proxy(ctx, req)
}
