package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/models"
	"app/services/contract"
	"app/services/providers"
)

const screenshotoneBaseURL = "https://api.screenshotone.com"

type screenshotoneExecutor struct {
	client  *http.Client
	baseURL string
	upload  providers.TransitUploader
}

func NewScreenshotOneExecutor(upload providers.TransitUploader) *screenshotoneExecutor {
	return &screenshotoneExecutor{client: http.DefaultClient, baseURL: screenshotoneBaseURL, upload: upload}
}

func (e *screenshotoneExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	_, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "ScreenshotOne", providers.APIKeyQuery("access_key"))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	switch req.ActionID {
	case "screenshotone.get_usage":
		payload, status, err := e.request(ctx, http.MethodGet, "/usage?"+url.Values{"access_key": {secret}}.Encode(), nil, secret)
		if err != nil {
			return nil, err
		}
		if status < 200 || status >= 300 {
			return nil, screenshotoneUpstreamError(payload, status, secret)
		}
		return providers.ProviderJSONObject(payload, "ScreenshotOne")
	case "screenshotone.list_devices":
		payload, status, err := e.request(ctx, http.MethodGet, "/devices?"+url.Values{"access_key": {secret}}.Encode(), nil, secret)
		if err != nil {
			return nil, err
		}
		if status < 200 || status >= 300 {
			return nil, screenshotoneUpstreamError(payload, status, secret)
		}
		value, err := providers.ProviderJSONValue(payload)
		if err != nil {
			return nil, providers.ProviderRedactError(err, secret)
		}
		if devices, ok := value.([]any); ok {
			return map[string]any{"devices": devices}, nil
		}
		return value, nil
	case "screenshotone.take_screenshot":
		if screenshotoneSourceCount(input) != 1 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "exactly one of url, html, or markdown is required.")
		}
		responseType := providers.ProviderOptionalString(input, "response_type")
		if responseType == "" {
			responseType = "by_format"
		}
		if responseType == "empty" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "response_type=empty is not supported.")
		}
		if responseType == "json" && input["cache"] != true {
			return nil, contract.Errorf(contract.ErrInvalidInput, "response_type=json requires cache=true.")
		}
		if responseType != "json" && e.upload == nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "take_screenshot requires transit file storage.")
		}
		return e.postCapture(ctx, req.Token, "/take", input, secret, "screenshot")
	case "screenshotone.take_animated_screenshot":
		hasWidth, hasHeight := input["width"] != nil, input["height"] != nil
		if hasWidth != hasHeight {
			return nil, contract.Errorf(contract.ErrInvalidInput, "width and height must be provided together.")
		}
		hasClip := input["clip_x"] != nil || input["clip_y"] != nil || input["clip_width"] != nil || input["clip_height"] != nil
		if hasClip && providers.ProviderOptionalString(input, "format") != "gif" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "clip parameters require format=gif.")
		}
		if omitBackground, ok, err := providers.OptionalBool(input, "omit_background"); err != nil {
			return nil, err
		} else if ok && omitBackground && providers.ProviderOptionalString(input, "format") != "mov" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "omit_background requires format=mov.")
		}
		if e.upload == nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "take_animated_screenshot requires transit file storage.")
		}
		return e.postCapture(ctx, req.Token, "/animate", input, secret, "animation")
	case "screenshotone.take_bulk_screenshots":
		if err := screenshotoneValidateBulk(input); err != nil {
			return nil, err
		}
		body := screenshotoneBodyWithKey(input, secret)
		payload, status, err := e.request(ctx, http.MethodPost, "/bulk", body, secret)
		if err != nil {
			return nil, err
		}
		if status < 200 || status >= 300 {
			return nil, screenshotoneUpstreamError(payload, status, secret)
		}
		value, err := providers.ProviderJSONValue(payload)
		if err != nil {
			return nil, providers.ProviderRedactError(err, secret)
		}
		if object, ok := value.(map[string]any); ok {
			return object, nil
		}
		return nil, contract.Errorf(contract.ErrProviderRequest, "ScreenshotOne bulk response is invalid.")
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *screenshotoneExecutor) postCapture(ctx context.Context, token *models.RuntimeToken, path string, input map[string]any, secret, kind string) (any, error) {
	body := screenshotoneBodyWithKey(input, secret)
	raw, status, err := e.request(ctx, http.MethodPost, path, body, secret)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, screenshotoneUpstreamError(raw, status, secret)
	}
	if kind == "screenshot" && providers.ProviderOptionalString(input, "response_type") == "json" {
		object, err := providers.ProviderJSONObject(raw, "ScreenshotOne")
		if err != nil {
			return nil, providers.ProviderRedactError(err, secret)
		}
		cacheURL := providers.ProviderStringOrEmpty(object["cache_url"])
		if cacheURL == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "ScreenshotOne screenshot response did not include cache_url.")
		}
		return map[string]any{"cache_url": cacheURL}, nil
	}
	mimeType := http.DetectContentType(raw)
	filename := "screenshotone-" + kind + "." + screenshotoneExtension(mimeType)
	record, err := e.upload(ctx, token, filename, raw, mimeType)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	id := strconv.FormatInt(record.ID, 10)
	return map[string]any{
		"file": map[string]any{
			"name": record.Filename, "mimetype": mimeType, "fileId": id,
			"downloadUrl": "/v1/files/" + id, "sizeBytes": record.Size, "mimeType": mimeType,
		},
		"content_type": mimeType,
	}, nil
}

