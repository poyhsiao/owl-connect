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
	qwenDefaultBaseURL        = "https://dashscope.aliyuncs.com/api/v1"
	qwenImagePath             = "services/aigc/multimodal-generation/generation"
	qwenTextPath              = "services/aigc/text-generation/generation"
	qwenVoiceCustomization    = "services/audio/tts/customization"
	qwenSpeechSynthesisPath   = "services/audio/tts/SpeechSynthesizer"
	qwenSpeechRecognitionPath = "services/audio/asr/transcription"
	qwenImageTranslationPath  = "services/aigc/image2image/image-synthesis"
	qwenDefaultImageModel     = "qwen-image-3.0"
)

type qwenExecutor struct {
	client  *http.Client
	baseURL string
}

func NewQwenExecutor() *qwenExecutor {
	return &qwenExecutor{client: http.DefaultClient, baseURL: qwenDefaultBaseURL}
}

type qwenRoute struct {
	method   string
	path     string
	async    bool
	required []string
}

var qwenRoutes = map[string]qwenRoute{
	"qwen.extract_text":              {method: http.MethodPost, path: qwenImagePath, required: []string{"fileUrl"}},
	"qwen.translate_text":            {method: http.MethodPost, path: qwenTextPath, required: []string{"text", "targetLanguage"}},
	"qwen.create_voice_clone":        {method: http.MethodPost, path: qwenVoiceCustomization, required: []string{"prefix", "audioUrl"}},
	"qwen.create_designed_voice":     {method: http.MethodPost, path: qwenVoiceCustomization, required: []string{"prefix", "voicePrompt", "previewText"}},
	"qwen.list_custom_voices":        {method: http.MethodPost, path: qwenVoiceCustomization},
	"qwen.get_custom_voice":          {method: http.MethodPost, path: qwenVoiceCustomization, required: []string{"voiceId"}},
	"qwen.delete_custom_voice":       {method: http.MethodPost, path: qwenVoiceCustomization, required: []string{"voiceId"}},
	"qwen.generate_image":            {method: http.MethodPost, path: qwenImagePath, required: []string{"prompt"}},
	"qwen.generate_speech":           {method: http.MethodPost, path: qwenSpeechSynthesisPath, required: []string{"text"}},
	"qwen.analyze_document":          {method: http.MethodPost, path: qwenTextPath, required: []string{"instruction"}},
	"qwen.submit_speech_recognition": {method: http.MethodPost, path: qwenSpeechRecognitionPath, async: true, required: []string{"fileUrl"}},
	"qwen.get_speech_recognition":    {path: "tasks/"},
	"qwen.submit_image_translation":  {method: http.MethodPost, path: qwenImageTranslationPath, async: true, required: []string{"imageUrl", "targetLanguage"}},
	"qwen.get_image_translation":     {path: "tasks/"},
}

func (e *qwenExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := qwenRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Qwen", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, name := range route.required {
		if _, err := providers.ProviderInputString(input, name); err != nil {
			return nil, err
		}
	}
	path := route.path
	headers := map[string]string{"Authorization": auth.HeaderValue}
	if route.async {
		headers["x-dashscope-async"] = "enable"
	}
	var body any
	if req.ActionID == "qwen.get_speech_recognition" || req.ActionID == "qwen.get_image_translation" {
		taskID, err := providers.ProviderInputString(input, "taskId")
		if err != nil {
			return nil, err
		}
		path += providers.JSEncode(taskID)
	} else {
		body, err = qwenRequestBody(req.ActionID, input)
		if err != nil {
			return nil, err
		}
	}
	target := strings.TrimRight(e.baseURL, "/") + "/" + strings.TrimLeft(path, "/")
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  route.method,
		URL:     target,
		Headers: headers,
		Body:    body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, qwenStatusError(raw, status, secret)
	}
	if status == http.StatusNoContent || len(strings.TrimSpace(string(raw))) == 0 {
		return map[string]any{}, nil
	}
	payload, err := providers.ProviderJSONObject(raw, "Qwen")
	if err != nil {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Qwen returned invalid JSON."), secret)
	}
	if req.ActionID == "qwen.get_speech_recognition" {
		return qwenNormalizeSpeechRecognition(ctx, e.client, auth.HeaderValue, secret, payload, input["taskId"])
	}
	return qwenNormalizeResponse(req.ActionID, payload, input)
}

func qwenStatusError(raw []byte, status int, secret string) error {
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusUnprocessableEntity {
		message := providers.ProviderExtractErrorMessage(raw)
		if message == "" {
			message = "Qwen request failed with HTTP " + strconv.Itoa(status) + "."
		}
		return contract.Errorf(contract.ErrInvalidInput, "%s", providers.ProviderRedactKey(message, secret))
	}

	return providers.ProviderUpstreamError(raw, status, secret, "Qwen")
}

