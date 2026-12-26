package ai

import (
	"context"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	magichourDefaultBaseURL = "https://api.magichour.ai"
	magichourMaxUploadBytes = 20 << 20
)

type magichourRoute struct {
	method      string
	path        string
	pathParams  []string
	queryParams []string
	body        bool
}

// magichourExecutor implements the Magic Hour media generation, project, and asset actions.
type magichourExecutor struct {
	client              *http.Client
	baseURL             string
	AllowPrivateNetwork bool
}

func NewMagichourExecutor() *magichourExecutor {
	return &magichourExecutor{client: http.DefaultClient, baseURL: magichourDefaultBaseURL}
}

func (e *magichourExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Magic Hour", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	if req.ActionID == "magichour.upload_asset" {
		return e.uploadAsset(ctx, req.Input, auth.HeaderValue, secret)
	}
	route, ok := magichourRouteFor(req.ActionID)
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	path, query, err := magichourBuildRequest(req.ActionID, route, req.Input)
	if err != nil {
		return nil, err
	}
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{auth.HeaderName: auth.HeaderValue}
	var body any
	if route.body {
		body = req.Input
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: route.method, URL: target, Body: body, Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status == http.StatusNoContent {
		return map[string]any{"deleted": true}, nil
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, magichourErrorMessage(raw, status)), secret)
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if _, ok := value.(map[string]any); !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Magic Hour returned a non-object JSON response.")
	}

	return value, nil
}

func (e *magichourExecutor) uploadAsset(ctx context.Context, input map[string]any, authorization, secret string) (any, error) {
	fileURL, err := providers.ProviderInputString(input, "fileUrl")
	if err != nil {
		return nil, err
	}
	assetType, err := providers.ProviderInputString(input, "type")
	if err != nil {
		return nil, err
	}
	switch assetType {
	case "image", "video", "audio":
	default:
		return nil, contract.Errorf(contract.ErrInvalidInput, "type must be image, video, or audio.")
	}
	extension, err := providers.ProviderInputString(input, "extension")
	if err != nil {
		return nil, err
	}
	if err := e.checkUploadTarget(fileURL); err != nil {
		return nil, err
	}
	rawFile, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet, URL: fileURL, MaxResponseBytes: magichourMaxUploadBytes,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, "Magic Hour source download failed."), secret)
	}
	headers := map[string]string{"authorization": authorization, "content-type": "application/json"}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodPost, URL: e.baseURL + "/v1/files/upload-urls", Headers: headers,
		Body: map[string]any{"items": []any{map[string]any{"type": assetType, "extension": extension}}},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, magichourErrorMessage(raw, status)), secret)
	}
	object, err := providers.ProviderJSONObject(raw, "Magic Hour")
	if err != nil {
		return nil, err
	}
	items, _ := object["items"].([]any)
	if len(items) == 0 {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Magic Hour upload response is missing items.")
	}
	item, ok := items[0].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Magic Hour upload response is invalid.")
	}
	uploadURL := providers.ProviderStringOrEmpty(item["upload_url"])
	filePath := providers.ProviderStringOrEmpty(item["file_path"])
	if uploadURL == "" || filePath == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Magic Hour upload response is missing upload_url or file_path.")
	}
	if err := e.checkUploadTarget(uploadURL); err != nil {
		return nil, err
	}
	contentType := mime.TypeByExtension("." + strings.TrimPrefix(extension, "."))
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	uploadRaw, uploadStatus, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodPut, URL: uploadURL, RawBody: string(rawFile),
		Headers: map[string]string{"content-type": contentType},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if uploadStatus < 200 || uploadStatus >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(uploadStatus, "Magic Hour asset upload failed."), secret)
	}
	_ = uploadRaw

	return map[string]any{"file_path": filePath}, nil
}

func (e *magichourExecutor) checkUploadTarget(target string) error {
	parsed, err := url.Parse(target)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return contract.Errorf(contract.ErrInvalidInput, "fileUrl and upload_url must be absolute http(s) URLs.")
	}
	if !e.AllowPrivateNetwork && !providers.AllowPrivateNetwork() {
		if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
			return contract.Errorf(contract.ErrInvalidInput, "fileUrl and upload_url must target a public host.")
		}
	}

	return nil
}

func magichourRouteFor(action string) (magichourRoute, bool) {
	mediaActions := []string{
		"create_ai_talking_photo", "create_ai_ugc_ad", "create_ai_video_editor", "create_ai_video_translator",
		"create_ai_video_upscaler", "create_animation", "create_audio_to_video", "create_auto_subtitle_generator",
		"create_character_replace", "create_face_swap", "create_image_to_video", "create_lip_sync",
		"create_text_to_video", "create_video_to_video", "create_ai_clothes_changer", "create_ai_face_editor",
		"create_ai_gif_generator", "create_ai_headshot_generator", "create_ai_image_editor", "create_ai_image_generator",
		"create_ai_image_upscaler", "create_ai_meme_generator", "create_ai_qr_code_generator", "create_body_swap",
		"create_face_swap_photo", "create_head_swap", "create_image_background_remover", "create_photo_colorizer",
		"create_ai_music_generator", "create_ai_voice_cloner", "create_ai_voice_generator",
	}
	routes := map[string]magichourRoute{
		"magichour.get_account":           {method: http.MethodGet, path: "/v1/account"},
		"magichour.list_saved_items":      {method: http.MethodGet, path: "/v1/saved-items", queryParams: []string{"type", "limit", "cursor"}},
		"magichour.create_face_detection": {method: http.MethodPost, path: "/v1/face-detection", body: true},
		"magichour.get_face_detection":    {method: http.MethodGet, path: "/v1/face-detection/{id}", pathParams: []string{"id"}},
	}
	for _, kind := range []string{"video", "image", "audio"} {
		routes["magichour.get_"+kind+"_projects"] = magichourRoute{method: http.MethodGet, path: "/v1/" + kind + "-projects/{id}", pathParams: []string{"id"}}
		routes["magichour.delete_"+kind+"_projects"] = magichourRoute{method: http.MethodDelete, path: "/v1/" + kind + "-projects/{id}", pathParams: []string{"id"}}
	}
	for _, name := range mediaActions {
		routes["magichour."+name] = magichourRoute{
			method: http.MethodPost,
			path:   "/v1/" + strings.ReplaceAll(strings.TrimPrefix(name, "create_"), "_", "-"),
			body:   true,
		}
	}
	route, ok := routes[action]

	return route, ok
}

