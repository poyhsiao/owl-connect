package ai

import (
	"context"
	"encoding/base64"
	"net/http"
	"strconv"
	"strings"
	"time"

	"app/models"
	"app/services/contract"
	"app/services/providers"
)

const (
	geminiBaseURL               = "https://generativelanguage.googleapis.com/v1beta"
	geminiDefaultTextModel      = "gemini-2.5-flash"
	geminiDefaultEmbeddingModel = "text-embedding-004"
	geminiDefaultTokenModel     = "gemini-3.6-flash"
	geminiDefaultImageModel     = "gemini-3-pro-image-preview"
	geminiDefaultVideoModel     = "veo-3.0-generate-001"
	geminiDefaultRequestTimeout = 30 * time.Second
)

type geminiExecutor struct {
	client       *http.Client
	baseURL      string
	mediaBaseURL string
	upload       providers.TransitUploader
}

func NewGeminiExecutor(upload providers.TransitUploader) *geminiExecutor {
	return &geminiExecutor{
		client:       http.DefaultClient,
		baseURL:      geminiBaseURL,
		mediaBaseURL: geminiBaseURL,
		upload:       upload,
	}
}

func (e *geminiExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, err := providers.ResolveAPIKey(req.Credentials, "Gemini", providers.APIKeyHeader("x-goog-api-key", ""))
	if err != nil {
		return nil, err
	}
	secret := auth.HeaderValue
	headers := map[string]string{"accept": "application/json", "content-type": "application/json", "x-goog-api-key": secret}
	call := func(method, url string, body any) (map[string]any, error) {
		raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
			Method: method, URL: url, Headers: headers, Body: body, Timeout: geminiDefaultRequestTimeout,
		})
		if err != nil {
			return nil, providers.ProviderRedactError(err, secret)
		}
		payload, decodeErr := providers.ProviderJSONObject(raw, "Gemini")
		if decodeErr != nil {
			return nil, providers.ProviderRedactError(decodeErr, secret)
		}
		if status < 200 || status >= 300 {
			return nil, providers.ProviderRedactError(geminiError(status, payload), secret)
		}
		return payload, nil
	}

	switch req.ActionID {
	case "gemini.list_models":
		payload, err := call(http.MethodGet, e.baseURL+"/models?pageSize=1000", nil)
		if err != nil {
			return nil, err
		}
		models := geminiModelSummaries(payload["models"])
		prefix := providers.ProviderOptionalString(req.Input, "filter_prefix")
		filtered := make([]any, 0, len(models))
		for _, model := range models {
			if prefix == "" || strings.HasPrefix(geminiString(model, "name"), prefix) {
				filtered = append(filtered, model)
			}
		}
		raw := map[string]any{"models": models}
		if token := providers.ProviderOptionalString(req.Input, "pageToken"); token != "" {
			raw["nextPageToken"] = token
		}
		if token, ok := payload["nextPageToken"].(string); ok && token != "" {
			raw["nextPageToken"] = token
		}
		return map[string]any{"raw": raw, "models": filtered}, nil
	case "gemini.generate_content", "gemini.generate_image":
		prompt, err := providers.ProviderInputString(req.Input, "prompt")
		if err != nil {
			return nil, err
		}
		model := geminiModel(req.Input, geminiDefaultImageModel)
		if req.ActionID == "gemini.generate_content" {
			model = geminiModel(req.Input, geminiDefaultTextModel)
		}
		body := map[string]any{
			"contents": []any{map[string]any{"role": "user", "parts": []any{map[string]any{"text": prompt}}}},
		}
		config := geminiGenerationConfig(req.Input)
		if req.ActionID == "gemini.generate_image" {
			imageConfig := geminiCompact(map[string]any{
				"aspectRatio": providers.ProviderOptionalString(req.Input, "aspect_ratio"),
				"imageSize":   providers.ProviderOptionalString(req.Input, "image_size"),
			})
			if len(imageConfig) > 0 {
				config["imageConfig"] = imageConfig
			}
		} else if voice := providers.ProviderOptionalString(req.Input, "voice_name"); voice != "" {
			config["responseModalities"] = []any{"AUDIO"}
			config["speechConfig"] = map[string]any{"voiceConfig": map[string]any{"prebuiltVoiceConfig": map[string]any{"voiceName": voice}}}
		}
		if len(config) > 0 {
			body["generationConfig"] = config
		}
		if instruction := providers.ProviderOptionalString(req.Input, "system_instruction"); instruction != "" {
			body["systemInstruction"] = map[string]any{"parts": []any{map[string]any{"text": instruction}}}
		}
		if safety, ok := req.Input["safety_settings"].([]any); ok {
			body["safetySettings"] = safety
		}
		payload, err := call(http.MethodPost, e.baseURL+"/models/"+providers.JSEncode(model)+":generateContent", body)
		if err != nil {
			return nil, err
		}
		if req.ActionID == "gemini.generate_content" {
			out := map[string]any{"raw": payload}
			if text, ok := geminiExtractText(payload); ok {
				out["text"] = text
			}
			if audio, ok := geminiInlinePart(payload, "audio/"); ok {
				out["mime_type"] = audio["mimeType"]
				out["audio_data"] = audio["data"]
				if _, hasText := out["text"]; !hasText {
					out["message"] = "Gemini returned audio content in audio_data."
				}
			}
			if candidates, ok := payload["candidates"].([]any); ok {
				out["candidates"] = candidates
			}
			if usage, ok := payload["usageMetadata"].(map[string]any); ok {
				out["usage_metadata"] = usage
			} else if usage, ok := payload["usage_metadata"].(map[string]any); ok {
				out["usage_metadata"] = usage
			}
			return out, nil
		}
		inline, hasInline := geminiInlinePart(payload, "image/")
		var data string
		var mimeType string
		if hasInline {
			data, _ = inline["data"].(string)
			mimeType, _ = inline["mimeType"].(string)
		} else if filePart, ok := geminiFilePart(payload, "image/"); ok {
			uri, _ := filePart["fileUri"].(string)
			bytes, downloadedMime, err := e.download(ctx, uri, secret)
			if err != nil {
				return nil, err
			}
			data, mimeType = base64.StdEncoding.EncodeToString(bytes), downloadedMime
		}
		if data == "" || mimeType == "" {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "gemini response did not include a usable image file")
		}
		bytes, err := base64.StdEncoding.DecodeString(data)
		if err != nil {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "gemini image data is not valid base64")
		}
		file, err := e.storeTransit(ctx, req.Token, "gemini-image", mimeType, bytes)
		if err != nil {
			return nil, err
		}
		return map[string]any{"image": file}, nil
	case "gemini.embed_content":
		text, err := providers.ProviderInputString(req.Input, "text")
		if err != nil {
			return nil, err
		}
		body := geminiCompact(map[string]any{
			"content":              map[string]any{"parts": []any{map[string]any{"text": text}}},
			"taskType":             providers.ProviderOptionalString(req.Input, "task_type"),
			"title":                providers.ProviderOptionalString(req.Input, "title"),
			"outputDimensionality": req.Input["output_dimensionality"],
		})
		payload, err := call(http.MethodPost, e.baseURL+"/models/"+providers.JSEncode(geminiModel(req.Input, geminiDefaultEmbeddingModel))+":embedContent", body)
		if err != nil {
			return nil, err
		}
		values := geminiNumberArray(geminiObject(payload["embedding"])["values"])
		if values == nil {
			values = geminiNumberArray(geminiObject(payload["embedding"])["embedding"])
		}
		if values == nil {
			if embeddings, ok := payload["embeddings"].([]any); ok && len(embeddings) > 0 {
				values = geminiNumberArray(geminiObject(embeddings[0])["values"])
			}
		}
		if values == nil {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "gemini response did not include embedding values")
		}
		return map[string]any{"embedding": values, "dimensions": len(values)}, nil
	case "gemini.count_tokens":
		text, err := providers.ProviderInputString(req.Input, "text")
		if err != nil {
			return nil, err
		}
		body := map[string]any{"contents": []any{map[string]any{"role": "user", "parts": []any{map[string]any{"text": text}}}}}
		payload, err := call(http.MethodPost, e.baseURL+"/models/"+providers.JSEncode(geminiModel(req.Input, geminiDefaultTokenModel))+":countTokens", body)
		if err != nil {
			return nil, err
		}
		total := geminiInt(payload["totalTokens"])
		if total == nil {
			total = geminiInt(payload["total_tokens"])
		}
		if total == nil {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "gemini response did not include total token count")
		}
		out := map[string]any{"total_tokens": total}
		for _, key := range []string{"promptTokensDetails", "prompt_tokens_details", "tokenDetails", "token_details"} {
			if details, ok := payload[key].([]any); ok && len(details) > 0 {
				normalized := make([]any, 0, len(details))
				for _, item := range details {
					object := geminiObject(item)
					modality := geminiString(object, "modality")
					if modality == "" {
						modality = geminiString(object, "modalityType")
					}
					if modality == "" {
						modality = geminiString(object, "modality_type")
					}
					if modality == "" {
						modality = "UNKNOWN"
					}
					count := geminiInt(object["tokenCount"])
					if count == nil {
						count = geminiInt(object["token_count"])
					}
					if count == nil {
						count = 0
					}
					normalized = append(normalized, map[string]any{"modality": modality, "token_count": count})
				}
				out["token_details"] = normalized
				break
			}
		}
		return out, nil
	case "gemini.generate_videos":
		prompt, err := providers.ProviderInputString(req.Input, "prompt")
		if err != nil {
			return nil, err
		}
		body := map[string]any{"instances": []any{map[string]any{"prompt": prompt}}}
		params := geminiCompact(map[string]any{
			"aspectRatio":      providers.ProviderOptionalString(req.Input, "aspect_ratio"),
			"durationSeconds":  req.Input["duration_seconds"],
			"negativePrompt":   providers.ProviderOptionalString(req.Input, "negative_prompt"),
			"personGeneration": providers.ProviderOptionalString(req.Input, "person_generation"),
			"resolution":       providers.ProviderOptionalString(req.Input, "resolution"),
			"seed":             req.Input["seed"],
		})
		if len(params) > 0 {
			body["parameters"] = params
		}
		payload, err := call(http.MethodPost, e.baseURL+"/models/"+providers.JSEncode(geminiModel(req.Input, geminiDefaultVideoModel))+":predictLongRunning", body)
		if err != nil {
			return nil, err
		}
		name, _ := payload["name"].(string)
		if name == "" {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "gemini response did not include operation name")
		}
		return map[string]any{"operation_name": name, "raw": payload}, nil
	case "gemini.get_videos_operation", "gemini.wait_for_video":
		operation, err := providers.ProviderInputString(req.Input, "operation_name")
		if err != nil {
			return nil, err
		}
		resource := operation
		if !strings.Contains(resource, "/operations/") {
			resource = "models/" + geminiModel(req.Input, geminiDefaultVideoModel) + "/operations/" + providers.JSEncode(operation)
		} else {
			parts := strings.Split(resource, "/")
			for i, part := range parts {
				if part == "operations" && i+1 < len(parts) {
					parts[i+1] = providers.JSEncode(parts[i+1])
				}
			}
			resource = strings.Join(parts, "/")
		}
		payload, err := call(http.MethodGet, e.baseURL+"/"+resource, nil)
		if err != nil {
			return nil, err
		}
		done := payload["done"] == true
		urls := geminiVideoURLs(payload)
		if req.ActionID == "gemini.get_videos_operation" {
			out := map[string]any{"done": done}
			if errObject := geminiObject(payload["error"]); len(errObject) > 0 {
				out["error"] = errObject
			}
			if response := geminiObject(payload["response"]); len(response) > 0 {
				out["response"] = response
			}
			if len(urls) > 0 {
				values := make([]any, 0, len(urls))
				for _, url := range urls {
					values = append(values, url)
				}
				out["video_urls"] = values
			}
			return out, nil
		}
		if errObject := geminiObject(payload["error"]); len(errObject) > 0 {
			message := geminiString(errObject, "message")
			if message == "" {
				message = "Gemini video operation failed"
			}
			return nil, providers.ProviderStatusError(http.StatusBadGateway, message)
		}
		if done && len(urls) > 0 {
			bytes, mime, err := e.download(ctx, urls[0], secret)
			if err != nil {
				return nil, err
			}
			if mime == "" {
				mime = "video/mp4"
			}
			file, err := e.storeTransit(ctx, req.Token, "gemini-video", mime, bytes)
			if err != nil {
				return nil, err
			}
			return map[string]any{"success": true, "video_file": file}, nil
		}
		if done {
			return map[string]any{"success": false}, nil
		}
		return map[string]any{"success": false, "done": false}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %q is not supported by gemini.", req.ActionID)
	}
}