func qwenRequestBody(action string, input map[string]any) (map[string]any, error) {
	switch action {
	case "qwen.extract_text":
		task := providers.ProviderOptionalString(input, "task")
		if task == "" {
			task = "text_recognition"
		}
		resultSchema, ok, err := providers.ProviderOptionalObject(input, "resultSchema")
		if err != nil {
			return nil, err
		}
		if ok && task != "key_information_extraction" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "resultSchema requires task key_information_extraction.")
		}
		fileURL, err := providers.ProviderInputString(input, "fileUrl")
		if err != nil {
			return nil, err
		}
		enableRotate, _, err := providers.ProviderOptionalBool(input, "enableRotate")
		if err != nil {
			return nil, err
		}
		image := providers.ProviderCompactMap(map[string]any{
			"image":         fileURL,
			"enable_rotate": enableRotate,
			"min_pixels":    providers.ProviderNullableNumber(input["minPixels"]),
			"max_pixels":    providers.ProviderNullableNumber(input["maxPixels"]),
		})
		ocrOptions := providers.ProviderCompactMap(map[string]any{
			"task": task,
			"task_config": func() any {
				if !ok {
					return nil
				}
				return map[string]any{"result_schema": resultSchema}
			}(),
		})
		return map[string]any{
			"model": "qwen3.5-ocr",
			"input": map[string]any{
				"messages": []any{map[string]any{"role": "user", "content": []any{image}}},
			},
			"parameters": map[string]any{"ocr_options": ocrOptions},
		}, nil
	case "qwen.translate_text":
		terms, err := qwenTermPairs(input, "terms", "source", "target")
		if err != nil {
			return nil, err
		}
		translationMemory, err := qwenTermPairs(input, "translationMemory", "source", "target")
		if err != nil {
			return nil, err
		}
		model := providers.ProviderOptionalString(input, "model")
		if model == "" {
			model = "qwen-mt-flash"
		}
		text, err := providers.ProviderInputString(input, "text")
		if err != nil {
			return nil, err
		}
		target, err := providers.ProviderInputString(input, "targetLanguage")
		if err != nil {
			return nil, err
		}
		source := providers.ProviderOptionalString(input, "sourceLanguage")
		if source == "" {
			source = "auto"
		}
		return map[string]any{
			"model": model,
			"input": map[string]any{"messages": []any{map[string]any{"role": "user", "content": text}}},
			"parameters": map[string]any{
				"result_format": "message",
				"translation_options": providers.ProviderCompactMap(map[string]any{
					"source_lang": source,
					"target_lang": target,
					"terms":       terms,
					"tm_list":     translationMemory,
					"domains":     providers.ProviderNullableString(input["domainPrompt"]),
				}),
			},
		}, nil
	case "qwen.create_voice_clone":
		prefix, err := providers.ProviderInputString(input, "prefix")
		if err != nil {
			return nil, err
		}
		audioURL, err := providers.ProviderInputString(input, "audioUrl")
		if err != nil {
			return nil, err
		}
		hints, _, err := providers.ProviderOptionalStrings(input, "languageHints")
		if err != nil {
			return nil, err
		}
		preprocess, _, err := providers.ProviderOptionalBool(input, "enablePreprocess")
		if err != nil {
			return nil, err
		}
		var normalizeVolume any
		if flag, ok, err := providers.ProviderOptionalBool(input, "enableVolumeNormalization"); err != nil {
			return nil, err
		} else if ok {
			normalizeVolume = strconv.FormatBool(flag)
		}
		targetModel := providers.ProviderOptionalString(input, "targetModel")
		if targetModel == "" {
			targetModel = "qwen-audio-3.0-tts-flash"
		}
		return map[string]any{
			"model": "voice-enrollment",
			"input": providers.ProviderCompactMap(map[string]any{
				"action":                      "create_voice",
				"target_model":                targetModel,
				"prefix":                      prefix,
				"url":                         audioURL,
				"language_hints":              qwenStringArrayOrNil(hints),
				"max_prompt_audio_length":     providers.ProviderNullableNumber(input["maxPromptAudioLength"]),
				"enable_preprocess":           qwenBoolOrNil(preprocess),
				"enable_volume_normalization": normalizeVolume,
			}),
		}, nil
	case "qwen.create_designed_voice":
		prefix, err := providers.ProviderInputString(input, "prefix")
		if err != nil {
			return nil, err
		}
		voicePrompt, err := providers.ProviderInputString(input, "voicePrompt")
		if err != nil {
			return nil, err
		}
		previewText, err := providers.ProviderInputString(input, "previewText")
		if err != nil {
			return nil, err
		}
		hints, _, err := providers.ProviderOptionalStrings(input, "languageHints")
		if err != nil {
			return nil, err
		}
		targetModel := providers.ProviderOptionalString(input, "targetModel")
		if targetModel == "" {
			targetModel = "qwen-audio-3.0-tts-flash"
		}
		sampleRate, ok, err := providers.ProviderOptionalInt(input, "sampleRate")
		if err != nil {
			return nil, err
		}
		if !ok {
			sampleRate = 24000
		}
		responseFormat := providers.ProviderOptionalString(input, "responseFormat")
		if responseFormat == "" {
			responseFormat = "wav"
		}
		return map[string]any{
			"model": "voice-enrollment",
			"input": providers.ProviderCompactMap(map[string]any{
				"action":         "create_voice",
				"target_model":   targetModel,
				"prefix":         prefix,
				"voice_prompt":   voicePrompt,
				"preview_text":   previewText,
				"language_hints": qwenStringArrayOrNil(hints),
			}),
			"parameters": map[string]any{"sample_rate": sampleRate, "response_format": responseFormat},
		}, nil
	case "qwen.list_custom_voices":
		pageIndex, ok, err := providers.ProviderOptionalInt(input, "pageIndex")
		if err != nil {
			return nil, err
		}
		if !ok {
			pageIndex = 0
		}
		pageSize, ok, err := providers.ProviderOptionalInt(input, "pageSize")
		if err != nil {
			return nil, err
		}
		if !ok {
			pageSize = 10
		}
		return map[string]any{
			"model": "voice-enrollment",
			"input": providers.ProviderCompactMap(map[string]any{
				"action":     "list_voice",
				"prefix":     providers.ProviderNullableString(input["prefix"]),
				"page_index": pageIndex,
				"page_size":  pageSize,
			}),
		}, nil
	case "qwen.get_custom_voice", "qwen.delete_custom_voice":
		voiceID, err := providers.ProviderInputString(input, "voiceId")
		if err != nil {
			return nil, err
		}
		voiceAction := "query_voice"
		if action == "qwen.delete_custom_voice" {
			voiceAction = "delete_voice"
		}
		return map[string]any{
			"model": "voice-enrollment",
			"input": map[string]any{"action": voiceAction, "voice_id": voiceID},
		}, nil
	case "qwen.generate_image":
		images, _, err := providers.ProviderOptionalStrings(input, "images")
		if err != nil {
			return nil, err
		}
		prompt, err := providers.ProviderInputString(input, "prompt")
		if err != nil {
			return nil, err
		}
		extendMode := providers.ProviderOptionalString(input, "promptExtendMode")
		if len(images) > 0 && extendMode == "agent" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "promptExtendMode agent is only supported without reference images.")
		}
		if extendMode == "" {
			extendMode = "direct"
		}
		content := make([]any, 0, len(images)+1)
		for _, image := range images {
			content = append(content, map[string]any{"image": image})
		}
		content = append(content, map[string]any{"text": prompt})
		model := providers.ProviderOptionalString(input, "model")
		if model == "" {
			model = qwenDefaultImageModel
		}
		imageCount, ok, err := providers.ProviderOptionalInt(input, "imageCount")
		if err != nil {
			return nil, err
		}
		if !ok {
			imageCount = 1
		}
		promptExtend, _, err := providers.ProviderOptionalBool(input, "promptExtend")
		if err != nil {
			return nil, err
		}
		enableThinking, _, err := providers.ProviderOptionalBool(input, "enableThinking")
		if err != nil {
			return nil, err
		}
		watermark, _, err := providers.ProviderOptionalBool(input, "watermark")
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"model": model,
			"input": map[string]any{
				"messages": []any{map[string]any{"role": "user", "content": content}},
			},
			"parameters": providers.ProviderCompactMap(map[string]any{
				"size":               providers.ProviderNullableString(input["size"]),
				"n":                  imageCount,
				"negative_prompt":    providers.ProviderNullableString(input["negativePrompt"]),
				"prompt_extend":      qwenBoolOrNil(promptExtend),
				"prompt_extend_mode": extendMode,
				"enable_thinking":    qwenBoolOrNil(enableThinking),
				"watermark":          qwenBoolOrNil(watermark),
				"seed":               providers.ProviderNullableNumber(input["seed"]),
			}),
		}, nil
	case "qwen.generate_speech":
		format := providers.ProviderOptionalString(input, "format")
		if format == "" {
			format = "mp3"
		}
		bitRate, hasBitRate, err := providers.ProviderOptionalInt(input, "bitRate")
		if err != nil {
			return nil, err
		}
		if hasBitRate && format != "opus" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "bitRate requires format opus.")
		}
		model := providers.ProviderOptionalString(input, "model")
		if model == "" {
			model = "qwen-audio-3.0-tts-flash"
		}
		voice := providers.ProviderOptionalString(input, "voice")
		if voice == "" {
			voice = "longanhuan_v3.6"
		}
		sampleRate, ok, err := providers.ProviderOptionalInt(input, "sampleRate")
		if err != nil {
			return nil, err
		}
		if !ok {
			sampleRate = 22050
		}
		enableSsml, _, err := providers.ProviderOptionalBool(input, "enableSsml")
		if err != nil {
			return nil, err
		}
		enableAigcTag, _, err := providers.ProviderOptionalBool(input, "enableAigcTag")
		if err != nil {
			return nil, err
		}
		hints, _, err := providers.ProviderOptionalStrings(input, "languageHints")
		if err != nil {
			return nil, err
		}
		text, err := providers.ProviderInputString(input, "text")
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"model": model,
			"input": providers.ProviderCompactMap(map[string]any{
				"text":            text,
				"voice":           voice,
				"format":          format,
				"sample_rate":     sampleRate,
				"volume":          providers.ProviderNullableNumber(input["volume"]),
				"rate":            providers.ProviderNullableNumber(input["rate"]),
				"pitch":           providers.ProviderNullableNumber(input["pitch"]),
				"instruction":     providers.ProviderNullableString(input["instruction"]),
				"language_hints":  qwenStringArrayOrNil(hints),
				"enable_ssml":     qwenBoolOrNil(enableSsml),
				"seed":            providers.ProviderNullableNumber(input["seed"]),
				"bit_rate":        qwenIntOrNil(bitRate, hasBitRate),
				"enable_aigc_tag": qwenBoolOrNil(enableAigcTag),
			}),
		}, nil
	case "qwen.analyze_document":
		instruction, err := providers.ProviderInputString(input, "instruction")
		if err != nil {
			return nil, err
		}
		documentURLs, hasDocs, err := providers.ProviderOptionalStrings(input, "documentUrls")
		if err != nil {
			return nil, err
		}
		text := providers.ProviderOptionalString(input, "text")
		if (len(documentURLs) > 0 && text != "") || (len(documentURLs) == 0 && text == "") {
			return nil, contract.Errorf(contract.ErrInvalidInput, "exactly one of documentUrls or text is required.")
		}
		systemPrompt := providers.ProviderOptionalString(input, "systemPrompt")
		if systemPrompt == "" {
			systemPrompt = "You are a helpful assistant."
		}
		var userContent any
		if hasDocs {
			strategy := providers.ProviderOptionalString(input, "fileParsingStrategy")
			if strategy == "" {
				strategy = "auto"
			}
			userContent = []any{
				map[string]any{"type": "text", "text": instruction},
				map[string]any{"type": "doc_url", "doc_url": documentURLs, "file_parsing_strategy": strategy},
			}
		} else {
			userContent = instruction + "\n\n" + text
		}
		return map[string]any{
			"model": "qwen-doc-turbo",
			"input": map[string]any{
				"messages": []any{
					map[string]any{"role": "system", "content": systemPrompt},
					map[string]any{"role": "user", "content": userContent},
				},
			},
		}, nil
	case "qwen.submit_speech_recognition":
		return qwenSpeechRecognitionBody(input)
	case "qwen.submit_image_translation":
		return qwenImageTranslationBody(input)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", action)
	}
}

