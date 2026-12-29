package ai

import (
	"context"
	"encoding/base64"
	"fmt"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const gladiaAPIBaseURL = "https://api.gladia.io"

const gladiaMaxUploadBytes = 10 << 20

type gladiaExecutor struct {
	client  *http.Client
	baseURL string
	upload  providers.TransitUploader
}

func NewGladiaExecutor(upload providers.TransitUploader) *gladiaExecutor {
	return &gladiaExecutor{client: http.DefaultClient, baseURL: gladiaAPIBaseURL, upload: upload}
}

var gladiaActionSpecs = map[string]providers.ActionSpec{
	"gladia.get_transcription":    {Method: http.MethodGet, Path: "/v2/pre-recorded/{id}"},
	"gladia.delete_transcription": {Method: http.MethodDelete, Path: "/v2/pre-recorded/{id}"},
	"gladia.list_transcriptions": {Method: http.MethodGet, Path: "/v2/pre-recorded", Query: []providers.ActionField{
		{Name: "limit", Input: "limit", Kind: providers.ActionPositiveInt},
		{Name: "offset", Input: "offset", Kind: providers.ActionInt},
		{Name: "status", Input: "status", Kind: providers.ActionString},
		{Name: "date", Input: "date", Kind: providers.ActionString},
		{Name: "after_date", Input: "afterDate", Kind: providers.ActionString},
		{Name: "before_date", Input: "beforeDate", Kind: providers.ActionString},
		{Name: "custom_metadata", Input: "customMetadata", Kind: providers.ActionObject},
	}},
	"gladia.start_transcription": {Method: http.MethodPost, Path: "/v2/pre-recorded", Body: []providers.ActionField{
		{Name: "audio_url", Input: "audioUrl", Kind: providers.ActionString, Required: true},
		{Name: "model", Input: "model", Kind: providers.ActionString, Enum: []string{"solaria-1", "solaria-2"}},
		{Name: "sentences", Input: "sentences", Kind: providers.ActionBool},
		{Name: "subtitles", Input: "subtitles", Kind: providers.ActionBool},
		{Name: "diarization", Input: "diarization", Kind: providers.ActionBool},
		{Name: "translation", Input: "translation", Kind: providers.ActionBool},
		{Name: "summarization", Input: "summarization", Kind: providers.ActionBool},
		{Name: "punctuation_enhanced", Input: "punctuationEnhanced", Kind: providers.ActionBool},
		{Name: "callback", Input: "callback", Kind: providers.ActionBool},
		{Name: "callback_config", Input: "callbackConfig", Kind: providers.ActionObject},
		{Name: "custom_vocabulary", Input: "customVocabulary", Kind: providers.ActionRaw},
		{Name: "custom_spelling", Input: "customSpelling", Kind: providers.ActionRaw},
		{Name: "moderation", Input: "moderation", Kind: providers.ActionRaw},
		{Name: "named_entity_recognition", Input: "namedEntityRecognition", Kind: providers.ActionBool},
		{Name: "chapterization", Input: "chapterization", Kind: providers.ActionBool},
		{Name: "name_consistency", Input: "nameConsistency", Kind: providers.ActionBool},
		{Name: "structured_data_extraction", Input: "structuredDataExtraction", Kind: providers.ActionRaw},
		{Name: "sentiment_analysis", Input: "sentimentAnalysis", Kind: providers.ActionBool},
		{Name: "audio_to_llm", Input: "audioToLlm", Kind: providers.ActionRaw},
		{Name: "display_mode", Input: "displayMode", Kind: providers.ActionString},
		{Name: "pii_redaction", Input: "piiRedaction", Kind: providers.ActionRaw},
		{Name: "custom_metadata", Input: "customMetadata", Kind: providers.ActionObject},
		{Name: "language_config", Input: "languageConfig", Kind: providers.ActionObject},
		{Name: "subtitles_config", Input: "subtitlesConfig", Kind: providers.ActionObject},
		{Name: "diarization_config", Input: "diarizationConfig", Kind: providers.ActionObject},
		{Name: "translation_config", Input: "translationConfig", Kind: providers.ActionObject},
		{Name: "summarization_config", Input: "summarizationConfig", Kind: providers.ActionObject},
	}},
}

func (e *gladiaExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	spec, hasSpec := gladiaActionSpecs[req.ActionID]
	if !hasSpec && req.ActionID != "gladia.upload_file" && req.ActionID != "gladia.download_transcription_audio" {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Gladia", providers.APIKeyHeader("x-gladia-key", ""))
	if err != nil {
		return nil, err
	}
	headers := map[string]string{auth.HeaderName: auth.HeaderValue}

	switch req.ActionID {
	case "gladia.upload_file":
		return e.uploadFile(ctx, req.Input, headers, secret)
	case "gladia.download_transcription_audio":
		return e.downloadAudio(ctx, req, headers, secret)
	}

	return providers.ExecuteActionSpec(ctx, e.client, e.baseURL, spec, req.Input, headers, secret)
}

func (e *gladiaExecutor) uploadFile(ctx context.Context, input map[string]any, headers map[string]string, secret string) (any, error) {
	sources := 0
	for _, key := range []string{"file", "contentBase64", "sourceUrl"} {
		if input[key] != nil {
			sources++
		}
	}
	if sources != 1 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "exactly one of file, contentBase64, or sourceUrl is required.")
	}
	fileName := providers.ProviderOptionalString(input, "fileName")
	mimeType := providers.ProviderOptionalString(input, "mimeType")
	var content []byte
	var err error
	if encoded := providers.ProviderOptionalString(input, "contentBase64"); encoded != "" {
		if fileName == "" {
			fileName = "gladia-upload.bin"
		}
		content, err = base64.StdEncoding.DecodeString(encoded)
		if err != nil || len(content) > gladiaMaxUploadBytes {
			return nil, contract.Errorf(contract.ErrInvalidInput, "contentBase64 must be valid base64 under %d bytes.", gladiaMaxUploadBytes)
		}
	} else if filePath := providers.ProviderOptionalString(input, "file"); filePath != "" {
		if fileName == "" {
			fileName = path.Base(filePath)
		}
		content, err = os.ReadFile(filePath)
		if err != nil || len(content) > gladiaMaxUploadBytes {
			return nil, contract.Errorf(contract.ErrInvalidInput, "file must be a readable path under %d bytes.", gladiaMaxUploadBytes)
		}
	} else {
		sourceURL, err := url.Parse(providers.ProviderOptionalString(input, "sourceUrl"))
		if err != nil || (sourceURL.Scheme != "http" && sourceURL.Scheme != "https") || sourceURL.Host == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "sourceUrl must be an absolute http(s) URL.")
		}
		if err := providers.CheckPublicProviderTarget(sourceURL.Hostname()); err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "sourceUrl must target a public address.")
		}
		raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{Method: http.MethodGet, URL: sourceURL.String()})
		if err != nil {
			return nil, providers.ProviderRedactError(err, secret)
		}
		if status < 200 || status >= 300 {
			decoded, _ := providers.ProviderJSONValue(raw)
			return nil, providers.ProviderStatusError(status, gladiaErrorMessage(decoded, fmt.Sprintf("Gladia sourceUrl failed with HTTP %d.", status), secret))
		}
		content = raw
		if fileName == "" {
			fileName = path.Base(sourceURL.Path)
		}
		if mimeType == "" {
			mimeType = http.DetectContentType(content)
		}
	}
	if fileName == "" {
		fileName = "gladia-upload.bin"
	}
	if mimeType == "" {
		if detected := mime.TypeByExtension(path.Ext(fileName)); detected != "" {
			mimeType = detected
		} else {
			mimeType = "application/octet-stream"
		}
	}
	body := &providers.MultipartBody{Parts: []providers.MultipartPart{{
		Name: "audio", FileName: fileName, ContentType: mimeType, Content: content,
	}}}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodPost, URL: strings.TrimRight(e.baseURL, "/") + "/v2/upload", Multipart: body, Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	decoded, decodeErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, gladiaErrorMessage(decoded, fmt.Sprintf("Gladia request failed with HTTP %d.", status), secret))
	}
	if decodeErr != nil {
		return nil, decodeErr
	}
	record, ok := decoded.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Gladia returned an invalid upload response.")
	}
	audioURL, ok := record["audio_url"].(string)
	if !ok || audioURL == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Gladia upload response is missing audio_url.")
	}
	metadata, _ := record["audio_metadata"].(map[string]any)
	if metadata == nil {
		metadata = map[string]any{}
	}

	return map[string]any{"audioUrl": audioURL, "metadata": metadata}, nil
}

