package services

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

const (
	klingAPIBaseURL     = "https://api-beijing.klingai.com"
	klingDefaultModel   = "kling-3.0"
	klingPromptMaxChars = 2500
)

var (
	klingModels      = []string{"kling-3.0-turbo", "kling-3.0", "kling-3.0-omni"}
	klingResolutions = []string{"720p", "1080p", "4k"}
	klingAspectRatio = []string{"16:9", "9:16", "1:1"}
	klingAudioModes  = []string{"off", "native", "original"}
	klingMediaRoles  = []string{"first_frame", "last_frame", "reference_image", "reference_video", "source_video"}
)

type klingMedia struct {
	Role        string
	URL         string
	ReferenceID string
}

type klingShot struct {
	Prompt   string
	Duration int
}

type klingMultiShot struct {
	Mode  string
	Shots []klingShot
}

type klingSubmitInput struct {
	Model       string
	Prompt      string
	Media       []klingMedia
	Resolution  string
	AspectRatio string
	Duration    int
	AudioMode   string
	MultiShot   *klingMultiShot
	Watermark   bool
}

// klingExecutor implements the Kling AI video generation actions.
type klingExecutor struct {
	client  *http.Client
	baseURL string
}

func newKlingExecutor() *klingExecutor {
	return &klingExecutor{client: http.DefaultClient, baseURL: klingAPIBaseURL}
}

func (e *klingExecutor) Execute(ctx context.Context, req ExecuteRequest) (any, error) {
	auth, err := resolveAPIKey(req.Credentials, "Kling AI", apiKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "kling.submit_video_generation":
		return e.submit(ctx, req.Input, auth)
	case "kling.get_video_generation":
		return e.get(ctx, req.Input, auth)
	default:
		return nil, runtimeErr(ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *klingExecutor) submit(ctx context.Context, raw map[string]any, auth apiKeyAuth) (any, error) {
	input, err := klingReadSubmitInput(raw)
	if err != nil {
		return nil, err
	}

	query := url.Values{}
	payload, err := e.request(ctx, auth, http.MethodPost, klingSubmitPath(input), query, klingSubmitBody(input), "submit")
	if err != nil {
		return nil, err
	}
	data, err := klingObject(payload["data"], "data")
	if err != nil {
		return nil, err
	}
	taskID, err := klingString(data["id"], "data.id")
	if err != nil {
		return nil, err
	}

	return map[string]any{"taskId": taskID}, nil
}

func (e *klingExecutor) get(ctx context.Context, raw map[string]any, auth apiKeyAuth) (any, error) {
	taskID, err := providerInputString(raw, "taskId")
	if err != nil {
		return nil, err
	}

	query := url.Values{"task_ids": {taskID}}
	payload, err := e.request(ctx, auth, http.MethodGet, "/tasks", query, nil, "get")
	if err != nil {
		return nil, err
	}

	return klingNormalizeTask(payload, taskID)
}

func (e *klingExecutor) request(
	ctx context.Context,
	auth apiKeyAuth,
	method string,
	path string,
	query url.Values,
	body map[string]any,
	phase string,
) (map[string]any, error) {
	requestURL := e.baseURL + path
	if encoded := query.Encode(); encoded != "" {
		requestURL += "?" + encoded
	}

	call := providerCall{
		Method:  method,
		URL:     requestURL,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	}
	if body != nil {
		call.Body = body
	}

	raw, status, err := doProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, err
	}

	payload, err := providerJSONValue(raw)
	if err != nil {
		return nil, runtimeErr(ErrProviderRequest, "Kling AI returned an invalid JSON response.")
	}
	if payload == nil {
		payload = map[string]any{}
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, runtimeErr(ErrProviderRequest, "Kling AI response must be an object.")
	}

	businessCode, hasBusinessCode := klingBusinessCode(record["code"])
	if status < 200 || status >= 300 || (hasBusinessCode && businessCode != 0) {
		return nil, klingError(status, businessCode, hasBusinessCode, phase)
	}
	if !hasBusinessCode {
		return nil, runtimeErr(ErrProviderRequest, "Kling AI response must include a valid business code.")
	}

	return record, nil
}

func klingError(httpStatus, businessCode int, hasBusinessCode bool, phase string) error {
	if hasBusinessCode && businessCode >= 1000 && businessCode <= 1004 {
		message := "Kling AI credential is invalid or expired."
		if phase == "validate" {
			return runtimeErr(ErrInvalidInput, "Kling AI API key is invalid or expired.")
		}

		return providerStatusError(http.StatusForbidden, message)
	}
	if hasBusinessCode && (businessCode == 1200 || businessCode == 1201 || businessCode == 1300 || businessCode == 1301) {
		return runtimeErr(ErrInvalidInput, "Kling AI rejected the request with code %d.", businessCode)
	}
	if hasBusinessCode && businessCode == 1203 && phase == "get" {
		return &RuntimeError{Code: "invalid_input", Status: http.StatusNotFound, Message: "Kling AI task was not found."}
	}
	if (hasBusinessCode && (businessCode == 1302 || businessCode == 1303)) || (!hasBusinessCode && httpStatus == http.StatusTooManyRequests) {
		return &RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: "Kling AI rate limit exceeded."}
	}
	if !hasBusinessCode && (httpStatus == http.StatusBadRequest || httpStatus == http.StatusNotFound || httpStatus == http.StatusUnprocessableEntity) {
		if httpStatus == http.StatusNotFound {
			return &RuntimeError{Code: "invalid_input", Status: http.StatusNotFound, Message: "Kling AI rejected the request with HTTP 404."}
		}

		return runtimeErr(ErrInvalidInput, "Kling AI rejected the request with HTTP %d.", httpStatus)
	}
	if hasBusinessCode {
		return providerStatusError(http.StatusBadGateway, "Kling AI request failed with code "+strconv.Itoa(businessCode)+".")
	}

	return providerStatusError(httpStatus, "Kling AI request failed.")
}

