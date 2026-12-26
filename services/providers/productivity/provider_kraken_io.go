package productivity

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	krakenIOAPIBaseURL = "https://api.kraken.io"
	krakenIOUploadName = "upload.bin"
)

// krakenIOExecutor implements the Kraken.io account status and image optimization actions.
type krakenIOExecutor struct {
	client  *http.Client
	baseURL string
	upload  providers.TransitUploader
}

func NewKrakenIOExecutor(upload providers.TransitUploader) *krakenIOExecutor {
	return &krakenIOExecutor{client: http.DefaultClient, baseURL: krakenIOAPIBaseURL, upload: upload}
}

func (e *krakenIOExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	secret, err := providers.ParseAPIKeyCredential(req.Credentials, "Kraken.io")
	if err != nil {
		return nil, err
	}
	var credential struct {
		APIKey    string `json:"apiKey"`
		APISecret string `json:"apiSecret"`
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Kraken.io Connection credential must be JSON with apiKey and apiSecret.")
	}
	apiSecret := strings.TrimSpace(credential.APISecret)
	if apiSecret == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Kraken.io Connection credential needs an apiSecret.")
	}
	auth := map[string]any{"api_key": secret, "api_secret": apiSecret}

	switch req.ActionID {
	case "kraken_io.get_user_status":
		return e.userStatus(ctx, auth, secret, apiSecret)
	case "kraken_io.optimize_image":
		return e.optimize(ctx, req, auth, secret, apiSecret)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *krakenIOExecutor) call(ctx context.Context, endpoint string, call providers.ProviderCall, secret, apiSecret string) (map[string]any, error) {
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:           call.Method,
		URL:              strings.TrimRight(e.baseURL, "/") + endpoint,
		Body:             call.Body,
		Form:             call.Form,
		Multipart:        call.Multipart,
		Headers:          call.Headers,
		MaxResponseBytes: call.MaxResponseBytes,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(providers.ProviderRedactError(err, secret), apiSecret)
	}
	if status < 200 || status >= 300 {
		err = providers.ProviderUpstreamError(raw, status, secret, "Kraken.io")
		err = providers.ProviderRedactError(err, apiSecret)
		return nil, err
	}
	payload, err := providers.ProviderJSONObject(raw, "Kraken.io")
	if err != nil {
		return nil, err
	}
	if success, ok := payload["success"].(bool); ok && !success {
		message := providers.ProviderExtractErrorMessage(raw)
		if message == "" {
			message = "Kraken.io request failed."
		}
		return nil, providers.ProviderRedactError(
			providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, message), secret), apiSecret,
		)
	}

	return payload, nil
}

func (e *krakenIOExecutor) userStatus(ctx context.Context, auth map[string]any, secret, apiSecret string) (any, error) {
	payload, err := e.call(ctx, "/user_status", providers.ProviderCall{
		Method:  http.MethodPost,
		Body:    map[string]any{"auth": auth},
		Headers: map[string]string{"content-type": "application/json"},
	}, secret, apiSecret)
	if err != nil {
		return nil, err
	}
	active, _ := payload["active"].(bool)
	planName, _ := payload["plan_name"].(string)
	quotaTotal, err := krakenIOInt(payload["quota_total"], "quota_total")
	if err != nil {
		return nil, err
	}
	quotaUsed, err := krakenIOInt(payload["quota_used"], "quota_used")
	if err != nil {
		return nil, err
	}
	quotaRemaining, err := krakenIOInt(payload["quota_remaining"], "quota_remaining")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"active":         active && payload["success"] == true,
		"planName":       planName,
		"quotaTotal":     quotaTotal,
		"quotaUsed":      quotaUsed,
		"quotaRemaining": quotaRemaining,
	}, nil
}