func qwenSpeechRecognitionBody(input map[string]any) (map[string]any, error) {
	fileURL, err := providers.ProviderInputString(input, "fileUrl")
	if err != nil {
		return nil, err
	}
	vocabulary, hasVocabulary, err := providers.ProviderOptionalList(input, "vocabulary")
	if err != nil {
		return nil, err
	}
	var vocabularyMap map[string]any
	if hasVocabulary {
		vocabularyMap = map[string]any{}
		for _, raw := range vocabulary {
			entry, ok := raw.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "vocabulary entries must be objects.")
			}
			text, err := providers.ProviderInputString(entry, "text")
			if err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "vocabulary.text must be a non-empty string.")
			}
			weight, ok, err := providers.ProviderOptionalInt(entry, "weight")
			if err != nil || !ok || !((weight >= 1 && weight <= 5) || weight == 50) {
				return nil, contract.Errorf(contract.ErrInvalidInput, "vocabulary.weight must be from 1 to 5, or 50.")
			}
			vocabularyMap[text] = weight
		}
	}
	contextTurns, hasContext, err := providers.ProviderOptionalList(input, "context")
	if err != nil {
		return nil, err
	}
	var contextMessages []any
	if hasContext {
		for _, raw := range contextTurns {
			turn, ok := raw.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "context entries must be objects.")
			}
			userText, err := providers.ProviderInputString(turn, "userText")
			if err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "context.userText must be a non-empty string.")
			}
			assistantText, err := providers.ProviderInputString(turn, "assistantText")
			if err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "context.assistantText must be a non-empty string.")
			}
			contextMessages = append(contextMessages,
				map[string]any{"role": "user", "content": []any{map[string]any{"type": "input_text", "text": userText}}},
				map[string]any{"role": "assistant", "content": []any{map[string]any{"type": "text", "text": assistantText}}},
			)
		}
	}
	diarization, _, err := providers.ProviderOptionalBool(input, "diarizationEnabled")
	if err != nil {
		return nil, err
	}
	speakerCount, hasSpeakerCount, err := providers.ProviderOptionalInt(input, "speakerCount")
	if err != nil {
		return nil, err
	}
	if hasSpeakerCount && !diarization {
		return nil, contract.Errorf(contract.ErrInvalidInput, "speakerCount requires diarizationEnabled.")
	}
	channelIDs := []any{0}
	if raw, ok := input["channelIds"].([]any); ok {
		channelIDs = make([]any, 0, len(raw))
		for _, item := range raw {
			number, valid, err := providers.ProviderOptionalInt(map[string]any{"v": item}, "v")
			if err != nil || !valid {
				return nil, contract.Errorf(contract.ErrInvalidInput, "channelIds must contain only integers.")
			}
			channelIDs = append(channelIDs, number)
		}
	}
	hints, _, err := providers.ProviderOptionalStrings(input, "languageHints")
	if err != nil {
		return nil, err
	}
	parameters := providers.ProviderCompactMap(map[string]any{
		"language_hints":      qwenStringArrayOrNil(hints),
		"channel_id":          channelIDs,
		"vocabulary_id":       providers.ProviderNullableString(input["vocabularyId"]),
		"vocabulary":          qwenMapOrNil(vocabularyMap, hasVocabulary),
		"special_word_filter": providers.ProviderNullableString(input["specialWordFilter"]),
		"diarization_enabled": qwenBoolOrNil(diarization),
		"speaker_count":       qwenIntOrNil(speakerCount, hasSpeakerCount),
	})
	return map[string]any{
		"model": "qwen-audio-3.0-asr-flash-filetrans",
		"input": providers.ProviderCompactMap(map[string]any{
			"file_urls": []any{fileURL},
			"context":   qwenSliceOrNil(contextMessages, hasContext),
		}),
		"parameters": parameters,
	}, nil
}