func klingBusinessCode(value any) (int, bool) {
	switch typed := value.(type) {
	case float64:
		if typed == float64(int(typed)) {
			return int(typed), true
		}
	case int:
		return typed, true
	case string:
		number, err := strconv.Atoi(strings.TrimSpace(typed))
		if err == nil {
			return number, true
		}
	}

	return 0, false
}

func klingReadSubmitInput(raw map[string]any) (klingSubmitInput, error) {
	model := providerOptionalString(raw, "model")
	if model == "" {
		model = klingDefaultModel
	}
	if !klingContains(klingModels, model) {
		return klingSubmitInput{}, runtimeErr(ErrInvalidInput, "model must be one of: %s.", strings.Join(klingModels, ", "))
	}

	media, err := klingReadMedia(raw["media"])
	if err != nil {
		return klingSubmitInput{}, err
	}
	resolution := providerOptionalString(raw, "resolution")
	if resolution == "" {
		resolution = "720p"
	}
	if !klingContains(klingResolutions, resolution) {
		return klingSubmitInput{}, runtimeErr(ErrInvalidInput, "resolution must be one of: %s.", strings.Join(klingResolutions, ", "))
	}
	aspectRatio := providerOptionalString(raw, "aspectRatio")
	if aspectRatio == "" {
		aspectRatio = "16:9"
	}
	if !klingContains(klingAspectRatio, aspectRatio) {
		return klingSubmitInput{}, runtimeErr(ErrInvalidInput, "aspectRatio must be one of: %s.", strings.Join(klingAspectRatio, ", "))
	}
	duration, ok, err := providerOptionalInt(raw, "duration")
	if err != nil {
		return klingSubmitInput{}, err
	}
	if !ok {
		duration = 5
	}
	if duration < 3 || duration > 15 {
		return klingSubmitInput{}, runtimeErr(ErrInvalidInput, "duration must be an integer from 3 through 15.")
	}
	if model == "kling-3.0-turbo" && resolution == "4k" {
		return klingSubmitInput{}, runtimeErr(ErrInvalidInput, "kling-3.0-turbo does not support 4k resolution.")
	}

	multiShot, err := klingReadMultiShot(raw["multiShot"])
	if err != nil {
		return klingSubmitInput{}, err
	}
	audioMode, err := klingReadAudioMode(raw["audioMode"], model)
	if err != nil {
		return klingSubmitInput{}, err
	}
	watermark := false
	if value, exists := raw["watermark"]; exists {
		boolean, ok := value.(bool)
		if !ok {
			return klingSubmitInput{}, runtimeErr(ErrInvalidInput, "watermark must be a boolean.")
		}
		watermark = boolean
	}

	input := klingSubmitInput{
		Model:       model,
		Prompt:      providerOptionalString(raw, "prompt"),
		Media:       media,
		Resolution:  resolution,
		AspectRatio: aspectRatio,
		Duration:    duration,
		AudioMode:   audioMode,
		MultiShot:   multiShot,
		Watermark:   watermark,
	}
	if err := klingValidatePromptAndMultiShot(input.Prompt, input.MultiShot, input.Duration); err != nil {
		return klingSubmitInput{}, err
	}
	if err := klingValidateMediaCombination(input); err != nil {
		return klingSubmitInput{}, err
	}

	return input, nil
}

