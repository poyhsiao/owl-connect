package ai

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/url"

	"app/services/contract"
	"app/services/providers"
)

const (
	groqcloudAPIBaseURL             = "https://api.groq.com/openai/v1"
	groqcloudAudioAttachmentMax     = 25 * 1024 * 1024
	groqcloudAudioModelWhisperV3    = "whisper-large-v3"
	groqcloudAudioModelWhisperTurbo = "whisper-large-v3-turbo"
	groqcloudAudioFormatJSON        = "json"
	groqcloudAudioFormatVerbose     = "verbose_json"
)

type groqcloudExecutor struct {
	client  *http.Client
	baseURL string
}

func NewGroqcloudExecutor() *groqcloudExecutor {
	return &groqcloudExecutor{client: http.DefaultClient, baseURL: groqcloudAPIBaseURL}
}

func (e *groqcloudExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "GroqCloud", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	var call providers.ProviderCall
	call.Headers = map[string]string{auth.HeaderName: auth.HeaderValue, "accept": "application/json"}

	switch req.ActionID {
	case "groqcloud.list_models":
		call.Method, call.URL = http.MethodGet, e.baseURL+"/models"
	case "groqcloud.get_model":
		model, err := providers.ProviderInputString(req.Input, "model")
		if err != nil {
			return nil, err
		}
		call.Method, call.URL = http.MethodGet, e.baseURL+"/models/"+url.PathEscape(model)
	case "groqcloud.create_chat_completion":
		if req.Input["stream"] == true {
			return nil, contract.Errorf(contract.ErrInvalidInput, "stream=true is not supported by connector actions.")
		}
		if _, err := providers.ProviderInputString(req.Input, "model"); err != nil {
			return nil, err
		}
		if _, ok := req.Input["messages"].([]any); !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "messages must be an array.")
		}
		call.Method, call.URL, call.Body = http.MethodPost, e.baseURL+"/chat/completions", req.Input
	case "groqcloud.create_audio_transcription", "groqcloud.create_audio_translation":
		isTranslation := req.ActionID == "groqcloud.create_audio_translation"
		form, err := groqcloudAudioForm(req.Input, isTranslation)
		if err != nil {
			return nil, err
		}
		path := "/audio/transcriptions"
		if isTranslation {
			path = "/audio/translations"
		}
		call.Method, call.URL, call.Multipart = http.MethodPost, e.baseURL+path, form
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(groqcloudErrorMessage(payload, status), secret))
	}
	if parseErr != nil {
		return nil, parseErr
	}

	return payload, nil
}

func groqcloudAudioForm(input map[string]any, translation bool) (*providers.MultipartBody, error) {
	model, err := providers.ProviderInputString(input, "model")
	if err != nil {
		return nil, err
	}
	if translation && model != groqcloudAudioModelWhisperV3 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "model must be whisper-large-v3 for translations.")
	}
	if !translation && model != groqcloudAudioModelWhisperV3 && model != groqcloudAudioModelWhisperTurbo {
		return nil, contract.Errorf(contract.ErrInvalidInput, "model is not a supported GroqCloud transcription model.")
	}
	fileRecord, ok := input["file"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "file is required.")
	}
	fileURL := providers.ProviderOptionalString(fileRecord, "url")
	base64Content := providers.ProviderOptionalString(fileRecord, "content_base64")
	if (fileURL == "") == (base64Content == "") {
		return nil, contract.Errorf(contract.ErrInvalidInput, "file must include exactly one of url or content_base64.")
	}
	format := providers.ProviderOptionalString(input, "response_format")
	if format != "" && format != groqcloudAudioFormatJSON && format != groqcloudAudioFormatVerbose {
		return nil, contract.Errorf(contract.ErrInvalidInput, "response_format must be json or verbose_json.")
	}
	if input["timestamp_granularities"] != nil && format != groqcloudAudioFormatVerbose {
		return nil, contract.Errorf(contract.ErrInvalidInput, "timestamp_granularities requires response_format=verbose_json.")
	}

	parts := []providers.MultipartPart{{Name: "model", Content: []byte(model)}}
	if base64Content != "" {
		name, err := providers.ProviderInputString(fileRecord, "name")
		if err != nil {
			return nil, err
		}
		decoded, err := base64.StdEncoding.DecodeString(base64Content)
		if err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "file.content_base64 is not valid base64.")
		}
		if len(decoded) > groqcloudAudioAttachmentMax {
			return nil, contract.Errorf(contract.ErrInvalidInput, "file.content_base64 exceeds 25 MiB.")
		}
		mimetype := providers.ProviderOptionalString(fileRecord, "mimetype")
		if mimetype == "" {
			mimetype = "application/octet-stream"
		}
		parts = append(parts, providers.MultipartPart{
			Name: "file", FileName: name, ContentType: mimetype, Content: decoded,
		})
	} else {
		parsed, err := url.Parse(fileURL)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "file.url must be an http or https URL.")
		}
		parts = append(parts, providers.MultipartPart{Name: "url", Content: []byte(fileURL)})
	}

	for _, key := range []string{"language", "prompt", "response_format", "temperature"} {
		if value, ok := input[key]; ok && value != nil {
			parts = append(parts, providers.MultipartPart{Name: key, Content: []byte(providers.ProviderStringValue(value))})
		}
	}
	if granularities, ok := input["timestamp_granularities"].([]any); ok {
		for _, item := range granularities {
			if text := providers.ProviderStringValue(item); text != "" {
				parts = append(parts, providers.MultipartPart{Name: "timestamp_granularities[]", Content: []byte(text)})
			}
		}
	}

	return &providers.MultipartBody{Parts: parts}, nil
}

func groqcloudErrorMessage(payload any, status int) string {
	record, _ := payload.(map[string]any)
	if nested, ok := record["error"].(map[string]any); ok {
		for _, key := range []string{"message", "code", "type"} {
			if text, ok := nested[key].(string); ok && text != "" {
				return text
			}
		}
	}
	if text, ok := record["message"].(string); ok && text != "" {
		return text
	}

	return fmt.Sprintf("GroqCloud request failed with status %d", status)
}