func qwenImageTranslationBody(input map[string]any) (map[string]any, error) {
	imageURL, err := providers.ProviderInputString(input, "imageUrl")
	if err != nil {
		return nil, err
	}
	target, err := providers.ProviderInputString(input, "targetLanguage")
	if err != nil {
		return nil, err
	}
	var terminologies []any
	if raw, ok, err := providers.ProviderOptionalList(input, "terminologies"); err != nil {
		return nil, err
	} else if ok {
		for _, item := range raw {
			entry, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "terminologies entries must be objects.")
			}
			source, err := providers.ProviderInputString(entry, "source")
			if err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "terminologies.source must be a non-empty string.")
			}
			translation, err := providers.ProviderInputString(entry, "target")
			if err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "terminologies.target must be a non-empty string.")
			}
			terminologies = append(terminologies, map[string]any{"src": source, "tgt": translation})
		}
	}
	sensitivities, _, err := providers.ProviderOptionalStrings(input, "sensitivities")
	if err != nil {
		return nil, err
	}
	var skipSegmentation any
	if flag, ok, err := providers.ProviderOptionalBool(input, "skipImageSegmentation"); err != nil {
		return nil, err
	} else if ok {
		skipSegmentation = map[string]any{"skipImgSegment": flag}
	}
	source := providers.ProviderOptionalString(input, "sourceLanguage")
	if source == "" {
		source = "auto"
	}
	ext := providers.ProviderCompactMap(map[string]any{
		"domainHint":    providers.ProviderNullableString(input["domainHint"]),
		"sensitivities": qwenStringArrayOrNil(sensitivities),
		"terminologies": qwenSliceOrNil(terminologies, terminologies != nil),
		"config":        skipSegmentation,
	})
	qwenInput := providers.ProviderCompactMap(map[string]any{
		"image_url":   imageURL,
		"source_lang": source,
		"target_lang": target,
	})
	if len(ext) > 0 {
		qwenInput["ext"] = ext
	}
	return map[string]any{"model": "qwen-mt-image", "input": qwenInput}, nil
}