func geminiModel(input map[string]any, fallback string) string {
	value := providers.ProviderOptionalString(input, "model")
	if value == "" {
		return fallback
	}
	return strings.TrimPrefix(strings.TrimSpace(value), "models/")
}

func geminiGenerationConfig(input map[string]any) map[string]any {
	config := geminiCompact(map[string]any{
		"topK":            reqInt(input, "top_k"),
		"topP":            reqNum(input, "top_p"),
		"temperature":     reqNum(input, "temperature"),
		"maxOutputTokens": reqInt(input, "max_output_tokens"),
	})
	if sequences, ok := input["stop_sequences"].([]any); ok && len(sequences) > 0 {
		config["stopSequences"] = sequences
	}
	return config
}

func reqInt(input map[string]any, key string) any {
	v, ok, _ := providers.ProviderOptionalInt(input, key)
	if !ok {
		return nil
	}
	return v
}

func reqNum(input map[string]any, key string) any {
	v, ok, _ := providers.ProviderOptionalNumber(input, key)
	if !ok {
		return nil
	}
	return v
}

func geminiCompact(fields map[string]any) map[string]any {
	out := make(map[string]any, len(fields))
	for key, value := range fields {
		if value == nil || value == "" {
			continue
		}
		out[key] = value
	}
	return out
}

