package ai

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	elevenlabsAPIOrigin  = "https://api.elevenlabs.io"
	elevenlabsAPIBaseURL = elevenlabsAPIOrigin + "/v1"
	elevenlabsV2BaseURL  = elevenlabsAPIOrigin + "/v2"
)

type elevenlabsExecutor struct {
	client  *http.Client
	baseURL string
	v2URL   string
	upload  providers.TransitUploader
}

func NewElevenLabsExecutor(upload providers.TransitUploader) *elevenlabsExecutor {
	return &elevenlabsExecutor{
		client:  http.DefaultClient,
		baseURL: elevenlabsAPIBaseURL,
		v2URL:   elevenlabsV2BaseURL,
		upload:  upload,
	}
}

func (e *elevenlabsExecutor) request(ctx context.Context, apiKey, method, baseURL, path string, query url.Values, body any, accept string) ([]byte, int, http.Header, error) {
	endpoint := baseURL + path
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}
	headers := map[string]string{"xi-api-key": apiKey}
	if accept != "" {
		headers["accept"] = accept
	} else {
		headers["accept"] = "application/json"
	}
	var responseHeader http.Header
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: endpoint, Body: body, Headers: headers, ResponseHeader: &responseHeader,
	})
	if err != nil {
		return nil, status, responseHeader, providers.ProviderRedactError(err, apiKey)
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderJSONErrorMessage(raw, "detail", "message", "error")
		if message == "" {
			message = strings.TrimSpace(string(raw))
		}
		return nil, status, responseHeader, providers.ProviderRedactError(providers.ProviderStatusError(status, message), apiKey)
	}

	return raw, status, responseHeader, nil
}

func elevenlabsQuery(input map[string]any, mapping map[string]string) (url.Values, error) {
	query := url.Values{}
	for name, param := range mapping {
		value := input[name]
		if value == nil || value == "" {
			continue
		}
		switch typed := value.(type) {
		case string:
			query.Set(param, typed)
		case bool:
			query.Set(param, strconv.FormatBool(typed))
		case int:
			query.Set(param, strconv.Itoa(typed))
		case float64:
			query.Set(param, providers.ProviderStringValue(typed))
		default:
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a scalar.", name)
		}
	}

	return query, nil
}

func elevenlabsArrayQuery(input map[string]any, name, param string) (url.Values, error) {
	query := url.Values{}
	items, _, err := providers.ProviderStringList(input, name)
	if err != nil {
		return nil, err
	}
	for _, item := range items {
		query.Add(param, item)
	}

	return query, nil
}

func elevenlabsVoiceSettingsRequest(input map[string]any) (map[string]any, error) {
	settings, ok, err := providers.ProviderObject(input, "voiceSettings")
	if err != nil || !ok {
		return nil, err
	}
	out := map[string]any{}
	for name, field := range map[string]string{"stability": "stability", "similarityBoost": "similarity_boost", "style": "style"} {
		if value, ok, err := providers.ProviderOptionalNumber(settings, name); err != nil {
			return nil, err
		} else if ok {
			out[field] = value
		}
	}
	if value, ok, err := providers.ProviderOptionalBool(settings, "useSpeakerBoost"); err != nil {
		return nil, err
	} else if ok {
		out["use_speaker_boost"] = value
	}

	return out, nil
}

