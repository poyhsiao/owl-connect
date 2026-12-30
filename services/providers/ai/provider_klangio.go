package ai

import (
	"context"
	"encoding/base64"
	"io"
	"mime"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	klangioBaseURL              = "https://api.klang.io"
	klangioMaxUploadSourceBytes = 100 << 20
)

type klangioSpec struct {
	path  string
	query []string
}

func klangioSpecs() map[string]klangioSpec {
	return map[string]klangioSpec{
		"klangio.create_transcription_job":              {path: "/transcription", query: []string{"model", "title", "composer", "webhookUrl"}},
		"klangio.create_chord_recognition_job":          {path: "/chord-recognition", query: []string{"vocabulary", "webhookUrl"}},
		"klangio.create_chord_recognition_extended_job": {path: "/chord-recognition-extended", query: []string{"vocabulary", "webhookUrl"}},
		"klangio.create_beat_tracking_job":              {path: "/beat-tracking", query: []string{"webhookUrl"}},
		"klangio.create_strum_recognition_job":          {path: "/strum-recognition", query: []string{"webhookUrl"}},
		"klangio.create_source_separation_job":          {path: "/source-separation", query: []string{"model", "output", "webhookUrl"}},
	}
}

// klangioExecutor implements the Klangio music-analysis job and download actions.
type klangioExecutor struct {
	client  *http.Client
	baseURL string
	upload  providers.TransitUploader
}

func NewKlangioExecutor(upload providers.TransitUploader) *klangioExecutor {
	return &klangioExecutor{client: http.DefaultClient, baseURL: klangioBaseURL, upload: upload}
}

func (e *klangioExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Klangio", providers.APIKeyHeader("kl-api-key", ""))
	if err != nil {
		return nil, err
	}
	if spec, ok := klangioSpecs()[req.ActionID]; ok {
		return e.createJob(ctx, auth, secret, spec, req.Input)
	}

	switch req.ActionID {
	case "klangio.get_job_status":
		jobID, err := providers.ProviderInputString(req.Input, "jobId")
		if err != nil {
			return nil, err
		}
		raw, status, err := e.call(ctx, auth, secret, http.MethodGet, "/job/"+providers.JSEncode(jobID)+"/status", nil, nil, "application/json")
		if err != nil {
			return nil, err
		}
		payload, err := providers.ProviderJSONValue(raw)
		if err != nil {
			return nil, providers.ProviderStatusError(status, "Klangio status response was not valid JSON.")
		}
		object, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "Klangio status response was not an object.")
		}
		jobStatus, _ := object["status"].(string)
		if jobStatus == "" {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "Klangio status response is missing status.")
		}
		return map[string]any{"status": jobStatus, "error": providers.ProviderNullableString(object["error"])}, nil
	case "klangio.download_job_result":
		jobID, err := providers.ProviderInputString(req.Input, "jobId")
		if err != nil {
			return nil, err
		}
		resultType, err := providers.ProviderInputString(req.Input, "resultType")
		if err != nil {
			return nil, err
		}
		segment, filename, fallbackMime := klangioResultType(resultType)
		if segment == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "resultType is invalid.")
		}
		return e.download(ctx, auth, secret, "/job/"+providers.JSEncode(jobID)+"/"+segment,
			nil, "klangio-"+jobID+"-"+filename, fallbackMime)
	case "klangio.download_source_separation_audio":
		jobID, err := providers.ProviderInputString(req.Input, "jobId")
		if err != nil {
			return nil, err
		}
		stemType, err := providers.ProviderInputString(req.Input, "stemType")
		if err != nil {
			return nil, err
		}
		switch stemType {
		case "vocals", "bass", "drums", "other", "piano", "guitar":
		default:
			return nil, contract.Errorf(contract.ErrInvalidInput, "stemType is invalid.")
		}
		query := url.Values{"stem_type": {stemType}}
		return e.download(ctx, auth, secret, "/job/"+providers.JSEncode(jobID)+"/audio",
			query, "klangio-"+jobID+"-"+stemType, "application/octet-stream")
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *klangioExecutor) createJob(
	ctx context.Context,
	auth providers.APIKeyAuth,
	secret string,
	spec klangioSpec,
	input map[string]any,
) (any, error) {
	switch spec.path {
	case "/transcription":
		model, err := providers.ProviderInputString(input, "model")
		if err != nil {
			return nil, err
		}
		switch model {
		case "piano", "guitar", "bass", "vocal", "universal", "lead", "detect", "drums",
			"multi", "wind", "string", "piano_arrangement":
		default:
			return nil, contract.Errorf(contract.ErrInvalidInput, "model is invalid.")
		}
		outputs, ok := input["outputs"].([]any)
		if !ok || len(outputs) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "outputs must be a non-empty array.")
		}
		for _, item := range outputs {
			if _, ok := item.(string); !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "outputs must contain strings.")
			}
		}
	case "/chord-recognition", "/chord-recognition-extended":
		vocabulary, err := providers.ProviderInputString(input, "vocabulary")
		if err != nil {
			return nil, err
		}
		if vocabulary != "major-minor" && vocabulary != "full" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "vocabulary must be major-minor or full.")
		}
	case "/source-separation":
		if model := providers.ProviderOptionalString(input, "model"); model != "" && model != "six-stems" && model != "four-stems" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "model must be six-stems or four-stems.")
		}
		if output := providers.ProviderOptionalString(input, "output"); output != "" && output != "wav" && output != "mp3" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "output must be wav or mp3.")
		}
	}

	source, err := e.uploadSource(ctx, input["file"])
	if err != nil {
		return nil, err
	}
	parts := []providers.MultipartPart{{
		Name: "file", FileName: source.filename, ContentType: source.mimeType, Content: source.bytes,
	}}
	if spec.path == "/transcription" {
		for _, item := range input["outputs"].([]any) {
			parts = append(parts, providers.MultipartPart{Name: "outputs", Content: []byte(item.(string))})
		}
	}
	query := url.Values{}
	for _, field := range spec.query {
		if text := providers.ProviderOptionalString(input, field); text != "" {
			output := strings.TrimSuffix(field, "Url")
			if output == "webhook" {
				output = "webhook_url"
			}
			query.Set(output, text)
		}
	}
	raw, _, err := e.call(ctx, auth, secret, http.MethodPost, spec.path, &providers.MultipartBody{Parts: parts}, query, "application/json")
	if err != nil {
		return nil, err
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "Klangio job response was not valid JSON.")
	}
	object, ok := payload.(map[string]any)
	if !ok {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "Klangio job response was not an object.")
	}
	out := map[string]any{
		"jobId":             providers.ProviderNullableString(object["job_id"]),
		"creationDate":      providers.ProviderNullableString(object["creation_date"]),
		"deletionDate":      providers.ProviderNullableString(object["deletion_date"]),
		"statusEndpointUrl": providers.ProviderNullableString(object["status_endpoint_url"]),
	}
	if out["jobId"] == "" {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "Klangio job response is missing job_id.")
	}
	generated := map[string]any{}
	for key, output := range map[string]string{
		"gen_xml": "mxml", "gen_midi": "midi", "gen_midi_quant": "midiQuant",
		"gen_gp5": "gp5", "gen_pdf": "pdf",
	} {
		if value, ok := object[key].(bool); ok {
			generated[output] = value
		}
	}
	if len(generated) > 0 {
		out["generatedOutputs"] = generated
	}

	return out, nil
}

