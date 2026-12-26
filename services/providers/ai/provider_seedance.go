package ai

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	seedanceAPIBaseURL   = "https://ark.cn-beijing.volces.com/api/v3"
	seedanceTasksPath    = "contents/generations/tasks"
	seedanceDefaultModel = "doubao-seedance-2-0-260128"
	seedanceFastModel    = "doubao-seedance-2-0-fast-260128"
)

type seedanceExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSeedanceExecutor() *seedanceExecutor {
	return &seedanceExecutor{client: http.DefaultClient, baseURL: seedanceAPIBaseURL}
}

func (e *seedanceExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	action := strings.TrimPrefix(req.ActionID, "seedance.")
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	apiKey, err := providers.ProviderAPIKey(req.Credentials, "Seedance", true)
	if err != nil {
		return nil, err
	}
	secret := apiKey

	method := http.MethodGet
	path := seedanceTasksPath
	query := url.Values{}
	var body any
	switch action {
	case "submit_video_generation":
		method = http.MethodPost
		submit, err := seedanceSubmitInput(input)
		if err != nil {
			return nil, err
		}
		body = seedanceSubmitBody(submit)
	case "get_video_generation":
		taskID, err := providers.ProviderInputString(input, "taskId")
		if err != nil {
			return nil, err
		}
		path += "/" + providers.JSEncode(taskID)
	case "list_video_generations":
		seedanceListQuery(query, input)
	case "delete_video_generation":
		method = http.MethodDelete
		taskID, err := providers.ProviderInputString(input, "taskId")
		if err != nil {
			return nil, err
		}
		path += "/" + providers.JSEncode(taskID)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(e.baseURL, "/") + "/" + strings.TrimLeft(path, "/")
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{
		"Authorization": "Bearer " + apiKey,
		"accept":        "application/json",
	}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Headers: headers,
		Body:    body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(seedanceStatusError(status, seedanceErrorMessage(payload)), secret)
	}
	if parseErr != nil {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Seedance returned invalid JSON."), secret)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "Seedance returned an invalid JSON response.")
	}

	switch action {
	case "submit_video_generation":
		id := providers.ProviderStringOrEmpty(record["id"])
		if id == "" {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "Seedance submit response is missing id.")
		}
		return map[string]any{"taskId": id}, nil
	case "get_video_generation":
		return seedanceNormalizeTask(record, "")
	case "list_video_generations":
		items, ok := record["items"].([]any)
		if !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "Seedance items response is invalid.")
		}
		total, valid := providers.ProviderInteger(record["total"])
		if !valid {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "Seedance total must be an integer.")
		}
		out := make([]any, 0, len(items))
		for _, item := range items {
			entry, ok := item.(map[string]any)
			if !ok {
				return nil, providers.ProviderStatusError(http.StatusBadGateway, "Seedance task item is invalid.")
			}
			normalized, err := seedanceNormalizeTask(entry, providers.ProviderStringOrEmpty(entry["id"]))
			if err != nil {
				return nil, err
			}
			out = append(out, normalized)
		}
		return map[string]any{"items": out, "total": total}, nil
	case "delete_video_generation":
		return map[string]any{"taskId": providers.ProviderStringOrEmpty(input["taskId"]), "accepted": true}, nil
	}

	return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
}

type seedanceMedia struct {
	URL  string
	Role string
}

type seedanceSubmit struct {
	Model                 string
	Prompt                string
	OmniReferenceTaskType string
	OutputFormat          string
	Images                []seedanceMedia
	Videos                []seedanceMedia
	Audios                []seedanceMedia
	ReturnLastFrame       bool
	ExecutionExpiresAfter int
	HasExecutionExpires   bool
	GenerateAudio         bool
	Tools                 []map[string]any
	SafetyIdentifier      string
	Resolution            string
	Ratio                 string
	Duration              int
	Seed                  int
	HasSeed               bool
	Watermark             bool
}