func klingReadMedia(value any) ([]klingMedia, error) {
	if value == nil {
		return nil, nil
	}
	items, ok := value.([]any)
	if !ok {
		return nil, runtimeErr(ErrInvalidInput, "media must be an array of objects.")
	}
	media := make([]klingMedia, 0, len(items))
	referenceIDs := map[string]bool{}
	for _, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			return nil, runtimeErr(ErrInvalidInput, "media must be an array of objects.")
		}
		role, err := providerInputString(record, "role")
		if err != nil {
			return nil, err
		}
		if !klingContains(klingMediaRoles, role) {
			return nil, runtimeErr(ErrInvalidInput, "media.role must be one of: %s.", strings.Join(klingMediaRoles, ", "))
		}
		mediaURL, err := providerInputString(record, "url")
		if err != nil {
			return nil, err
		}
		parsed, err := url.Parse(mediaURL)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
			return nil, runtimeErr(ErrInvalidInput, "media.url must be a public HTTP or HTTPS URL.")
		}
		referenceID := providerOptionalString(record, "referenceId")
		if referenceID != "" && referenceIDs[referenceID] {
			return nil, runtimeErr(ErrInvalidInput, "media.referenceId must be unique: %s.", referenceID)
		}
		if referenceID != "" {
			referenceIDs[referenceID] = true
		}
		media = append(media, klingMedia{Role: role, URL: mediaURL, ReferenceID: referenceID})
	}

	return media, nil
}

func klingReadMultiShot(value any) (*klingMultiShot, error) {
	if value == nil {
		return nil, nil
	}
	record, ok := value.(map[string]any)
	if !ok {
		return nil, runtimeErr(ErrInvalidInput, "multiShot must be an object.")
	}
	mode, err := providerInputString(record, "mode")
	if err != nil {
		return nil, err
	}
	if mode != "intelligent" && mode != "custom" {
		return nil, runtimeErr(ErrInvalidInput, "multiShot.mode must be one of: intelligent, custom.")
	}

	multiShot := &klingMultiShot{Mode: mode}
	if shotsValue, exists := record["shots"]; exists {
		shots, ok := shotsValue.([]any)
		if !ok {
			return nil, runtimeErr(ErrInvalidInput, "multiShot.shots must be an array of objects.")
		}
		for _, item := range shots {
			shot, ok := item.(map[string]any)
			if !ok {
				return nil, runtimeErr(ErrInvalidInput, "multiShot.shots must be an array of objects.")
			}
			prompt, err := providerInputString(shot, "prompt")
			if err != nil {
				return nil, err
			}
			duration, ok, err := providerOptionalInt(shot, "duration")
			if err != nil {
				return nil, err
			}
			if !ok {
				return nil, runtimeErr(ErrInvalidInput, "multiShot.shots.duration must be an integer.")
			}
			multiShot.Shots = append(multiShot.Shots, klingShot{Prompt: prompt, Duration: duration})
		}
	}

	return multiShot, nil
}