type klangioFileSource struct {
	filename string
	mimeType string
	bytes    []byte
}

func (e *klangioExecutor) uploadSource(ctx context.Context, value any) (klangioFileSource, error) {
	file, ok := value.(map[string]any)
	if !ok {
		return klangioFileSource{}, contract.Errorf(contract.ErrInvalidInput, "file must be an object.")
	}
	fileName, _ := file["fileName"].(string)
	mimeType, _ := file["mimeType"].(string)
	if sourceURL := providers.ProviderOptionalString(file, "url"); sourceURL != "" {
		parsed, err := url.Parse(sourceURL)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
			return klangioFileSource{}, contract.Errorf(contract.ErrInvalidInput, "file.url must be a public http(s) URL.")
		}
		client := e.client
		if client == nil {
			client = http.DefaultClient
		}
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, sourceURL, nil)
		if err != nil {
			return klangioFileSource{}, contract.Errorf(contract.ErrInvalidInput, "file.url is invalid.")
		}
		response, err := providers.ProviderHTTPClient(ctx, client).Do(request)
		if err != nil {
			return klangioFileSource{}, contract.Errorf(contract.ErrProviderRequest, "Fetching file.url failed: %s.", err)
		}
		defer response.Body.Close()
		if response.StatusCode < 200 || response.StatusCode >= 300 {
			return klangioFileSource{}, providers.ProviderStatusError(http.StatusBadRequest, "Fetching file.url failed with HTTP "+strconv.Itoa(response.StatusCode))
		}
		data, err := io.ReadAll(io.LimitReader(response.Body, klangioMaxUploadSourceBytes+1))
		if err != nil {
			return klangioFileSource{}, contract.Errorf(contract.ErrProviderRequest, "Reading file.url failed: %s.", err)
		}
		if len(data) == 0 || len(data) > klangioMaxUploadSourceBytes {
			return klangioFileSource{}, contract.Errorf(contract.ErrInvalidInput, "file.url must return 1 to %d bytes.", klangioMaxUploadSourceBytes)
		}
		if fileName == "" {
			fileName = path.Base(parsed.Path)
			if fileName == "." || fileName == "/" {
				fileName = "audio.bin"
			}
		}
		if mimeType == "" {
			mimeType = response.Header.Get("Content-Type")
		}
		if mimeType == "" {
			mimeType = "application/octet-stream"
		}
		return klangioFileSource{filename: fileName, mimeType: mimeType, bytes: data}, nil
	}

	encoded, _ := file["contentBase64"].(string)
	if encoded == "" {
		return klangioFileSource{}, contract.Errorf(contract.ErrInvalidInput, "file.url or file.contentBase64 is required.")
	}
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return klangioFileSource{}, contract.Errorf(contract.ErrInvalidInput, "file.contentBase64 must be valid base64.")
	}
	if len(data) == 0 || len(data) > klangioMaxUploadSourceBytes {
		return klangioFileSource{}, contract.Errorf(contract.ErrInvalidInput, "file.contentBase64 exceeds %d bytes.", klangioMaxUploadSourceBytes)
	}
	if fileName == "" {
		return klangioFileSource{}, contract.Errorf(contract.ErrInvalidInput, "file.fileName is required when using contentBase64.")
	}
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}

	return klangioFileSource{filename: fileName, mimeType: mimeType, bytes: data}, nil
}

