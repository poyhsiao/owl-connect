package ai

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	openaiAPIBaseURL         = "https://api.openai.com/v1"
	openaiAudioSourceMaxSize = 25 * 1024 * 1024
)

type openaiExecutor struct {
	client  *http.Client
	baseURL string
}

func NewOpenaiExecutor() *openaiExecutor {
	return &openaiExecutor{client: http.DefaultClient, baseURL: openaiAPIBaseURL}
}

func (e *openaiExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "OpenAI", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	method := http.MethodGet
	var path string
	query := url.Values{}
	var body any
	var multipart *providers.MultipartBody
	var accept string
	switch req.ActionID {
	case "openai.list_models":
		path = "/models"
	case "openai.get_model":
		model, err := providers.ProviderInputString(req.Input, "model")
		if err != nil {
			return nil, err
		}
		path = "/models/" + providers.JSEncode(model)
	case "openai.create_response":
		if req.Input["stream"] == true {
			return nil, contract.Errorf(contract.ErrInvalidInput, "stream=true is not supported by connector actions.")
		}
		method, path, body = http.MethodPost, "/responses", openaiCompactBody(req.Input)
	case "openai.get_response":
		id, err := providers.ProviderInputString(req.Input, "response_id")
		if err != nil {
			return nil, err
		}
		path = "/responses/" + providers.JSEncode(id)
		openaiAppendQuery(query, "include", req.Input["include"])
	case "openai.list_input_items":
		id, err := providers.ProviderInputString(req.Input, "response_id")
		if err != nil {
			return nil, err
		}
		path = "/responses/" + providers.JSEncode(id) + "/input_items"
		for _, key := range []string{"after", "include", "limit", "order"} {
			openaiAppendQuery(query, key, req.Input[key])
		}
	case "openai.get_input_token_counts":
		method, path, body = http.MethodPost, "/responses/input_tokens", openaiCompactBody(req.Input)
	case "openai.create_embeddings":
		method, path, body = http.MethodPost, "/embeddings", openaiCompactBody(req.Input)
	case "openai.create_moderation":
		method, path, body = http.MethodPost, "/moderations", openaiCompactBody(req.Input)
	case "openai.create_image":
		if req.Input["stream"] == true {
			return nil, contract.Errorf(contract.ErrInvalidInput, "stream=true is not supported by connector actions.")
		}
		method, path, body = http.MethodPost, "/images/generations", openaiCompactBody(req.Input)
	case "openai.create_speech":
		if req.Input["stream_format"] == "sse" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "stream_format=sse is not supported by connector actions.")
		}
		method, path, body, accept = http.MethodPost, "/audio/speech", openaiCompactBody(req.Input), "*/*"
	case "openai.create_audio_transcription", "openai.create_audio_translation":
		if req.ActionID == "openai.create_audio_transcription" && req.Input["stream"] == true {
			return nil, contract.Errorf(contract.ErrInvalidInput, "stream=true is not supported by connector actions.")
		}
		method, path = http.MethodPost, "/audio/transcriptions"
		if req.ActionID == "openai.create_audio_translation" {
			path = "/audio/translations"
		}
		multipart, err = e.openaiAudioMultipart(ctx, req.Input, req.ActionID == "openai.create_audio_transcription")
		if err != nil {
			return nil, err
		}
	case "openai.create_batch":
		method, path, body = http.MethodPost, "/batches", openaiCompactBody(req.Input)
	case "openai.get_batch", "openai.cancel_batch":
		id, err := providers.ProviderInputString(req.Input, "batch_id")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodGet, "/batches/"+providers.JSEncode(id)
		if req.ActionID == "openai.cancel_batch" {
			method, path = http.MethodPost, path+"/cancel"
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{"Authorization": auth.HeaderValue}
	if accept != "" {
		headers["accept"] = accept
	}
	responseHeaders := http.Header{}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:         method,
		URL:            target,
		Body:           body,
		Multipart:      multipart,
		Headers:        headers,
		ResponseHeader: &responseHeaders,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, decodeErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := openaiErrorMessage(payload)
		if message == "" {
			message = strings.TrimSpace(string(raw))
		}
		if message == "" {
			message = http.StatusText(status)
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}

	switch req.ActionID {
	case "openai.create_speech":
		contentType := strings.TrimSpace(strings.SplitN(responseHeaders.Get("content-type"), ";", 2)[0])
		if contentType == "" {
			contentType = openaiSpeechContentType(req.Input["response_format"])
		}
		return map[string]any{
			"content_base64": base64.StdEncoding.EncodeToString(raw),
			"content_type":   contentType,
		}, nil
	case "openai.create_audio_transcription", "openai.create_audio_translation":
		contentType := strings.TrimSpace(strings.SplitN(responseHeaders.Get("content-type"), ";", 2)[0])
		if contentType == "application/json" {
			return payload, nil
		}
		return map[string]any{"text": string(raw)}, nil
	default:
		if decodeErr != nil {
			return nil, providers.ProviderRedactError(decodeErr, secret)
		}
		return payload, nil
	}
}