func seedanceSubmitInput(input map[string]any) (seedanceSubmit, error) {
	images, err := seedanceMediaList(input["images"], "images", []string{"first_frame", "last_frame", "reference_image"}, "first_frame")
	if err != nil {
		return seedanceSubmit{}, err
	}
	videos, err := seedanceMediaList(input["videos"], "videos", []string{"reference_video"}, "reference_video")
	if err != nil {
		return seedanceSubmit{}, err
	}
	audios, err := seedanceMediaList(input["audios"], "audios", []string{"reference_audio"}, "reference_audio")
	if err != nil {
		return seedanceSubmit{}, err
	}
	prompt := providers.ProviderOptionalString(input, "prompt")
	if prompt == "" && len(images) == 0 && len(videos) == 0 && len(audios) == 0 {
		return seedanceSubmit{}, contract.Errorf(contract.ErrInvalidInput, "prompt or media input is required.")
	}
	if len(audios) > 0 && len(images) == 0 && len(videos) == 0 {
		return seedanceSubmit{}, contract.Errorf(contract.ErrInvalidInput, "audios require at least one image or video.")
	}
	if err := seedanceValidateImageModes(images, videos, audios); err != nil {
		return seedanceSubmit{}, err
	}
	model := providers.ProviderOptionalString(input, "model")
	if model == "" {
		model = seedanceDefaultModel
	}
	resolution, err := seedanceEnum(input["resolution"], "resolution", []string{"480p", "720p", "1080p"}, "720p")
	if err != nil {
		return seedanceSubmit{}, err
	}
	if model == seedanceFastModel && resolution == "1080p" {
		return seedanceSubmit{}, contract.Errorf(contract.ErrInvalidInput, "Seedance 2.0 fast does not support 1080p resolution.")
	}
	omni, err := seedanceEnum(input["omniReferenceTaskType"], "omniReferenceTaskType", []string{"auto", "reference", "edit", "extend"}, "")
	if err != nil {
		return seedanceSubmit{}, err
	}
	format, err := seedanceEnum(input["outputFormat"], "outputFormat", []string{"mp4", "mov"}, "")
	if err != nil {
		return seedanceSubmit{}, err
	}
	ratio, err := seedanceEnum(input["ratio"], "ratio", []string{"16:9", "4:3", "1:1", "3:4", "9:16", "21:9", "adaptive"}, "adaptive")
	if err != nil {
		return seedanceSubmit{}, err
	}
	var tools []map[string]any
	if value, ok := input["tools"]; ok && value != nil {
		items, ok := value.([]any)
		if !ok {
			return seedanceSubmit{}, contract.Errorf(contract.ErrInvalidInput, "tools must be an array.")
		}
		for _, item := range items {
			entry, ok := item.(map[string]any)
			if !ok || entry["type"] != "web_search" {
				return seedanceSubmit{}, contract.Errorf(contract.ErrInvalidInput, "tools.type must be web_search.")
			}
			tools = append(tools, map[string]any{"type": "web_search"})
		}
	}
	duration := 5
	if value, ok := input["duration"]; ok && value != nil {
		number, valid := providers.ProviderInteger(value)
		if !valid {
			return seedanceSubmit{}, contract.Errorf(contract.ErrInvalidInput, "duration must be an integer.")
		}
		duration = number
	}
	expires, hasExpires := 0, false
	if value, ok := input["executionExpiresAfter"]; ok && value != nil {
		number, valid := providers.ProviderInteger(value)
		if !valid {
			return seedanceSubmit{}, contract.Errorf(contract.ErrInvalidInput, "executionExpiresAfter must be an integer.")
		}
		expires, hasExpires = number, true
	}
	seedValue, hasSeed := 0, false
	if value, ok := input["seed"]; ok && value != nil {
		number, valid := providers.ProviderInteger(value)
		if !valid {
			return seedanceSubmit{}, contract.Errorf(contract.ErrInvalidInput, "seed must be an integer.")
		}
		seedValue, hasSeed = number, true
	}
	generateAudio, _, err := providers.ProviderOptionalBool(input, "generateAudio")
	if err != nil {
		return seedanceSubmit{}, err
	}
	returnLastFrame, _, err := providers.ProviderOptionalBool(input, "returnLastFrame")
	if err != nil {
		return seedanceSubmit{}, err
	}
	watermark, _, err := providers.ProviderOptionalBool(input, "watermark")
	if err != nil {
		return seedanceSubmit{}, err
	}
	return seedanceSubmit{
		Model:                 model,
		Prompt:                prompt,
		OmniReferenceTaskType: omni,
		OutputFormat:          format,
		Images:                images,
		Videos:                videos,
		Audios:                audios,
		ReturnLastFrame:       returnLastFrame,
		ExecutionExpiresAfter: expires,
		HasExecutionExpires:   hasExpires,
		GenerateAudio:         generateAudio,
		Tools:                 tools,
		SafetyIdentifier:      providers.ProviderOptionalString(input, "safetyIdentifier"),
		Resolution:            resolution,
		Ratio:                 ratio,
		Duration:              duration,
		Seed:                  seedValue,
		HasSeed:               hasSeed,
		Watermark:             watermark,
	}, nil
}