func geminiObject(value any) map[string]any {
	object, _ := value.(map[string]any)
	return object
}

func geminiString(object map[string]any, key string) string {
	text, _ := object[key].(string)
	return text
}

func geminiInt(value any) any {
	number, ok := value.(float64)
	if !ok {
		return nil
	}
	return number
}

func geminiNumberArray(value any) []any {
	items, ok := value.([]any)
	if !ok {
		return nil
	}
	out := make([]any, 0, len(items))
	for _, item := range items {
		if _, ok := item.(float64); ok {
			out = append(out, item)
		}
	}
	return out
}

func geminiModelSummaries(value any) []map[string]any {
	items, _ := value.([]any)
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		object, ok := item.(map[string]any)
		if !ok {
			continue
		}
		name := geminiString(object, "name")
		if name == "" {
			continue
		}
		summary := map[string]any{"name": name}
		for _, key := range []string{"displayName", "description", "version", "inputTokenLimit", "outputTokenLimit"} {
			if v, ok := object[key]; ok {
				summary[key] = v
			}
		}
		if methods, ok := object["supportedGenerationMethods"].([]any); ok {
			summary["supportedGenerationMethods"] = methods
		}
		out = append(out, summary)
	}
	return out
}

func geminiExtractText(payload map[string]any) (string, bool) {
	candidates, _ := payload["candidates"].([]any)
	for _, candidate := range candidates {
		parts, _ := geminiObject(geminiObject(candidate)["content"])["parts"].([]any)
		for _, part := range parts {
			if text := geminiString(geminiObject(part), "text"); text != "" {
				return text, true
			}
		}
	}
	return "", false
}