func klingValidatePromptAndMultiShot(prompt string, multiShot *klingMultiShot, duration int) error {
	if multiShot == nil {
		if prompt == "" {
			return runtimeErr(ErrInvalidInput, "prompt is required when multiShot is omitted.")
		}

		return nil
	}
	if multiShot.Mode == "intelligent" {
		if prompt == "" {
			return runtimeErr(ErrInvalidInput, "prompt is required for intelligent multiShot mode.")
		}
		if multiShot.Shots != nil {
			return runtimeErr(ErrInvalidInput, "multiShot.shots is only supported in custom mode.")
		}

		return nil
	}
	if prompt != "" {
		return runtimeErr(ErrInvalidInput, "prompt must be omitted in custom multiShot mode.")
	}
	if len(multiShot.Shots) < 1 || len(multiShot.Shots) > 6 {
		return runtimeErr(ErrInvalidInput, "custom multiShot mode requires from 1 through 6 shots.")
	}
	total := 0
	for _, shot := range multiShot.Shots {
		if shot.Duration < 1 || shot.Duration > duration {
			return runtimeErr(ErrInvalidInput, "multiShot.shots.duration must be from 1 through the total duration.")
		}
		total += shot.Duration
	}
	if total != duration {
		return runtimeErr(ErrInvalidInput, "custom shot durations must add up to duration.")
	}
	if len([]rune(klingSerializeCustomShots(multiShot.Shots))) > klingPromptMaxChars {
		return runtimeErr(ErrInvalidInput, "serialized custom shot prompt must not exceed %d characters.", klingPromptMaxChars)
	}

	return nil
}

func klingValidateMediaCombination(input klingSubmitInput) error {
	media := input.Media
	if len(media) > 9 {
		return runtimeErr(ErrInvalidInput, "media supports at most 9 items.")
	}
	firstFrames := klingByRole(media, "first_frame")
	lastFrames := klingByRole(media, "last_frame")
	referenceImages := klingByRole(media, "reference_image")
	referenceVideos := klingByRole(media, "reference_video")
	sourceVideos := klingByRole(media, "source_video")
	if len(firstFrames) > 1 || len(lastFrames) > 1 {
		return runtimeErr(ErrInvalidInput, "media supports at most one first_frame and one last_frame.")
	}
	if len(lastFrames) > 0 && len(firstFrames) != 1 {
		return runtimeErr(ErrInvalidInput, "last_frame requires exactly one first_frame.")
	}
	if len(referenceVideos)+len(sourceVideos) > 1 {
		return runtimeErr(ErrInvalidInput, "media supports at most one reference_video or source_video.")
	}

	switch input.Model {
	case "kling-3.0-turbo":
		for _, item := range media {
			if item.Role != "first_frame" || len(firstFrames) > 1 {
				return runtimeErr(ErrInvalidInput, "kling-3.0-turbo only supports text or one first_frame.")
			}
		}
	case "kling-3.0":
		if len(referenceImages) > 0 || len(referenceVideos) > 0 || len(sourceVideos) > 0 {
			return runtimeErr(ErrInvalidInput, "kling-3.0 only supports text, first_frame, or first_frame with last_frame.")
		}
	default:
		if len(sourceVideos) > 0 && (len(firstFrames) > 0 || len(lastFrames) > 0 || len(referenceVideos) > 0) {
			return runtimeErr(ErrInvalidInput, "source_video cannot be combined with frame images or reference_video.")
		}
		if len(referenceVideos) > 0 && len(lastFrames) > 0 {
			return runtimeErr(ErrInvalidInput, "reference_video cannot be combined with last_frame.")
		}
		if len(referenceVideos) > 0 && len(firstFrames) > 0 && len(referenceImages) > 0 {
			return runtimeErr(ErrInvalidInput, "reference_video cannot combine first_frame with reference_image.")
		}
		if len(sourceVideos) > 0 && input.MultiShot != nil {
			return runtimeErr(ErrInvalidInput, "source_video does not support multiShot.")
		}
		if len(referenceVideos) > 0 && input.MultiShot != nil && input.MultiShot.Mode == "custom" {
			return runtimeErr(ErrInvalidInput, "reference_video does not support custom multiShot mode.")
		}
		if len(referenceVideos) > 0 && input.Duration > 10 {
			return runtimeErr(ErrInvalidInput, "reference_video duration must be from 3 through 10 seconds.")
		}
		maximumReferenceImages := 7
		if len(referenceVideos) > 0 {
			maximumReferenceImages = 4
		}
		if len(referenceImages) > maximumReferenceImages {
			return runtimeErr(ErrInvalidInput, "this media mode supports at most %d reference_image items.", maximumReferenceImages)
		}
	}

	hasVideoInput := len(referenceVideos) > 0 || len(sourceVideos) > 0
	if hasVideoInput && input.AudioMode == "native" {
		return runtimeErr(ErrInvalidInput, "reference_video and source_video do not support native audio.")
	}
	if input.AudioMode == "original" && (input.Model != "kling-3.0-omni" || !hasVideoInput) {
		return runtimeErr(ErrInvalidInput, "original audio requires kling-3.0-omni with reference_video or source_video.")
	}

	return nil
}