func seedanceSubmitBody(s seedanceSubmit) map[string]any {
	content := make([]any, 0, 1+len(s.Images)+len(s.Videos)+len(s.Audios))
	if s.Prompt != "" {
		content = append(content, map[string]any{"type": "text", "text": s.Prompt})
	}
	for _, item := range s.Images {
		content = append(content, map[string]any{"type": "image_url", "image_url": map[string]any{"url": item.URL}, "role": item.Role})
	}
	for _, item := range s.Videos {
		content = append(content, map[string]any{"type": "video_url", "video_url": map[string]any{"url": item.URL}, "role": item.Role})
	}
	for _, item := range s.Audios {
		content = append(content, map[string]any{"type": "audio_url", "audio_url": map[string]any{"url": item.URL}, "role": item.Role})
	}
	body := map[string]any{
		"model":             s.Model,
		"content":           content,
		"return_last_frame": s.ReturnLastFrame,
		"generate_audio":    s.GenerateAudio,
		"resolution":        s.Resolution,
		"ratio":             s.Ratio,
		"duration":          s.Duration,
		"watermark":         s.Watermark,
	}
	if s.OmniReferenceTaskType != "" {
		body["omni_reference_task_type"] = s.OmniReferenceTaskType
	}
	if s.OutputFormat != "" {
		body["output_format"] = s.OutputFormat
	}
	if s.HasExecutionExpires {
		body["execution_expires_after"] = s.ExecutionExpiresAfter
	}
	if len(s.Tools) > 0 {
		body["tools"] = s.Tools
	}
	if s.SafetyIdentifier != "" {
		body["safety_identifier"] = s.SafetyIdentifier
	}
	if s.HasSeed {
		body["seed"] = s.Seed
	}
	return body
}

func seedanceMediaList(value any, field string, roles []string, fallback string) ([]seedanceMedia, error) {
	if value == nil {
		return nil, nil
	}
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an array.", field)
	}
	out := make([]seedanceMedia, 0, len(items))
	for i, item := range items {
		entry, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s[%d] must be an object.", field, i)
		}
		urlValue, err := providers.ProviderInputString(entry, "url")
		if err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s[%d].url is required.", field, i)
		}
		role := fallback
		if raw, ok := entry["role"]; ok && raw != nil {
			text := providers.ProviderStringOrEmpty(raw)
			allowed := false
			for _, candidate := range roles {
				if text == candidate {
					allowed = true
					break
				}
			}
			if !allowed {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s.role is invalid.", field)
			}
			role = text
		}
		out = append(out, seedanceMedia{URL: urlValue, Role: role})
	}
	return out, nil
}

func seedanceValidateImageModes(images, videos, audios []seedanceMedia) error {
	first, last, reference := 0, 0, 0
	for _, img := range images {
		switch img.Role {
		case "first_frame":
			first++
		case "last_frame":
			last++
		case "reference_image":
			reference++
		}
	}
	frameMode := first > 0 || last > 0
	referenceMode := reference > 0 || len(videos) > 0 || len(audios) > 0
	if frameMode && referenceMode {
		return contract.Errorf(contract.ErrInvalidInput, "frame images cannot be mixed with reference images, videos, or audios.")
	}
	if frameMode && len(images) > 2 {
		return contract.Errorf(contract.ErrInvalidInput, "frame mode supports at most two images.")
	}
	if last > 0 && (len(images) != 2 || first != 1 || last != 1) {
		return contract.Errorf(contract.ErrInvalidInput, "last frame mode requires one first_frame image and one last_frame image.")
	}
	if !referenceMode && len(images) > 1 && last == 0 {
		return contract.Errorf(contract.ErrInvalidInput, "multiple frame images require first_frame and last_frame roles.")
	}
	return nil
}

func seedanceEnum(value any, field string, allowed []string, fallback string) (string, error) {
	if value == nil {
		return fallback, nil
	}
	text, ok := value.(string)
	if !ok {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s is invalid.", field)
	}
	for _, candidate := range allowed {
		if text == candidate {
			return text, nil
		}
	}
	return "", contract.Errorf(contract.ErrInvalidInput, "%s is invalid.", field)
}