func elevenlabsTTSBody(input map[string]any) (map[string]any, error) {
	text, err := providers.ProviderInputString(input, "text")
	if err != nil {
		return nil, err
	}
	body := map[string]any{"text": text}
	if modelID := providers.ProviderOptionalString(input, "modelId"); modelID != "" {
		body["model_id"] = modelID
	}
	if seed, ok, err := providers.ProviderOptionalInt(input, "seed"); err != nil {
		return nil, err
	} else if ok {
		body["seed"] = seed
	}
	if settings, err := elevenlabsVoiceSettingsRequest(input); err != nil {
		return nil, err
	} else if len(settings) > 0 {
		body["voice_settings"] = settings
	}
	if locators, ok, err := providers.ProviderObject(input, "pronunciationDictionaryLocators"); err != nil {
		return nil, err
	} else if ok {
		body["pronunciation_dictionary_locators"] = locators
	} else if locatorsList, isList := input["pronunciationDictionaryLocators"].([]any); isList {
		normalized := make([]map[string]any, 0, len(locatorsList))
		for _, item := range locatorsList {
			record, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "pronunciationDictionaryLocators must contain objects.")
			}
			entry := map[string]any{}
			for key, field := range map[string]string{"pronunciationDictionaryId": "pronunciation_dictionary_id", "versionId": "version_id"} {
				if value := providers.ProviderOptionalString(record, key); value != "" {
					entry[field] = value
				}
			}
			normalized = append(normalized, entry)
		}
		body["pronunciation_dictionary_locators"] = normalized
	}

	return body, nil
}

func elevenlabsAudioExtension(contentType, outputFormat string) string {
	switch {
	case strings.Contains(contentType, "wav") || strings.HasPrefix(outputFormat, "wav"):
		return "wav"
	case strings.Contains(contentType, "ogg") || strings.HasPrefix(outputFormat, "ogg"):
		return "ogg"
	case strings.Contains(contentType, "flac") || strings.HasPrefix(outputFormat, "flac"):
		return "flac"
	case strings.HasPrefix(outputFormat, "pcm"):
		return "pcm"
	default:
		return "mp3"
	}
}

func elevenlabsAudioMimeType(contentType, outputFormat string) string {
	if contentType != "" && contentType != "application/octet-stream" {
		return contentType
	}
	switch elevenlabsAudioExtension(contentType, outputFormat) {
	case "wav":
		return "audio/wav"
	case "ogg":
		return "audio/ogg"
	case "flac":
		return "audio/flac"
	default:
		return "audio/mpeg"
	}
}

func elevenlabsStoreAudio(ctx context.Context, upload providers.TransitUploader, req contract.ExecuteRequest, name string, data []byte, mimeType string) (map[string]any, error) {
	if upload == nil {
		return nil, contract.Errorf(contract.ErrPolicyDenied, "Transit file storage is not enabled.")
	}
	record, err := upload(ctx, req.Token, name, data, mimeType)
	if err != nil {
		return nil, err
	}
	id := strconv.FormatInt(record.ID, 10)

	return map[string]any{
		"fileId": id, "downloadUrl": "/v1/files/" + id,
		"sizeBytes": record.Size, "name": record.Filename, "mimeType": mimeType,
	}, nil
}

func elevenlabsNormalizeVoice(value any) map[string]any {
	record, ok := value.(map[string]any)
	if !ok {
		return map[string]any{}
	}
	out := map[string]any{}
	for key, field := range map[string]string{"voice_id": "voiceId", "name": "name", "category": "category", "description": "description", "preview_url": "previewUrl"} {
		if v, ok := record[key]; ok {
			out[field] = v
		}
	}
	if labels, ok := record["labels"]; ok {
		out["labels"] = labels
	}
	if settings, ok := record["settings"].(map[string]any); ok {
		normalized := map[string]any{}
		for key, field := range map[string]string{"stability": "stability", "similarity_boost": "similarityBoost", "style": "style", "use_speaker_boost": "useSpeakerBoost", "speed": "speed"} {
			if v, ok := settings[key]; ok {
				normalized[field] = v
			}
		}
		out["settings"] = normalized
	}

	return out
}

func elevenlabsNormalizeHistoryItem(value any) map[string]any {
	record, ok := value.(map[string]any)
	if !ok {
		return map[string]any{}
	}
	out := map[string]any{}
	for key, field := range map[string]string{"history_item_id": "historyItemId", "voice_id": "voiceId", "model_id": "modelId", "date_unix": "dateUnix", "character_count_change_from": "characterCountChangeFrom", "character_count_change_to": "characterCountChangeTo", "content_type": "contentType", "state": "state", "feedback": "feedback"} {
		if v, ok := record[key]; ok {
			out[field] = v
		}
	}

	return out
}