func geminiInlinePart(payload map[string]any, mimePrefix string) (map[string]any, bool) {
	candidates, _ := payload["candidates"].([]any)
	for _, candidate := range candidates {
		parts, _ := geminiObject(geminiObject(candidate)["content"])["parts"].([]any)
		for _, part := range parts {
			object := geminiObject(part)
			var inline map[string]any
			if data, ok := object["inlineData"].(map[string]any); ok {
				inline = data
			} else if data, ok := object["inline_data"].(map[string]any); ok {
				inline = data
			}
			if inline != nil && strings.HasPrefix(geminiString(inline, "mimeType"), mimePrefix) {
				return inline, true
			}
		}
	}
	return nil, false
}

func geminiFilePart(payload map[string]any, mimePrefix string) (map[string]any, bool) {
	candidates, _ := payload["candidates"].([]any)
	for _, candidate := range candidates {
		parts, _ := geminiObject(geminiObject(candidate)["content"])["parts"].([]any)
		for _, part := range parts {
			object := geminiObject(part)
			var file map[string]any
			if data, ok := object["fileData"].(map[string]any); ok {
				file = data
			} else if data, ok := object["file_data"].(map[string]any); ok {
				file = data
			}
			if file != nil && strings.HasPrefix(geminiString(file, "mimeType"), mimePrefix) {
				return file, true
			}
		}
	}
	return nil, false
}