func seedanceListQuery(query url.Values, input map[string]any) {
	for _, spec := range []struct{ input, query string }{
		{"pageNumber", "page_num"},
		{"pageSize", "page_size"},
		{"status", "filter.status"},
		{"model", "filter.model"},
		{"serviceTier", "filter.service_tier"},
	} {
		if value, ok := input[spec.input]; ok && value != nil {
			query.Set(spec.query, providers.ProviderStringValue(value))
		}
	}
	if ids, ok := input["taskIds"].([]any); ok {
		for _, id := range ids {
			if text := providers.ProviderStringValue(id); text != "" {
				query.Add("filter.task_ids", text)
			}
		}
	}
}

func seedanceNormalizeTask(record map[string]any, fallbackID string) (any, error) {
	taskID := providers.ProviderOptionalString(record, "id")
	if taskID == "" {
		taskID = fallbackID
	}
	status, err := providers.ProviderInputString(record, "status")
	if err != nil {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "Seedance status is required.")
	}
	out := map[string]any{"taskId": taskID}
	if model := providers.ProviderOptionalString(record, "model"); model != "" {
		out["model"] = model
	}
	if created, ok := providers.ProviderInteger(record["created_at"]); ok {
		out["createdAt"] = created
	}
	if updated, ok := providers.ProviderInteger(record["updated_at"]); ok {
		out["updatedAt"] = updated
	}
	switch status {
	case "created", "queued", "running":
		out["state"] = "processing"
		if progress, ok := record["progress"].(float64); ok {
			out["progress"] = progress
		}
	case "succeeded":
		content, ok := record["content"].(map[string]any)
		if !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "Seedance content response is invalid.")
		}
		videoURL, err := providers.ProviderInputString(content, "video_url")
		if err != nil {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "Seedance content.video_url is required.")
		}
		out["state"] = "succeeded"
		out["videoUrl"] = videoURL
		if value := providers.ProviderOptionalString(content, "last_frame_url"); value != "" {
			out["lastFrameUrl"] = value
		}
		for _, spec := range []struct{ src, dst string }{
			{"seed", "seed"}, {"resolution", "resolution"}, {"ratio", "ratio"},
			{"duration", "duration"}, {"frames", "frames"}, {"framespersecond", "framesPerSecond"},
			{"generate_audio", "generateAudio"}, {"safety_identifier", "safetyIdentifier"},
			{"service_tier", "serviceTier"}, {"execution_expires_after", "executionExpiresAfter"},
		} {
			if value, ok := record[spec.src]; ok && value != nil {
				out[spec.dst] = value
			}
		}
		if tools, ok := record["tools"].([]any); ok {
			normalized := make([]any, 0, len(tools))
			for _, item := range tools {
				if entry, ok := item.(map[string]any); ok {
					normalized = append(normalized, map[string]any{"type": providers.ProviderStringOrEmpty(entry["type"])})
				}
			}
			out["tools"] = normalized
		}
		if usage, ok := record["usage"].(map[string]any); ok {
			entry := map[string]any{}
			if value, ok := providers.ProviderInteger(usage["completion_tokens"]); ok {
				entry["completionTokens"] = value
			}
			if value, ok := providers.ProviderInteger(usage["total_tokens"]); ok {
				entry["totalTokens"] = value
			}
			if toolUsage, ok := usage["tool_usage"].(map[string]any); ok {
				entry["toolUsage"] = map[string]any{"webSearch": toolUsage["web_search"]}
			}
			out["usage"] = entry
		}
	case "failed", "cancelled", "expired":
		out["state"] = status
		if failure, ok := record["error"].(map[string]any); ok {
			out["error"] = map[string]any{"code": failure["code"], "message": failure["message"]}
		}
	default:
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "Seedance returned an unknown task status: "+status)
	}
	return out, nil
}

func seedanceErrorMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	if text := providers.ProviderStringOrEmpty(record["message"]); text != "" {
		return text
	}
	if text := providers.ProviderStringOrEmpty(record["error"]); text != "" {
		return text
	}
	if nested, ok := record["error"].(map[string]any); ok {
		return providers.ProviderStringOrEmpty(nested["message"])
	}
	return ""
}

func seedanceStatusError(status int, message string) error {
	if message == "" {
		message = "Seedance request failed."
	}
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusUnprocessableEntity {
		code := "invalid_input"
		httpStatus := http.StatusBadRequest
		if status == http.StatusNotFound {
			code = "not_found"
			httpStatus = http.StatusNotFound
		}
		return &contract.RuntimeError{Code: code, Status: httpStatus, Message: message}
	}
	return providers.ProviderStatusError(status, message)
}
