package ai

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	stabilityAIAPIBaseURL      = "https://api.stability.ai"
	stabilityAITextToAudioPath = "/v2beta/audio/stable-audio-2/text-to-audio"
)

type stabilityAIExecutor struct {
	client  *http.Client
	baseURL string
	upload  providers.TransitUploader
}

func NewStabilityAIExecutor(upload providers.TransitUploader) *stabilityAIExecutor {
	return &stabilityAIExecutor{client: http.DefaultClient, baseURL: stabilityAIAPIBaseURL, upload: upload}
}

func (e *stabilityAIExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	apiKey, err := providers.ProviderAPIKey(req.Credentials, "Stability AI", true)
	if err != nil {
		return nil, err
	}
	if req.ActionID != "stabilityai.text_to_audio" {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if e.upload == nil {
		return nil, contract.Errorf(contract.ErrPolicyDenied, "Transit file storage is not enabled.")
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	prompt, err := providers.ProviderInputString(input, "prompt")
	if err != nil {
		return nil, err
	}
	model := providers.ProviderOptionalString(input, "model")
	if model == "" {
		model = "stable-audio-2"
	}
	outputFormat := providers.ProviderOptionalString(input, "outputFormat")
	if outputFormat == "" {
		outputFormat = "mp3"
	}
	if steps, ok, err := providers.ProviderOptionalInt(input, "steps"); err != nil {
		return nil, err
	} else if ok {
		switch model {
		case "stable-audio-2":
			if steps < 30 || steps > 100 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "steps must be between 30 and 100 when model is stable-audio-2.")
			}
		case "stable-audio-2.5":
			if steps < 4 || steps > 8 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "steps must be between 4 and 8 when model is stable-audio-2.5.")
			}
		}
	}

	parts := []providers.MultipartPart{{Name: "prompt", Content: []byte(prompt)}}
	for inputKey, formKey := range map[string]string{
		"duration": "duration", "seed": "seed", "steps": "steps",
		"cfgScale": "cfg_scale", "model": "model", "outputFormat": "output_format",
	} {
		if value := providers.ProviderStringValue(input[inputKey]); value != "" {
			parts = append(parts, providers.MultipartPart{Name: formKey, Content: []byte(value)})
		}
	}
	var responseHeader http.Header
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:           http.MethodPost,
		URL:              e.baseURL + stabilityAITextToAudioPath,
		Multipart:        &providers.MultipartBody{Parts: parts},
		Headers:          map[string]string{"authorization": "Bearer " + apiKey, "accept": "audio/*"},
		ResponseHeader:   &responseHeader,
		MaxResponseBytes: 50 << 20,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderJSONErrorMessage(raw, "message", "error", "errors")
		if message == "" {
			message = "Stability AI request failed with " + strconv.Itoa(status) + "."
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), apiKey)
	}
	contentType := responseHeader.Get("content-type")
	if contentType == "" {
		if outputFormat == "wav" {
			contentType = "audio/wav"
		} else {
			contentType = "audio/mpeg"
		}
	}
	extension := "mp3"
	if strings.Contains(contentType, "wav") || outputFormat == "wav" {
		extension = "wav"
	}
	name := "stabilityai-text-to-audio." + extension
	record, err := e.upload(ctx, req.Token, name, raw, contentType)
	if err != nil {
		return nil, err
	}
	fileID := strconv.FormatInt(record.ID, 10)
	out := map[string]any{
		"file": map[string]any{
			"fileId": fileID, "downloadUrl": "/v1/files/" + fileID,
			"sizeBytes": record.Size, "name": record.Filename, "mimeType": contentType,
		},
		"model": model, "outputFormat": outputFormat, "contentType": contentType,
	}
	if seed, err := strconv.Atoi(strings.TrimSpace(responseHeader.Get("seed"))); err == nil {
		out["seed"] = seed
	}
	if reason := strings.TrimSpace(responseHeader.Get("finish-reason")); reason != "" {
		out["finishReason"] = reason
	}
	return out, nil
}