func klingReadAudioMode(value any, model string) (string, error) {
	mode := ""
	if text, ok := value.(string); ok {
		mode = text
	}
	if mode == "" {
		if model == "kling-3.0-turbo" {
			mode = "native"
		} else {
			mode = "off"
		}
	}
	if !klingContains(klingAudioModes, mode) {
		return "", runtimeErr(ErrInvalidInput, "audioMode must be one of: %s.", strings.Join(klingAudioModes, ", "))
	}
	if model == "kling-3.0-turbo" && mode != "native" {
		return "", runtimeErr(ErrInvalidInput, "kling-3.0-turbo only supports native audio.")
	}

	return mode, nil
}

func klingSubmitPath(input klingSubmitInput) string {
	if input.Model == "kling-3.0-omni" {
		return "/omni-video/kling-3.0-omni"
	}
	if len(input.Media) == 0 {
		return "/text-to-video/" + input.Model
	}

	return "/image-to-video/" + input.Model
}

func klingSubmitBody(input klingSubmitInput) map[string]any {
	prompt := input.Prompt
	if input.MultiShot != nil && input.MultiShot.Mode == "custom" {
		prompt = klingSerializeCustomShots(input.MultiShot.Shots)
	}
	hasFirstFrame := len(klingByRole(input.Media, "first_frame")) > 0
	hasSourceVideo := len(klingByRole(input.Media, "source_video")) > 0

	settings := map[string]any{
		"resolution": input.Resolution,
		"audio":      input.AudioMode,
		"multi_shot": input.MultiShot != nil,
	}
	if !hasFirstFrame && !hasSourceVideo {
		settings["aspect_ratio"] = input.AspectRatio
	}
	if !hasSourceVideo {
		settings["duration"] = input.Duration
	}
	options := map[string]any{"watermark_info": map[string]any{"enabled": input.Watermark}}

	if len(input.Media) == 0 && input.Model != "kling-3.0-omni" {
		return map[string]any{"prompt": prompt, "settings": settings, "options": options}
	}

	contents := []any{map[string]any{"type": "prompt", "text": prompt}}
	for _, item := range input.Media {
		content := map[string]any{"type": klingMediaType(item.Role), "url": item.URL}
		if item.ReferenceID != "" {
			content["id"] = item.ReferenceID
		}
		contents = append(contents, content)
	}

	return map[string]any{"contents": contents, "settings": settings, "options": options}
}