func magichourBuildRequest(action string, route magichourRoute, input map[string]any) (string, url.Values, error) {
	path := route.path
	for _, key := range route.pathParams {
		value, err := providers.ProviderInputString(input, key)
		if err != nil {
			return "", nil, err
		}
		if value == "." || value == ".." || strings.Contains(value, "/") {
			return "", nil, contract.Errorf(contract.ErrInvalidInput, "%s must not be a dot or path segment.", key)
		}
		path = strings.Replace(path, "{"+key+"}", providers.JSEncode(value), 1)
	}
	query := url.Values{}
	for _, key := range route.queryParams {
		value, present := input[key]
		if !present || value == nil {
			continue
		}
		if number, ok := value.(float64); ok {
			query.Set(key, strconv.FormatFloat(number, 'f', -1, 64))
			continue
		}
		if number, ok := value.(int); ok {
			query.Set(key, strconv.Itoa(number))
			continue
		}
		if text := providers.ProviderStringOrEmpty(value); text != "" {
			query.Set(key, text)
		}
	}
	if route.body {
		if err := magichourValidateBody(action, input); err != nil {
			return "", nil, err
		}
	}

	return path, query, nil
}

func magichourRequiredFields(action string) []string {
	return map[string][]string{
		"magichour.create_ai_clothes_changer":       {"assets"},
		"magichour.create_ai_face_editor":           {"assets", "style"},
		"magichour.create_ai_gif_generator":         {"style"},
		"magichour.create_ai_headshot_generator":    {"assets"},
		"magichour.create_ai_image_editor":          {"style", "assets"},
		"magichour.create_ai_image_generator":       {"image_count", "style"},
		"magichour.create_ai_image_upscaler":        {"scale_factor", "assets"},
		"magichour.create_ai_meme_generator":        {"style"},
		"magichour.create_ai_music_generator":       {"duration", "style"},
		"magichour.create_ai_qr_code_generator":     {"content", "style"},
		"magichour.create_ai_talking_photo":         {"start_seconds", "end_seconds", "assets"},
		"magichour.create_ai_ugc_ad":                {"assets", "script", "end_seconds"},
		"magichour.create_ai_video_editor":          {"end_seconds", "style", "assets"},
		"magichour.create_ai_video_translator":      {"end_seconds", "target_language", "assets"},
		"magichour.create_ai_video_upscaler":        {"end_seconds", "resolution", "assets"},
		"magichour.create_ai_voice_cloner":          {"assets", "style"},
		"magichour.create_ai_voice_generator":       {"style"},
		"magichour.create_animation":                {"fps", "end_seconds", "height", "width", "style", "assets"},
		"magichour.create_audio_to_video":           {"end_seconds", "assets"},
		"magichour.create_auto_subtitle_generator":  {"start_seconds", "end_seconds", "assets", "style"},
		"magichour.create_body_swap":                {"resolution", "assets"},
		"magichour.create_character_replace":        {"end_seconds", "assets"},
		"magichour.create_face_detection":           {"assets"},
		"magichour.create_face_swap":                {"start_seconds", "end_seconds", "assets"},
		"magichour.create_face_swap_photo":          {"assets"},
		"magichour.create_head_swap":                {"assets"},
		"magichour.create_image_background_remover": {"assets"},
		"magichour.create_image_to_video":           {"end_seconds", "assets"},
		"magichour.create_lip_sync":                 {"start_seconds", "end_seconds", "assets"},
		"magichour.create_photo_colorizer":          {"assets"},
		"magichour.create_text_to_video":            {"end_seconds", "style"},
		"magichour.create_video_to_video":           {"start_seconds", "end_seconds", "style", "assets"},
	}[action]
}

func magichourValidateBody(action string, input map[string]any) error {
	for _, key := range magichourRequiredFields(action) {
		value, present := input[key]
		if !present || value == nil {
			return contract.Errorf(contract.ErrInvalidInput, "%s is required.", key)
		}
		switch typed := value.(type) {
		case string:
			if strings.TrimSpace(typed) == "" {
				return contract.Errorf(contract.ErrInvalidInput, "%s is required.", key)
			}
		case []any:
			if len(typed) == 0 {
				return contract.Errorf(contract.ErrInvalidInput, "%s must not be empty.", key)
			}
		}
	}

	return nil
}

func magichourErrorMessage(raw []byte, status int) string {
	object, err := providers.ProviderJSONObject(raw, "Magic Hour")
	if err != nil {
		return strings.TrimSpace(string(raw))
	}
	message := providers.ProviderStringOrEmpty(object["message"])
	if message == "" {
		message = http.StatusText(status)
	}
	if code := providers.ProviderStringOrEmpty(object["code"]); code != "" {
		return code + ": " + message
	}

	return message
}