func (e *krakenIOExecutor) optimize(ctx context.Context, req contract.ExecuteRequest, auth map[string]any, secret, apiSecret string) (any, error) {
	if e.upload == nil {
		return nil, contract.Errorf(contract.ErrPolicyDenied, "Transit file storage is not enabled.")
	}
	sourceURL := strings.TrimSpace(providers.ProviderOptionalString(req.Input, "sourceUrl"))
	contentBase64 := strings.TrimSpace(providers.ProviderOptionalString(req.Input, "contentBase64"))
	if sourceURL == "" && contentBase64 == "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "sourceUrl or contentBase64 is required.")
	}
	if quality, ok, err := providers.ProviderOptionalInt(req.Input, "quality"); err != nil {
		return nil, err
	} else if ok && (quality < 1 || quality > 100) {
		return nil, contract.Errorf(contract.ErrInvalidInput, "quality must be between 1 and 100.")
	}
	if resize, ok := req.Input["resize"].(map[string]any); ok {
		if strategy := providers.ProviderOptionalString(resize, "strategy"); strategy != "" {
			valid := map[string]bool{"exact": true, "portrait": true, "landscape": true, "auto": true, "fit": true, "crop": true, "square": true, "fill": true}
			if !valid[strategy] {
				return nil, contract.Errorf(contract.ErrInvalidInput, "resize.strategy is invalid.")
			}
		}
	}

	payload := map[string]any{"auth": auth, "wait": true}
	for from, to := range map[string]string{
		"lossy": "lossy", "quality": "quality", "dev": "dev", "autoOrient": "auto_orient",
		"preserveMeta": "preserve_meta", "chromaSubsampling": "chroma_subsampling",
	} {
		if value, ok := req.Input[from]; ok {
			payload[to] = value
		}
	}
	if resize, ok := req.Input["resize"].(map[string]any); ok {
		converted := map[string]any{}
		for from, to := range map[string]string{
			"strategy": "strategy", "width": "width", "height": "height", "size": "size",
			"x": "x", "y": "y", "scale": "scale", "cropMode": "crop_mode",
			"background": "background", "enhance": "enhance",
		} {
			if value, ok := resize[from]; ok {
				converted[to] = value
			}
		}
		payload["resize"] = converted
	}
	if convert, ok := req.Input["convert"].(map[string]any); ok {
		converted := map[string]any{}
		for from, to := range map[string]string{"format": "format", "background": "background", "keepExtension": "keep_extension"} {
			if value, ok := convert[from]; ok {
				converted[to] = value
			}
		}
		payload["convert"] = converted
	}

	var result map[string]any
	var err error
	if sourceURL != "" {
		payload["url"] = sourceURL
		result, err = e.call(ctx, "/v1/url", providers.ProviderCall{
			Method: http.MethodPost, Body: payload, Headers: map[string]string{"content-type": "application/json"},
		}, secret, apiSecret)
	} else {
		decoded, decodeErr := base64.StdEncoding.DecodeString(contentBase64)
		if decodeErr != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "contentBase64 must be valid Base64.")
		}
		encoded, encodeErr := json.Marshal(payload)
		if encodeErr != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "The Kraken.io request body is invalid.")
		}
		fileName := strings.TrimSpace(providers.ProviderOptionalString(req.Input, "fileName"))
		if fileName == "" {
			fileName = krakenIOUploadName
		}
		result, err = e.call(ctx, "/v1/upload", providers.ProviderCall{
			Method: http.MethodPost,
			Multipart: &providers.MultipartBody{Parts: []providers.MultipartPart{
				{Name: "data", Content: encoded},
				{Name: "file", FileName: fileName, Content: decoded},
			}},
		}, secret, apiSecret)
	}
	if err != nil {
		return nil, err
	}

	krakedURL, _ := result["kraked_url"].(string)
	if krakedURL == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Kraken.io response is missing kraked_url.")
	}
	parsed, parseErr := url.Parse(krakedURL)
	if parseErr != nil || parsed.Host == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Kraken.io returned an invalid kraked_url.")
	}
	fileName := providers.ProviderOptionalString(req.Input, "fileName")
	if fileName == "" {
		fileName = path.Base(parsed.Path)
	}
	if fileName == "" || fileName == "." || fileName == "/" {
		fileName = "optimized.bin"
	}
	responseHeaders := http.Header{}
	raw, status, callErr := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet, URL: krakedURL, ResponseHeader: &responseHeaders,
		MaxResponseBytes: contract.MaxFileBytes,
	})
	if callErr != nil {
		return nil, providers.ProviderRedactError(providers.ProviderRedactError(callErr, secret), apiSecret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderUpstreamError(raw, status, secret, "Kraken.io")
	}
	contentType := responseHeaders.Get("content-type")
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	record, uploadErr := e.upload(ctx, req.Token, fileName, raw, contentType)
	if uploadErr != nil {
		return nil, uploadErr
	}
	originalSize, err := krakenIOInt(result["original_size"], "original_size")
	if err != nil {
		return nil, err
	}
	optimizedSize, err := krakenIOInt(result["kraked_size"], "kraked_size")
	if err != nil {
		return nil, err
	}
	savedBytes, err := krakenIOInt(result["saved_bytes"], "saved_bytes")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"fileName":      record.Filename,
		"originalSize":  originalSize,
		"optimizedSize": optimizedSize,
		"savedBytes":    savedBytes,
		"krakedUrl":     krakedURL,
		"contentType":   contentType,
		"contentLength": len(raw),
		"file": map[string]any{
			"name":        record.Filename,
			"mimetype":    contentType,
			"mimeType":    contentType,
			"fileId":      record.ID,
			"downloadUrl": "/v1/files/" + strconv.FormatInt(record.ID, 10),
			"sizeBytes":   len(raw),
		},
	}, nil
}

func krakenIOInt(value any, name string) (int, error) {
	switch typed := value.(type) {
	case float64:
		if typed == float64(int(typed)) {
			return int(typed), nil
		}
	case int:
		return typed, nil
	}
	return 0, contract.Errorf(contract.ErrProviderRequest, "Kraken.io response is missing %s.", name)
}