func (e *klangioExecutor) download(
	ctx context.Context,
	auth providers.APIKeyAuth,
	secret, route string,
	query url.Values,
	filename, fallbackMime string,
) (any, error) {
	if e.upload == nil {
		return nil, contract.Errorf(contract.ErrPolicyDenied, "Transit file storage is not enabled.")
	}
	raw, _, err := e.call(ctx, auth, secret, http.MethodGet, route, nil, query, "*/*")
	if err != nil {
		return nil, err
	}
	if len(raw) == 0 {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "Klangio download response did not include file bytes.")
	}
	contentType := fallbackMime
	if detected := http.DetectContentType(raw); detected != "" && fallbackMime == "application/octet-stream" {
		contentType = detected
	}
	if ext := klangioExtension(contentType, filename); ext != "" && !strings.HasSuffix(strings.ToLower(filename), strings.ToLower(ext)) {
		filename += ext
	}
	record, err := e.upload(ctx, nil, filename, raw, contentType)
	if err != nil {
		return nil, err
	}
	id := strconv.FormatInt(record.ID, 10)
	return map[string]any{
		"file": map[string]any{
			"name":        record.Filename,
			"mimetype":    contentType,
			"mimeType":    contentType,
			"fileId":      id,
			"downloadUrl": "/v1/files/" + id,
			"sizeBytes":   record.Size,
		},
		"contentType":   contentType,
		"contentLength": record.Size,
	}, nil
}

func (e *klangioExecutor) call(
	ctx context.Context,
	auth providers.APIKeyAuth,
	secret, method, route string,
	multipart *providers.MultipartBody,
	query url.Values,
	accept string,
) ([]byte, int, error) {
	target := strings.TrimRight(e.baseURL, "/") + route
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	headers := map[string]string{auth.HeaderName: auth.HeaderValue, "Accept": accept}
	call := providers.ProviderCall{Method: method, URL: target, Headers: headers}
	if multipart != nil {
		call.Multipart = multipart
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, status, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return raw, status, klangioStatusError(raw, status, secret)
	}

	return raw, status, nil
}

func klangioResultType(resultType string) (string, string, string) {
	switch resultType {
	case "mxml":
		return "xml", "musicxml.musicxml", "application/vnd.recordare.musicxml+xml"
	case "midi":
		return "midi", "midi.mid", "audio/midi"
	case "midi_quant":
		return "midi_quant", "midi-quant.mid", "audio/midi"
	case "pdf":
		return "pdf", "score.pdf", "application/pdf"
	case "gp5":
		return "gp5", "score.gp5", "application/octet-stream"
	case "json":
		return "json", "result.json", "application/json"
	default:
		return "", "", ""
	}
}

func klangioExtension(contentType, filename string) string {
	if ext := strings.TrimPrefix(path.Ext(filename), "."); ext != "" {
		return "." + ext
	}
	if exts, err := mime.ExtensionsByType(contentType); err == nil && len(exts) > 0 {
		return exts[0]
	}

	return ""
}

func klangioStatusError(raw []byte, status int, secret string) error {
	message := ""
	if value, err := providers.ProviderJSONValue(raw); err == nil {
		switch typed := value.(type) {
		case string:
			message = strings.TrimSpace(typed)
		case map[string]any:
			for _, field := range []string{"description", "message", "error"} {
				if text, _ := typed[field].(string); strings.TrimSpace(text) != "" {
					message = text
					break
				}
			}
			if message == "" {
				if detail, ok := typed["detail"].([]any); ok && len(detail) > 0 {
					if first, ok := detail[0].(map[string]any); ok {
						message, _ = first["msg"].(string)
						if message == "" {
							message, _ = first["type"].(string)
						}
					}
				} else if text, ok := typed["detail"].(string); ok {
					message = text
				}
			}
		}
	}
	if message == "" {
		message = "Klangio request failed with HTTP " + strconv.Itoa(status)
	}

	return providers.ProviderStatusError(status, providers.ProviderRedactKey(message, secret))
}
