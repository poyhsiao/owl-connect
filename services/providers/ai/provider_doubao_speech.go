package ai

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	doubaoSpeechBaseURL        = "https://openspeech.bytedance.com/api/v3"
	doubaoSpeechTTSSuccess     = 20000000
	doubaoSpeechSTTProcessing1 = 20000001
	doubaoSpeechSTTProcessing2 = 20000002
	doubaoSpeechTTSResource    = "seed-tts-2.0"
	doubaoSpeechSTTResource    = "volc.seedasr.auc"
)

// DoubaoSpeechExecutor implements Doubao Speech TTS and STT actions.
type DoubaoSpeechExecutor struct {
	Client  *http.Client
	BaseURL string
}

func NewDoubaoSpeechExecutor() *DoubaoSpeechExecutor { return &DoubaoSpeechExecutor{} }

func (e *DoubaoSpeechExecutor) baseURL() string {
	if e.BaseURL != "" {
		return e.BaseURL
	}

	return doubaoSpeechBaseURL
}

func (e *DoubaoSpeechExecutor) client() *http.Client {
	if e.Client != nil {
		return e.Client
	}

	return http.DefaultClient
}

func (e *DoubaoSpeechExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "doubao_speech.submit_tts", "doubao_speech.get_tts",
		"doubao_speech.submit_stt", "doubao_speech.get_stt":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Doubao Speech", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "doubao_speech.submit_tts":
		text, err := providers.ProviderInputString(req.Input, "text")
		if err != nil {
			return nil, err
		}
		voice, err := providers.ProviderInputString(req.Input, "voice")
		if err != nil {
			return nil, err
		}
		format := providers.ProviderOptionalString(req.Input, "format")
		if format == "" {
			format = "mp3"
		}
		body := map[string]any{"req_params": map[string]any{
			"text": text, "speaker": voice, "audio_params": map[string]any{"format": format},
		}}
		payload, err := e.request(ctx, auth, secret, "tts/submit", doubaoSpeechTTSResource, providers.RandomUUID(), "", body)
		if err != nil {
			return nil, err
		}
		record, err := doubaoSpeechRecord(payload, "TTS submit response")
		if err != nil {
			return nil, err
		}
		if err := doubaoSpeechCheckTTSCode(record, secret); err != nil {
			return nil, err
		}
		data, err := doubaoSpeechRecord(record["data"], "TTS submit data")
		if err != nil {
			return nil, err
		}
		taskID, err := doubaoSpeechRequiredString(data, "task_id")
		if err != nil {
			return nil, err
		}

		return map[string]any{"taskId": taskID}, nil
	case "doubao_speech.get_tts":
		taskID, err := providers.ProviderInputString(req.Input, "taskId")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, secret, "tts/query", doubaoSpeechTTSResource, providers.RandomUUID(), "", map[string]any{"task_id": taskID})
		if err != nil {
			return nil, err
		}
		record, err := doubaoSpeechRecord(payload, "TTS query response")
		if err != nil {
			return nil, err
		}
		if err := doubaoSpeechCheckTTSCode(record, secret); err != nil {
			return nil, err
		}
		data, err := doubaoSpeechRecord(record["data"], "TTS query data")
		if err != nil {
			return nil, err
		}
		status, ok, err := providers.ProviderOptionalInt(map[string]any{"v": data["task_status"]}, "v")
		if err != nil || !ok || status != 2 {
			return map[string]any{"taskId": taskID, "state": "processing"}, nil
		}
		audioURL, err := doubaoSpeechRequiredString(data, "audio_url")
		if err != nil {
			return nil, err
		}
		out := map[string]any{"taskId": taskID, "state": "succeeded", "audioUrl": audioURL}
		for _, field := range []struct{ target, source string }{
			{"urlExpiresAt", "url_expire_time"}, {"requestedTextLength", "req_text_length"},
			{"synthesizedTextLength", "synthesize_text_length"},
		} {
			if value, ok, err := providers.ProviderOptionalInt(map[string]any{"v": data[field.source]}, "v"); err == nil && ok {
				out[field.target] = value
			}
		}

		return out, nil
	case "doubao_speech.submit_stt":
		audioURL, err := providers.ProviderInputString(req.Input, "audioUrl")
		if err != nil {
			return nil, err
		}
		format, err := providers.ProviderInputString(req.Input, "format")
		if err != nil {
			return nil, err
		}
		request := map[string]any{
			"model_name": "bigmodel", "enable_itn": true, "enable_punc": true,
			"enable_ddc": true, "show_utterances": true,
			"enable_speaker_info": req.Input["enableSpeakerInfo"] == true,
		}
		if language := providers.ProviderOptionalString(req.Input, "language"); language != "" {
			request["language"] = language
		}
		body := map[string]any{
			"user":    map[string]any{"uid": "oomol-connector"},
			"audio":   map[string]any{"url": audioURL, "format": format},
			"request": request,
		}
		taskID := providers.RandomUUID()
		if _, err := e.request(ctx, auth, secret, "auc/bigmodel/submit", doubaoSpeechSTTResource, taskID, "-1", body); err != nil {
			return nil, err
		}

		return map[string]any{"taskId": taskID}, nil
	default:
		taskID, err := providers.ProviderInputString(req.Input, "taskId")
		if err != nil {
			return nil, err
		}
		payload, statusCode, err := e.requestWithStatus(ctx, auth, secret, "auc/bigmodel/query", doubaoSpeechSTTResource, taskID, "", map[string]any{})
		if err != nil {
			return nil, err
		}
		if statusCode == doubaoSpeechSTTProcessing1 || statusCode == doubaoSpeechSTTProcessing2 {
			return map[string]any{"taskId": taskID, "state": "processing"}, nil
		}
		record, err := doubaoSpeechRecord(payload, "STT query response")
		if err != nil {
			return nil, err
		}
		result, err := doubaoSpeechRecord(record["result"], "STT query result")
		if err != nil {
			return nil, err
		}
		text, err := doubaoSpeechRequiredString(result, "text")
		if err != nil {
			return nil, err
		}
		out := map[string]any{"taskId": taskID, "state": "succeeded", "text": text}
		if utterances, ok := result["utterances"].([]any); ok {
			normalized := make([]any, 0, len(utterances))
			for _, item := range utterances {
				utterance, err := doubaoSpeechRecord(item, "STT utterance")
				if err != nil {
					return nil, err
				}
				utteranceText, err := doubaoSpeechRequiredString(utterance, "text")
				if err != nil {
					return nil, err
				}
				start, _, _ := providers.ProviderOptionalInt(map[string]any{"v": utterance["start_time"]}, "v")
				end, _, _ := providers.ProviderOptionalInt(map[string]any{"v": utterance["end_time"]}, "v")
				normalized = append(normalized, map[string]any{"text": utteranceText, "startTime": start, "endTime": end})
			}
			out["utterances"] = normalized
		}
		if info, ok := record["audio_info"].(map[string]any); ok {
			if duration, ok, err := providers.ProviderOptionalInt(map[string]any{"v": info["duration"]}, "v"); err == nil && ok {
				out["duration"] = duration
			}
		}

		return out, nil
	}
}