func qwenTermPairs(input map[string]any, name, sourceKey, targetKey string) ([]any, error) {
	items, ok, err := providers.ProviderOptionalList(input, name)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, nil
	}
	out := make([]any, 0, len(items))
	for _, raw := range items {
		entry, ok := raw.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s entries must be objects.", name)
		}
		source, err := providers.ProviderInputString(entry, sourceKey)
		if err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s.%s must be a non-empty string.", name, sourceKey)
		}
		target, err := providers.ProviderInputString(entry, targetKey)
		if err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s.%s must be a non-empty string.", name, targetKey)
		}
		out = append(out, map[string]any{"source": source, "target": target})
	}
	return out, nil
}

func qwenNormalizeResponse(action string, payload, input map[string]any) (any, error) {
	output, _ := payload["output"].(map[string]any)
	if output == nil {
		output = map[string]any{}
	}
	usage, _ := payload["usage"].(map[string]any)
	if usage == nil {
		usage = map[string]any{}
	}
	switch action {
	case "qwen.extract_text":
		content, err := qwenFirstMessageContent(output)
		if err != nil {
			return nil, err
		}
		text, _ := content["text"].(string)
		model, _ := payload["model"].(string)
		if model == "" {
			model = "qwen3.5-ocr"
		}
		return map[string]any{
			"content":      text,
			"details":      providers.ProviderNullableObject(content["ocr_result"]),
			"model":        model,
			"inputTokens":  qwenIntOrZero(usage["input_tokens"]),
			"outputTokens": qwenIntOrZero(usage["output_tokens"]),
			"imageTokens":  qwenIntOrZero(usage["image_tokens"]),
		}, nil
	case "qwen.translate_text", "qwen.analyze_document":
		choices, _ := output["choices"].([]any)
		if len(choices) == 0 {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Qwen response omitted output.choices.")
		}
		choice, _ := choices[0].(map[string]any)
		message, _ := choice["message"].(map[string]any)
		content, ok := message["content"].(string)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Qwen response omitted message content.")
		}
		if action == "qwen.translate_text" {
			model, _ := output["model_name"].(string)
			if model == "" {
				model, _ = payload["model"].(string)
			}
			if model == "" {
				model = "qwen-mt-flash"
			}
			return map[string]any{
				"text":         content,
				"model":        model,
				"inputTokens":  qwenIntOrZero(usage["input_tokens"]),
				"outputTokens": qwenIntOrZero(usage["output_tokens"]),
			}, nil
		}
		model, _ := payload["model"].(string)
		if model == "" {
			model = "qwen-doc-turbo"
		}
		return map[string]any{
			"content":      content,
			"model":        model,
			"inputTokens":  qwenIntOrZero(usage["input_tokens"]),
			"outputTokens": qwenIntOrZero(usage["output_tokens"]),
		}, nil
	case "qwen.create_voice_clone":
		voiceID, err := providers.ProviderInputString(output, "voice_id")
		if err != nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Qwen response omitted output.voice_id.")
		}
		return map[string]any{"voiceId": voiceID}, nil
	case "qwen.create_designed_voice":
		voiceID, err := providers.ProviderInputString(output, "voice_id")
		if err != nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Qwen response omitted output.voice_id.")
		}
		preview, _ := output["preview_audio"].(map[string]any)
		data, _ := preview["data"].(string)
		format, _ := preview["response_format"].(string)
		return map[string]any{
			"voiceId":        voiceID,
			"previewAudio":   data,
			"sampleRate":     qwenIntOrZero(preview["sample_rate"]),
			"responseFormat": format,
		}, nil
	case "qwen.list_custom_voices":
		voices := []any{}
		if list, ok := output["voice_list"].([]any); ok {
			for _, raw := range list {
				voice, _ := raw.(map[string]any)
				id, _ := voice["voice_id"].(string)
				voices = append(voices, qwenVoiceFields(voice, id))
			}
		}
		return map[string]any{
			"voices":     voices,
			"pageIndex":  qwenIntOr(output["page_index"], qwenIntOr(input["pageIndex"], 0)),
			"pageSize":   qwenIntOr(output["page_size"], qwenIntOr(input["pageSize"], 10)),
			"totalCount": qwenIntOr(output["total_count"], len(voices)),
		}, nil
	case "qwen.get_custom_voice":
		voiceID, _ := input["voiceId"].(string)
		return qwenVoiceFields(output, voiceID), nil
	case "qwen.delete_custom_voice":
		return map[string]any{"voiceId": input["voiceId"]}, nil
	case "qwen.generate_image":
		images := []any{}
		choices, _ := output["choices"].([]any)
		for _, raw := range choices {
			choice, _ := raw.(map[string]any)
			message, _ := choice["message"].(map[string]any)
			content, _ := message["content"].([]any)
			for _, item := range content {
				entry, _ := item.(map[string]any)
				if image, ok := entry["image"].(string); ok && image != "" {
					images = append(images, image)
				}
			}
		}
		if len(images) == 0 {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Qwen returned no generated images.")
		}
		return map[string]any{
			"images":          images,
			"imageCount":      qwenIntOr(usage["output_image_count"], len(images)),
			"width":           providers.ProviderNullableNumber(usage["output_width"]),
			"height":          providers.ProviderNullableNumber(usage["output_height"]),
			"inputImageCount": qwenIntOrZero(usage["input_image_count"]),
		}, nil
	case "qwen.generate_speech":
		audio, _ := output["audio"].(map[string]any)
		return providers.ProviderCompactMap(map[string]any{
			"audioUrl":  providers.ProviderNullableString(audio["url"]),
			"expiresAt": providers.ProviderNullableNumber(audio["expires_at"]),
		}), nil
	case "qwen.submit_speech_recognition", "qwen.submit_image_translation":
		taskID, err := providers.ProviderInputString(output, "task_id")
		if err != nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Qwen response omitted output.task_id.")
		}
		return map[string]any{"taskId": taskID}, nil
	case "qwen.get_image_translation":
		taskID, _ := input["taskId"].(string)
		if id, ok := output["task_id"].(string); ok && id != "" {
			taskID = id
		}
		status, _ := output["task_status"].(string)
		switch status {
		case "PENDING", "RUNNING":
			return map[string]any{"taskId": taskID, "state": "processing"}, nil
		case "SUCCEEDED":
			return map[string]any{
				"taskId":   taskID,
				"state":    "succeeded",
				"imageUrl": output["image_url"],
			}, nil
		case "FAILED", "CANCELED", "UNKNOWN":
			return qwenFailedTask(taskID, status, output), nil
		default:
			return nil, contract.Errorf(contract.ErrProviderRequest, "Qwen returned an unknown image translation task status: %s.", status)
		}
	default:
		return payload, nil
	}
}