func (e *screenshotoneExecutor) request(ctx context.Context, method, path string, body any, secret string) ([]byte, int, error) {
	headers := map[string]string{"accept": "application/json"}
	var payload any
	if method == http.MethodPost {
		headers["content-type"] = "application/json"
		payload = body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: strings.TrimRight(e.baseURL, "/") + path, Headers: headers, Body: payload,
	})
	if err != nil {
		return nil, 0, providers.ProviderRedactError(err, secret)
	}
	return raw, status, nil
}

func screenshotoneBodyWithKey(input map[string]any, key string) map[string]any {
	body := make(map[string]any, len(input)+1)
	for name, value := range input {
		body[name] = value
	}
	body["access_key"] = key
	return body
}

func screenshotoneSourceCount(input map[string]any) int {
	count := 0
	for _, key := range []string{"url", "html", "markdown"} {
		if input[key] != nil {
			count++
		}
	}
	return count
}

func screenshotoneValidateBulk(input map[string]any) error {
	optimize, _, err := providers.OptionalBool(input, "optimize")
	if err != nil {
		return err
	}
	if optimize && input["execute"] != true {
		return contract.Errorf(contract.ErrInvalidInput, "optimize=true requires execute=true.")
	}
	requests, ok := input["requests"].([]any)
	if !ok || len(requests) == 0 || len(requests) > 20 {
		return contract.Errorf(contract.ErrInvalidInput, "requests must contain between 1 and 20 items.")
	}
	options, _, err := providers.ProviderObject(input, "options")
	if err != nil {
		return err
	}
	for index, item := range requests {
		request, ok := item.(map[string]any)
		if !ok {
			return contract.Errorf(contract.ErrInvalidInput, "requests.%d must be an object.", index)
		}
		count := 0
		for _, key := range []string{"url", "html", "markdown"} {
			if request[key] != nil || (options != nil && options[key] != nil) {
				count++
			}
		}
		if count != 1 {
			return contract.Errorf(contract.ErrInvalidInput, "each bulk request must resolve to exactly one of url, html, or markdown.")
		}
	}
	return nil
}

func screenshotoneExtension(mimeType string) string {
	switch strings.TrimSpace(strings.Split(mimeType, ";")[0]) {
	case "image/png":
		return "png"
	case "image/jpeg":
		return "jpg"
	case "image/webp":
		return "webp"
	case "application/pdf":
		return "pdf"
	case "text/html":
		return "html"
	case "video/mp4":
		return "mp4"
	case "video/quicktime":
		return "mov"
	case "video/x-msvideo":
		return "avi"
	case "video/webm":
		return "webm"
	case "image/gif":
		return "gif"
	default:
		return "bin"
	}
}

func screenshotoneUpstreamError(raw []byte, status int, secret string) error {
	message := ""
	var payload map[string]any
	if json.Unmarshal(raw, &payload) == nil {
		for _, key := range []string{"error_message", "message", "error"} {
			if text := providers.ProviderStringOrEmpty(payload[key]); text != "" {
				message = text
				break
			}
		}
	} else {
		message = strings.TrimSpace(string(raw))
	}
	if message == "" {
		message = "ScreenshotOne request failed"
	}
	return providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
}