func elevenlabsNormalizeUserInfo(record map[string]any) map[string]any {
	out := map[string]any{}
	for key, field := range map[string]string{"user_id": "userId", "first_name": "firstName", "last_name": "lastName", "email": "email", "is_new_user": "isNewUser", "xi_api_key": "xiApiKey"} {
		if v, ok := record[key]; ok {
			out[field] = v
		}
	}
	// Never surface the API key back to callers.
	delete(out, "xiApiKey")
	if subscription, ok := record["subscription"].(map[string]any); ok {
		nested := map[string]any{}
		for key, field := range map[string]string{"tier": "tier", "status": "status", "character_count": "characterCount", "character_limit": "characterLimit"} {
			if v, ok := subscription[key]; ok {
				nested[field] = v
			}
		}
		out["subscription"] = nested
	}

	return out
}

func (e *elevenlabsExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, err := providers.ResolveAPIKey(req.Credentials, "ElevenLabs", providers.APIKeyHeader("xi-api-key", ""))
	if err != nil {
		return nil, err
	}
	apiKey := auth.HeaderValue
	input := req.Input

	switch req.ActionID {
	case "elevenlabs.get_user_info":
		raw, _, _, err := e.request(ctx, apiKey, http.MethodGet, e.baseURL, "/user", nil, nil, "")
		if err != nil {
			return nil, err
		}
		record, err := providers.ProviderJSONObject(raw, "ElevenLabs")
		if err != nil {
			return nil, err
		}

		return map[string]any{"user": elevenlabsNormalizeUserInfo(record)}, nil
	case "elevenlabs.get_user_subscription_info":
		raw, _, _, err := e.request(ctx, apiKey, http.MethodGet, e.baseURL, "/user/subscription", nil, nil, "")
		if err != nil {
			return nil, err
		}
		record, err := providers.ProviderJSONObject(raw, "ElevenLabs")
		if err != nil {
			return nil, err
		}
		nested := map[string]any{}
		for key, field := range map[string]string{"tier": "tier", "status": "status", "character_count": "characterCount", "character_limit": "characterLimit", "next_character_count_reset_unix": "nextCharacterCountResetUnix"} {
			if v, ok := record[key]; ok {
				nested[field] = v
			}
		}

		return map[string]any{"subscription": nested}, nil
	case "elevenlabs.get_models":
		raw, _, _, err := e.request(ctx, apiKey, http.MethodGet, e.baseURL, "/models", nil, nil, "")
		if err != nil {
			return nil, err
		}
		value, err := providers.ProviderJSONValue(raw)
		if err != nil {
			return nil, err
		}
		items, _ := value.([]any)
		if record, ok := value.(map[string]any); ok {
			items, _ = record["models"].([]any)
		}
		models := make([]map[string]any, 0, len(items))
		for _, item := range items {
			if record, ok := item.(map[string]any); ok {
				model := map[string]any{}
				for key, field := range map[string]string{"model_id": "modelId", "name": "name", "description": "description", "max_characters": "maxCharacters"} {
					if v, ok := record[key]; ok {
						model[field] = v
					}
				}
				models = append(models, model)
			}
		}

		return map[string]any{"models": models}, nil
	case "elevenlabs.get_voices":
		raw, _, _, err := e.request(ctx, apiKey, http.MethodGet, e.baseURL, "/voices", nil, nil, "")
		if err != nil {
			return nil, err
		}
		record, err := providers.ProviderJSONObject(raw, "ElevenLabs")
		if err != nil {
			return nil, err
		}
		items, _ := record["voices"].([]any)
		voices := make([]map[string]any, 0, len(items))
		for _, item := range items {
			voices = append(voices, elevenlabsNormalizeVoice(item))
		}

		return map[string]any{"voices": voices}, nil
	case "elevenlabs.get_voice":
		voiceID, err := providers.ProviderInputString(input, "voiceId")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		if withSettings, ok, err := providers.ProviderOptionalBool(input, "withSettings"); err != nil {
			return nil, err
		} else if ok && withSettings {
			query.Set("with_settings", "true")
		}
		raw, _, _, err := e.request(ctx, apiKey, http.MethodGet, e.baseURL, "/voices/"+providers.JSEncode(voiceID), query, nil, "")
		if err != nil {
			return nil, err
		}
		record, err := providers.ProviderJSONObject(raw, "ElevenLabs")
		if err != nil {
			return nil, err
		}

		return map[string]any{"voice": elevenlabsNormalizeVoice(record)}, nil
	case "elevenlabs.search_voices":
		query, err := elevenlabsQuery(input, map[string]string{
			"search": "search", "category": "category", "voiceType": "voice_type", "sort": "sort",
			"sortDirection": "sort_direction", "fineTuningState": "fine_tuning_state",
			"collectionId": "collection_id", "pageSize": "page_size", "nextPageToken": "next_page_token",
			"includeTotalCount": "include_total_count",
		})
		if err != nil {
			return nil, err
		}
		ids, err := elevenlabsArrayQuery(input, "voiceIds", "voice_ids")
		if err != nil {
			return nil, err
		}
		for key, values := range ids {
			query[key] = values
		}
		raw, _, _, err := e.request(ctx, apiKey, http.MethodGet, e.v2URL, "/voices", query, nil, "")
		if err != nil {
			return nil, err
		}
		record, err := providers.ProviderJSONObject(raw, "ElevenLabs")
		if err != nil {
			return nil, err
		}
		items, _ := record["voices"].([]any)
		voices := make([]map[string]any, 0, len(items))
		for _, item := range items {
			voices = append(voices, elevenlabsNormalizeVoice(item))
		}
		result := map[string]any{"voices": voices}
		for key, field := range map[string]string{"has_more": "hasMore", "next_page_token": "nextPageToken", "total_count": "totalCount"} {
			if v, ok := record[key]; ok {
				result[field] = v
			}
		}

		return result, nil
	case "elevenlabs.get_voice_settings":
		voiceID, err := providers.ProviderInputString(input, "voiceId")
		if err != nil {
			return nil, err
		}
		raw, _, _, err := e.request(ctx, apiKey, http.MethodGet, e.baseURL, "/voices/"+providers.JSEncode(voiceID)+"/settings", nil, nil, "")
		if err != nil {
			return nil, err
		}
		record, err := providers.ProviderJSONObject(raw, "ElevenLabs")
		if err != nil {
			return nil, err
		}
		settings := map[string]any{}
		for key, field := range map[string]string{"stability": "stability", "similarity_boost": "similarityBoost", "style": "style", "use_speaker_boost": "useSpeakerBoost", "speed": "speed"} {
			if v, ok := record[key]; ok {
				settings[field] = v
			}
		}

		return map[string]any{"settings": settings}, nil
	case "elevenlabs.get_generated_items":
		query, err := elevenlabsQuery(input, map[string]string{
			"pageSize": "page_size", "voiceId": "voice_id", "startAfterHistoryItemId": "start_after_history_item_id",
		})
		if err != nil {
			return nil, err
		}
		raw, _, _, err := e.request(ctx, apiKey, http.MethodGet, e.baseURL, "/history", query, nil, "")
		if err != nil {
			return nil, err
		}
		record, err := providers.ProviderJSONObject(raw, "ElevenLabs")
		if err != nil {
			return nil, err
		}
		items, _ := record["history"].([]any)
		history := make([]map[string]any, 0, len(items))
		for _, item := range items {
			history = append(history, elevenlabsNormalizeHistoryItem(item))
		}
		result := map[string]any{"history": history, "hasMore": record["has_more"] == true, "lastHistoryItemId": nil}
		if v, ok := record["last_history_item_id"].(string); ok {
			result["lastHistoryItemId"] = v
		}
		if v, ok := record["scanned_until"]; ok {
			result["scannedUntil"] = v
		}

		return result, nil
	case "elevenlabs.get_history_item_by_id":
		id, err := providers.ProviderInputString(input, "historyItemId")
		if err != nil {
			return nil, err
		}
		raw, _, _, err := e.request(ctx, apiKey, http.MethodGet, e.baseURL, "/history/"+providers.JSEncode(id), nil, nil, "")
		if err != nil {
			return nil, err
		}
		record, err := providers.ProviderJSONObject(raw, "ElevenLabs")
		if err != nil {
			return nil, err
		}

		return map[string]any{"historyItem": elevenlabsNormalizeHistoryItem(record)}, nil
	case "elevenlabs.delete_history_item":
		id, err := providers.ProviderInputString(input, "historyItemId")
		if err != nil {
			return nil, err
		}
		raw, _, _, err := e.request(ctx, apiKey, http.MethodDelete, e.baseURL, "/history/"+providers.JSEncode(id), nil, nil, "")
		if err != nil {
			return nil, err
		}
		status := providers.ProviderJSONErrorMessage(raw, "status")
		if status == "" {
			status = "ok"
		}

		return map[string]any{"status": status}, nil
	case "elevenlabs.text_to_speech":
		voiceID, err := providers.ProviderInputString(input, "voiceId")
		if err != nil {
			return nil, err
		}
		body, err := elevenlabsTTSBody(input)
		if err != nil {
			return nil, err
		}
		outputFormat := providers.ProviderOptionalString(input, "outputFormat")
		if outputFormat == "" {
			outputFormat = "mp3_44100_128"
		}
		query, err := elevenlabsQuery(input, map[string]string{"optimizeStreamingLatency": "optimize_streaming_latency"})
		if err != nil {
			return nil, err
		}
		query.Set("output_format", outputFormat)
		raw, _, responseHeader, err := e.request(ctx, apiKey, http.MethodPost, e.baseURL, "/text-to-speech/"+providers.JSEncode(voiceID), query, body, "*/*")
		if err != nil {
			return nil, err
		}
		contentType := elevenlabsAudioMimeType(responseHeader.Get("Content-Type"), outputFormat)
		filename := fmt.Sprintf("elevenlabs-tts-%s.%s", voiceID, elevenlabsAudioExtension(contentType, outputFormat))
		file, err := elevenlabsStoreAudio(ctx, e.upload, req, filename, raw, contentType)
		if err != nil {
			return nil, err
		}
		return map[string]any{"file": file, "voiceId": voiceID, "modelId": providers.ProviderOptionalString(input, "modelId"), "outputFormat": outputFormat, "contentType": contentType}, nil
	case "elevenlabs.text_to_speech_with_timestamps":
		voiceID, err := providers.ProviderInputString(input, "voiceId")
		if err != nil {
			return nil, err
		}
		body, err := elevenlabsTTSBody(input)
		if err != nil {
			return nil, err
		}
		outputFormat := providers.ProviderOptionalString(input, "outputFormat")
		if outputFormat == "" {
			outputFormat = "mp3_44100_128"
		}
		query, err := elevenlabsQuery(input, map[string]string{"optimizeStreamingLatency": "optimize_streaming_latency"})
		if err != nil {
			return nil, err
		}
		query.Set("output_format", outputFormat)
		raw, _, _, err := e.request(ctx, apiKey, http.MethodPost, e.baseURL, "/text-to-speech/"+providers.JSEncode(voiceID)+"/with-timestamps", query, body, "")
		if err != nil {
			return nil, err
		}
		record, err := providers.ProviderJSONObject(raw, "ElevenLabs")
		if err != nil {
			return nil, err
		}
		audioBase64, ok := record["audio_base64"].(string)
		if !ok || audioBase64 == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "ElevenLabs response is missing audio_base64.")
		}
		audio, err := base64.StdEncoding.DecodeString(audioBase64)
		if err != nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "ElevenLabs audio_base64 is invalid.")
		}
		contentType := elevenlabsAudioMimeType("", outputFormat)
		filename := fmt.Sprintf("elevenlabs-tts-timestamps-%s.%s", voiceID, elevenlabsAudioExtension(contentType, outputFormat))
		file, err := elevenlabsStoreAudio(ctx, e.upload, req, filename, audio, contentType)
		if err != nil {
			return nil, err
		}
		result := map[string]any{
			"file": file, "voiceId": voiceID, "modelId": providers.ProviderOptionalString(input, "modelId"),
			"outputFormat": outputFormat, "contentType": contentType,
		}
		for _, key := range []string{"alignment", "normalized_alignment"} {
			if v, ok := record[key]; ok {
				field := "alignment"
				if key == "normalized_alignment" {
					field = "normalizedAlignment"
				}
				result[field] = v
			}
		}

		return result, nil
	case "elevenlabs.create_sound_effect":
		text, err := providers.ProviderInputString(input, "text")
		if err != nil {
			return nil, err
		}
		body := map[string]any{"text": text}
		if loop, ok, err := providers.ProviderOptionalBool(input, "loop"); err != nil {
			return nil, err
		} else if ok {
			body["loop"] = loop
		}
		for name, field := range map[string]string{"durationSeconds": "duration_seconds", "promptInfluence": "prompt_influence"} {
			if value, ok, err := providers.ProviderOptionalNumber(input, name); err != nil {
				return nil, err
			} else if ok {
				body[field] = value
			}
		}
		if modelID := providers.ProviderOptionalString(input, "modelId"); modelID != "" {
			body["model_id"] = modelID
		}
		outputFormat := providers.ProviderOptionalString(input, "outputFormat")
		if outputFormat == "" {
			outputFormat = "mp3_44100_128"
		}
		raw, _, responseHeader, err := e.request(ctx, apiKey, http.MethodPost, e.baseURL, "/sound-generation", url.Values{"output_format": {outputFormat}}, body, "*/*")
		if err != nil {
			return nil, err
		}
		contentType := elevenlabsAudioMimeType(responseHeader.Get("Content-Type"), outputFormat)
		filename := "elevenlabs-sound-effect." + elevenlabsAudioExtension(contentType, outputFormat)
		file, err := elevenlabsStoreAudio(ctx, e.upload, req, filename, raw, contentType)
		if err != nil {
			return nil, err
		}

		return map[string]any{"file": file, "outputFormat": outputFormat, "contentType": contentType}, nil
	case "elevenlabs.get_audio_from_history_item":
		id, err := providers.ProviderInputString(input, "historyItemId")
		if err != nil {
			return nil, err
		}
		raw, _, responseHeader, err := e.request(ctx, apiKey, http.MethodGet, e.baseURL, "/history/"+providers.JSEncode(id)+"/audio", nil, nil, "audio/mpeg")
		if err != nil {
			return nil, err
		}
		contentType := elevenlabsAudioMimeType(responseHeader.Get("Content-Type"), "mp3_44100_128")
		filename := fmt.Sprintf("elevenlabs-history-%s.%s", id, elevenlabsAudioExtension(contentType, "mp3_44100_128"))
		file, err := elevenlabsStoreAudio(ctx, e.upload, req, filename, raw, contentType)
		if err != nil {
			return nil, err
		}

		return map[string]any{"file": file, "historyItemId": id, "contentType": contentType}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Unknown ElevenLabs action %q.", req.ActionID)
	}
}

type elevenlabsProxy struct {
	forward *providers.HTTPProxyExecutor
	baseURL string
}

func NewElevenLabsProxy() *elevenlabsProxy {
	return &elevenlabsProxy{
		forward: &providers.HTTPProxyExecutor{MaxResponseBytes: contract.DefaultProxyMaxResponseBytes},
		baseURL: elevenlabsAPIOrigin,
	}
}

func (p *elevenlabsProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	auth, err := providers.ResolveAPIKey(req.Credentials, "ElevenLabs", providers.APIKeyHeader("xi-api-key", ""))
	if err != nil {
		return nil, err
	}
	apiKey := auth.HeaderValue
	forward := *p.forward
	forward.Authorize = nil
	forward.Headers = func(string) map[string]string { return map[string]string{"xi-api-key": apiKey} }
	raw, _ := json.Marshal(map[string]string{"baseUrl": p.baseURL, "apiKey": apiKey})
	req.Credentials = string(raw)
	response, err := forward.Proxy(ctx, req)
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	response.Body = []byte(providers.ProviderRedactKey(string(response.Body), apiKey))

	return response, nil
}