func qwenNormalizeSpeechRecognition(ctx context.Context, client *http.Client, auth, secret string, payload map[string]any, fallbackTaskID any) (any, error) {
	output, _ := payload["output"].(map[string]any)
	if output == nil {
		output = map[string]any{}
	}
	taskID, _ := output["task_id"].(string)
	if taskID == "" {
		taskID, _ = fallbackTaskID.(string)
	}
	status, _ := output["task_status"].(string)
	switch status {
	case "PENDING", "RUNNING":
		return map[string]any{"taskId": taskID, "state": "processing"}, nil
	case "FAILED", "CANCELED", "UNKNOWN":
		return qwenFailedTask(taskID, status, output), nil
	case "SUCCEEDED":
	default:
		return nil, contract.Errorf(contract.ErrProviderRequest, "Qwen returned an unknown task status: %s.", status)
	}
	results, _ := output["results"].([]any)
	var succeeded map[string]any
	for _, raw := range results {
		entry, ok := raw.(map[string]any)
		if ok && entry["subtask_status"] == "SUCCEEDED" {
			succeeded = entry
			break
		}
	}
	if succeeded == nil {
		first, _ := results[0].(map[string]any)
		task := map[string]any{"taskId": taskID, "state": "failed", "error": map[string]any{}}
		if first != nil {
			task["error"] = providers.ProviderCompactMap(map[string]any{
				"code":    providers.ProviderNullableString(first["code"]),
				"message": providers.ProviderNullableString(first["message"]),
			})
		}
		return task, nil
	}
	transcriptionURL, err := providers.ProviderInputString(succeeded, "transcription_url")
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Qwen response omitted output.results.transcription_url.")
	}
	raw, callStatus, err := providers.DoProviderCall(ctx, client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     transcriptionURL,
		Headers: map[string]string{"Authorization": auth},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if callStatus < 200 || callStatus >= 300 {
		return nil, providers.ProviderUpstreamError(raw, callStatus, secret, "Qwen transcription download")
	}
	transcription, err := providers.ProviderJSONObject(raw, "Qwen transcription")
	if err != nil {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Qwen returned an invalid transcription JSON response."), secret)
	}
	usage, _ := payload["usage"].(map[string]any)
	fileURL, _ := transcription["file_url"].(string)
	transcripts := []any{}
	if list, ok := transcription["transcripts"].([]any); ok {
		for _, raw := range list {
			entry, _ := raw.(map[string]any)
			sentences := []any{}
			if rawSentences, ok := entry["sentences"].([]any); ok {
				for _, rawSentence := range rawSentences {
					sentence, _ := rawSentence.(map[string]any)
					var words any
					if rawWords, ok := sentence["words"].([]any); ok {
						wordList := make([]any, 0, len(rawWords))
						for _, rawWord := range rawWords {
							word, _ := rawWord.(map[string]any)
							wordList = append(wordList, providers.ProviderCompactMap(map[string]any{
								"text":        providers.ProviderStringOrEmpty(word["text"]),
								"beginTime":   qwenIntOrZero(word["begin_time"]),
								"endTime":     qwenIntOrZero(word["end_time"]),
								"punctuation": providers.ProviderStringOrEmpty(word["punctuation"]),
							}))
						}
						words = wordList
					}
					sentences = append(sentences, providers.ProviderCompactMap(map[string]any{
						"text":       providers.ProviderStringOrEmpty(sentence["text"]),
						"beginTime":  qwenIntOrZero(sentence["begin_time"]),
						"endTime":    qwenIntOrZero(sentence["end_time"]),
						"sentenceId": qwenIntOrZero(sentence["sentence_id"]),
						"speakerId":  providers.ProviderNullableNumber(sentence["speaker_id"]),
						"language":   providers.ProviderNullableString(sentence["language"]),
						"emotion":    providers.ProviderNullableString(sentence["emotion"]),
						"words":      words,
					}))
				}
			}
			transcripts = append(transcripts, map[string]any{
				"channelId":       qwenIntOrZero(entry["channel_id"]),
				"text":            providers.ProviderStringOrEmpty(entry["text"]),
				"contentDuration": qwenIntOrZero(entry["content_duration_in_milliseconds"]),
				"sentences":       sentences,
			})
		}
	}
	return map[string]any{
		"taskId":           taskID,
		"state":            "succeeded",
		"transcriptionUrl": transcriptionURL,
		"fileUrl":          fileURL,
		"duration":         qwenIntOrZero(usage["duration"]),
		"transcripts":      transcripts,
	}, nil
}