func openaiCompactBody(input map[string]any) map[string]any {
	body := make(map[string]any, len(input))
	for key, value := range input {
		if value != nil {
			body[key] = value
		}
	}

	return body
}

func openaiAppendQuery(query url.Values, key string, value any) {
	switch typed := value.(type) {
	case nil:
		return
	case []any:
		for _, item := range typed {
			openaiAppendQuery(query, key, item)
		}
	case map[string]any:
		raw, err := json.Marshal(typed)
		if err == nil {
			query.Add(key, string(raw))
		}
	default:
		query.Add(key, fmt.Sprint(typed))
	}
}

func (e *openaiExecutor) openaiAudioMultipart(ctx context.Context, input map[string]any, transcription bool) (*providers.MultipartBody, error) {
	file, ok := input["file"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "file is required.")
	}
	name, _ := file["name"].(string)
	if strings.TrimSpace(name) == "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "file.name is required.")
	}
	contentBase64, hasBase64 := file["content_base64"].(string)
	_, hasURL := file["url"].(string)
	if hasBase64 == hasURL {
		return nil, contract.Errorf(contract.ErrInvalidInput, "provide exactly one of file.url or file.content_base64.")
	}
	var content []byte
	var mimeType string
	if hasBase64 {
		decoded, err := base64.StdEncoding.DecodeString(contentBase64)
		if err != nil || len(decoded) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "file.content_base64 must be valid base64.")
		}
		if len(decoded) > openaiAudioSourceMaxSize {
			return nil, contract.Errorf(contract.ErrInvalidInput, "file.content_base64 exceeds %d bytes.", openaiAudioSourceMaxSize)
		}
		content = decoded
	} else {
		fileURL, _ := file["url"].(string)
		parsed, err := url.Parse(fileURL)
		if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Hostname() == "" || parsed.User != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "file.url must be an absolute http or https URL.")
		}
		if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "file.url must not target a private address.")
		}
		sourceRequest, err := http.NewRequestWithContext(ctx, http.MethodGet, fileURL, nil)
		if err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "file.url is invalid.")
		}
		sourceResponse, err := providers.ProviderHTTPClient(ctx, e.client).Do(sourceRequest)
		if err != nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Failed to fetch file.url: %s.", err)
		}
		defer sourceResponse.Body.Close()
		if sourceResponse.StatusCode < 200 || sourceResponse.StatusCode >= 300 {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Failed to fetch file.url: HTTP %d.", sourceResponse.StatusCode)
		}
		content, err = io.ReadAll(io.LimitReader(sourceResponse.Body, openaiAudioSourceMaxSize+1))
		if err != nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Failed to read file.url: %s.", err)
		}
		if len(content) > openaiAudioSourceMaxSize {
			return nil, contract.Errorf(contract.ErrInvalidInput, "file.url exceeds %d bytes.", openaiAudioSourceMaxSize)
		}
		mimeType = strings.TrimSpace(strings.SplitN(sourceResponse.Header.Get("content-type"), ";", 2)[0])
	}
	if mimeType == "" {
		mimeType, _ = file["mimetype"].(string)
	}
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	parts := []providers.MultipartPart{{
		Name: "file", FileName: name, ContentType: mimeType, Content: content,
	}}
	arrayFields := map[string]string{}
	if transcription {
		arrayFields = map[string]string{"include": "include[]", "timestamp_granularities": "timestamp_granularities[]"}
	}
	for key, value := range input {
		if key == "file" || value == nil {
			continue
		}
		if items, ok := value.([]any); ok {
			field := key
			if mapped, ok := arrayFields[key]; ok {
				field = mapped
			}
			for _, item := range items {
				parts = append(parts, providers.MultipartPart{Name: field, Content: []byte(openaiMultipartScalar(item))})
			}
			continue
		}
		parts = append(parts, providers.MultipartPart{Name: key, Content: []byte(openaiMultipartScalar(value))})
	}

	return &providers.MultipartBody{Parts: parts}, nil
}

func openaiMultipartScalar(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case float64, int, bool:
		return providers.ProviderStringValue(typed)
	default:
		raw, err := json.Marshal(value)
		if err != nil {
			return ""
		}
		return string(raw)
	}
}

func openaiSpeechContentType(format any) string {
	switch format {
	case "wav":
		return "audio/wav"
	case "opus":
		return "audio/opus"
	case "aac":
		return "audio/aac"
	case "flac":
		return "audio/flac"
	case "pcm":
		return "audio/pcm"
	default:
		return "audio/mpeg"
	}
}

func openaiErrorMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	if nested, ok := record["error"].(map[string]any); ok {
		if message, ok := nested["message"].(string); ok && strings.TrimSpace(message) != "" {
			return strings.TrimSpace(message)
		}
	}
	if message, ok := record["message"].(string); ok && strings.TrimSpace(message) != "" {
		return strings.TrimSpace(message)
	}

	return ""
}