func (e *DoubaoSpeechExecutor) request(ctx context.Context, auth providers.APIKeyAuth, secret, path, resourceID, requestID, sequence string, body any) (any, error) {
	payload, _, err := e.requestWithStatus(ctx, auth, secret, path, resourceID, requestID, sequence, body)

	return payload, err
}

func (e *DoubaoSpeechExecutor) requestWithStatus(ctx context.Context, auth providers.APIKeyAuth, secret, path, resourceID, requestID, sequence string, body any) (any, int, error) {
	headers := map[string]string{
		auth.HeaderName:     auth.HeaderValue,
		"x-api-resource-id": resourceID,
		"x-api-request-id":  requestID,
	}
	if sequence != "" {
		headers["x-api-sequence"] = sequence
	}
	var responseHeader http.Header
	raw, status, err := providers.DoProviderCall(ctx, e.client(), providers.ProviderCall{
		Method: http.MethodPost, URL: e.baseURL() + "/" + path, Body: body,
		Headers: headers, ResponseHeader: &responseHeader,
	})
	if err != nil {
		return nil, 0, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, 0, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		message := doubaoSpeechErrorMessage(payload)
		if message == "" {
			message = fmt.Sprintf("Doubao Speech request failed with HTTP %d", status)
		}
		return nil, 0, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	if statusCodeHeader := responseHeader.Get("x-api-status-code"); statusCodeHeader != "" {
		code, err := strconv.Atoi(strings.TrimSpace(statusCodeHeader))
		if err != nil {
			return nil, 0, contract.Errorf(contract.ErrProviderRequest, "Doubao Speech returned no valid X-Api-Status-Code header")
		}
		if code < doubaoSpeechTTSSuccess || code > doubaoSpeechSTTProcessing2 {
			return nil, 0, doubaoSpeechCodeError(code, responseHeader.Get("x-api-message"), secret)
		}

		return payload, code, nil
	}

	return payload, 0, nil
}

func doubaoSpeechCheckTTSCode(record map[string]any, secret string) error {
	code, ok, err := providers.ProviderOptionalInt(map[string]any{"v": record["code"]}, "v")
	if err != nil || !ok || code != doubaoSpeechTTSSuccess {
		message := "Doubao Speech TTS request failed"
		if text, ok := record["message"].(string); ok && text != "" {
			message = text
		}
		return doubaoSpeechCodeError(code, message, secret)
	}

	return nil
}

func doubaoSpeechCodeError(code int, message string, secret string) error {
	if message == "" {
		message = "Doubao Speech request failed"
	}
	switch code {
	case 40000000, 40000001, 40000002, 45000001, 45000002, 45000151:
		return providers.ProviderRedactError(contract.Errorf(contract.ErrInvalidInput, "%s", message), secret)
	case 55000031:
		return providers.ProviderRedactError(providers.ProviderStatusError(http.StatusTooManyRequests, message), secret)
	default:
		return providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, message), secret)
	}
}

func doubaoSpeechErrorMessage(payload any) string {
	if record, ok := payload.(map[string]any); ok {
		if text, ok := record["message"].(string); ok && strings.TrimSpace(text) != "" {
			return text
		}
	}

	return ""
}

func doubaoSpeechRecord(value any, label string) (map[string]any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s must be an object", label)
	}

	return record, nil
}

func doubaoSpeechRequiredString(record map[string]any, key string) (string, error) {
	text, ok := record[key].(string)
	if !ok || strings.TrimSpace(text) == "" {
		return "", contract.Errorf(contract.ErrProviderRequest, "Doubao Speech response is missing %s", key)
	}

	return text, nil
}