func geminiVideoURLs(payload map[string]any) []string {
	response := geminiObject(payload["response"])
	candidates := []any{
		response["generatedVideos"], response["generated_videos"],
		geminiObject(response["generateVideoResponse"])["generatedSamples"],
		geminiObject(response["generate_video_response"])["generated_samples"],
	}
	seen := map[string]bool{}
	urls := make([]string, 0)
	for _, candidate := range candidates {
		samples, ok := candidate.([]any)
		if !ok {
			continue
		}
		for _, sample := range samples {
			video := geminiObject(geminiObject(sample)["video"])
			uri := geminiString(video, "uri")
			if uri == "" {
				uri = geminiString(video, "fileUri")
			}
			if uri == "" {
				uri = geminiString(video, "downloadUri")
			}
			if uri != "" && !seen[uri] {
				seen[uri] = true
				urls = append(urls, uri)
			}
		}
	}
	return urls
}

func (e *geminiExecutor) download(ctx context.Context, uri, secret string) ([]byte, string, error) {
	if uri == "" {
		return nil, "", providers.ProviderStatusError(http.StatusBadGateway, "gemini response did not include a media URI")
	}
	headers := map[string]string{"accept": "*/*"}
	if strings.Contains(uri, "googleapis.com") || strings.Contains(uri, "googleusercontent.com") {
		headers["x-goog-api-key"] = secret
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet, URL: uri, Headers: headers, MaxResponseBytes: 16 << 20,
	})
	if err != nil {
		return nil, "", providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, "", providers.ProviderRedactError(providers.ProviderStatusError(status, "Gemini media download failed"), secret)
	}
	return raw, "", nil
}

func (e *geminiExecutor) storeTransit(ctx context.Context, token *models.RuntimeToken, prefix, mimeType string, bytes []byte) (map[string]any, error) {
	if e.upload == nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "gemini media actions require server-side file transit")
	}
	name := prefix + "." + geminiMimeExtension(mimeType)
	record, err := e.upload(ctx, token, name, bytes, mimeType)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"name":        name,
		"mimetype":    mimeType,
		"downloadUrl": "/v1/files/" + strconv.FormatInt(record.ID, 10),
	}, nil
}

func geminiMimeExtension(mimeType string) string {
	switch mimeType {
	case "image/png":
		return "png"
	case "image/jpeg":
		return "jpg"
	case "image/webp":
		return "webp"
	case "video/mp4":
		return "mp4"
	case "video/webm":
		return "webm"
	case "audio/wav":
		return "wav"
	case "audio/pcm":
		return "pcm"
	default:
		if strings.HasPrefix(mimeType, "image/") {
			return sanitizeExt(mimeType[6:], "png")
		}
		if strings.HasPrefix(mimeType, "video/") {
			return sanitizeExt(mimeType[6:], "mp4")
		}
		if strings.HasPrefix(mimeType, "audio/") {
			return sanitizeExt(mimeType[6:], "bin")
		}
		return "bin"
	}
}

func sanitizeExt(value, fallback string) string {
	var b strings.Builder
	for _, r := range value {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return fallback
	}
	return b.String()
}

func geminiError(status int, payload map[string]any) error {
	message := "Gemini request failed"
	if errObject := geminiObject(payload["error"]); errObject != nil {
		if text := geminiString(errObject, "message"); text != "" {
			message = text
		}
	}
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	}
	return providers.ProviderStatusError(status, message)
}