func klingNormalizeTask(payload map[string]any, fallbackTaskID string) (map[string]any, error) {
	tasksValue, ok := payload["data"].([]any)
	if !ok {
		return nil, runtimeErr(ErrProviderRequest, "Kling AI data must be an array of objects.")
	}
	var task map[string]any
	for _, item := range tasksValue {
		record, ok := item.(map[string]any)
		if !ok {
			return nil, runtimeErr(ErrProviderRequest, "Kling AI data must be an array of objects.")
		}
		if id, _ := record["id"].(string); id == fallbackTaskID {
			task = record
			break
		}
	}
	if task == nil {
		return nil, &RuntimeError{Code: "invalid_input", Status: http.StatusNotFound, Message: "Kling AI task was not found."}
	}

	taskID := fallbackTaskID
	if id, ok := task["id"].(string); ok && id != "" {
		taskID = id
	}
	status, err := klingString(task["status"], "data.status")
	if err != nil {
		return nil, err
	}

	out := map[string]any{"taskId": taskID}
	if value, ok := klingOptionalNumber(task["create_time"]); ok {
		out["createdAt"] = value
	}
	if value, ok := klingOptionalNumber(task["update_time"]); ok {
		out["updatedAt"] = value
	}

	switch status {
	case "submitted", "processing":
		out["state"] = "processing"

		return out, nil
	case "failed":
		out["state"] = "failed"
		detail := map[string]any{}
		if code, ok := task["code"].(string); ok && code != "" {
			detail["code"] = code
		}
		if message, ok := task["message"].(string); ok && message != "" {
			detail["message"] = message
		}
		if len(detail) > 0 {
			out["error"] = detail
		}

		return out, nil
	case "succeeded":
	default:
		return nil, runtimeErr(ErrProviderRequest, "Kling AI returned an unknown task status: %s.", status)
	}

	outputs, ok := task["outputs"].([]any)
	if !ok {
		return nil, runtimeErr(ErrProviderRequest, "Kling AI data.outputs must be an array of objects.")
	}
	var video map[string]any
	for _, item := range outputs {
		record, ok := item.(map[string]any)
		if !ok {
			return nil, runtimeErr(ErrProviderRequest, "Kling AI data.outputs must be an array of objects.")
		}
		if record["type"] == "video" {
			video = record
			break
		}
	}
	if video == nil {
		return nil, runtimeErr(ErrProviderRequest, "Kling AI returned no video output.")
	}
	videoURL, err := klingString(video["url"], "data.outputs.url")
	if err != nil {
		return nil, err
	}

	out["state"] = "succeeded"
	out["videoUrl"] = videoURL
	if watermarkURL, ok := video["watermark_url"].(string); ok && watermarkURL != "" {
		out["watermarkVideoUrl"] = watermarkURL
	}
	if duration, ok := klingOptionalNumber(video["duration"]); ok {
		out["duration"] = duration
	}

	return out, nil
}

func klingSerializeCustomShots(shots []klingShot) string {
	parts := make([]string, len(shots))
	for index, shot := range shots {
		parts[index] = "镜头 " + strconv.Itoa(index+1) + ", " + strconv.Itoa(shot.Duration) + ", " + shot.Prompt + ";"
	}

	return strings.Join(parts, " ")
}

func klingMediaType(role string) string {
	switch role {
	case "reference_image":
		return "refer_image"
	case "reference_video":
		return "feature_video"
	case "source_video":
		return "base_video"
	default:
		return role
	}
}

func klingByRole(media []klingMedia, role string) []klingMedia {
	var matches []klingMedia
	for _, item := range media {
		if item.Role == role {
			matches = append(matches, item)
		}
	}

	return matches
}

func klingContains(values []string, value string) bool {
	for _, candidate := range values {
		if candidate == value {
			return true
		}
	}

	return false
}

func klingString(value any, field string) (string, error) {
	text, ok := value.(string)
	if !ok {
		return "", runtimeErr(ErrProviderRequest, "Kling AI %s must be a string.", field)
	}

	return text, nil
}

func klingObject(value any, field string) (map[string]any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, runtimeErr(ErrProviderRequest, "Kling AI %s must be an object.", field)
	}

	return record, nil
}

func klingOptionalNumber(value any) (float64, bool) {
	switch typed := value.(type) {
	case float64:
		return typed, true
	case int:
		return float64(typed), true
	case string:
		number, err := strconv.ParseFloat(typed, 64)
		if err == nil {
			return number, true
		}
	}

	return 0, false
}