func qwenFailedTask(taskID, status string, output map[string]any) map[string]any {
	state := "expired"
	if status == "FAILED" {
		state = "failed"
	} else if status == "CANCELED" {
		state = "cancelled"
	}
	return map[string]any{
		"taskId": taskID,
		"state":  state,
		"error": providers.ProviderCompactMap(map[string]any{
			"code":    providers.ProviderNullableString(output["code"]),
			"message": providers.ProviderNullableString(output["message"]),
		}),
	}
}

func qwenVoiceFields(voice map[string]any, voiceID string) map[string]any {
	return providers.ProviderCompactMap(map[string]any{
		"voiceId":     voiceID,
		"targetModel": providers.ProviderNullableString(voice["target_model"]),
		"status":      providers.ProviderNullableString(voice["status"]),
		"createdAt":   providers.ProviderNullableString(voice["gmt_create"]),
		"modifiedAt":  providers.ProviderNullableString(voice["gmt_modified"]),
		"voicePrompt": providers.ProviderNullableString(voice["voice_prompt"]),
		"previewText": providers.ProviderNullableString(voice["preview_text"]),
		"resourceUrl": providers.ProviderNullableString(voice["resource_link"]),
	})
}

func qwenFirstMessageContent(output map[string]any) (map[string]any, error) {
	choices, _ := output["choices"].([]any)
	if len(choices) == 0 {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Qwen response omitted output.choices.")
	}
	choice, _ := choices[0].(map[string]any)
	message, _ := choice["message"].(map[string]any)
	content, _ := message["content"].([]any)
	if len(content) == 0 {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Qwen response omitted message content.")
	}
	entry, _ := content[0].(map[string]any)
	return entry, nil
}

func qwenIntOr(value any, fallback int) int {
	if number, ok := providers.ProviderInteger(value); ok {
		return number
	}
	return fallback
}

func qwenIntOrZero(value any) int { return qwenIntOr(value, 0) }
func qwenIntOrNil(value int, present bool) any {
	if !present {
		return nil
	}
	return value
}

func qwenBoolOrNil(value bool) any {
	if value {
		return true
	}
	return nil
}

func qwenStringArrayOrNil(values []string) any {
	if len(values) == 0 {
		return nil
	}
	return values
}

func qwenSliceOrNil(values []any, present bool) any {
	if !present {
		return nil
	}
	return values
}

func qwenMapOrNil(values map[string]any, present bool) any {
	if !present {
		return nil
	}
	return values
}