func (e *gladiaExecutor) downloadAudio(ctx context.Context, req contract.ExecuteRequest, headers map[string]string, secret string) (any, error) {
	id, err := providers.ProviderInputString(req.Input, "id")
	if err != nil {
		return nil, err
	}
	copyHeaders := map[string]string{}
	for name, value := range headers {
		copyHeaders[name] = value
	}
	copyHeaders["accept"] = "*/*"
	var responseHeader http.Header
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:         http.MethodGet,
		URL:            strings.TrimRight(e.baseURL, "/") + "/v2/pre-recorded/" + providers.JSEncode(id) + "/file",
		Headers:        copyHeaders,
		ResponseHeader: &responseHeader,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		decoded, _ := providers.ProviderJSONValue(raw)
		return nil, providers.ProviderStatusError(status, gladiaErrorMessage(decoded, fmt.Sprintf("Gladia request failed with HTTP %d.", status), secret))
	}
	if e.upload == nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "Transit file storage is not enabled.")
	}
	mimeType := providers.ProviderOptionalString(req.Input, "mimeType")
	if mimeType == "" {
		if headerType := responseHeader.Get("Content-Type"); headerType != "" {
			mimeType = strings.TrimSpace(strings.SplitN(headerType, ";", 2)[0])
		} else {
			mimeType = strings.SplitN(http.DetectContentType(raw), ";", 2)[0]
		}
	}
	name := providers.ProviderOptionalString(req.Input, "fileName")
	if name == "" {
		name = "gladia-" + id
		switch mimeType {
		case "audio/wav":
			name += ".wav"
		case "audio/mpeg":
			name += ".mp3"
		default:
			name += ".bin"
		}
	}
	record, err := e.upload(ctx, req.Token, name, raw, mimeType)
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"id": id, "name": name, "mimeType": mimeType,
		"sizeBytes": len(raw), "fileId": strconv.FormatInt(record.ID, 10),
		"downloadUrl": "/v1/files/" + strconv.FormatInt(record.ID, 10),
	}, nil
}

func gladiaErrorMessage(decoded any, fallback, secret string) string {
	message := providers.ProviderErrorMessage(decoded)
	if message == "" {
		message = fallback
	}
	return providers.ProviderRedactKey(message, secret)
}
