package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"

	"app/services/contract"
	"app/services/providers"
)

const sunoapiAPIBaseURL = "https://api.sunoapi.org"

type sunoapiExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSunoapiExecutor() *sunoapiExecutor {
	return &sunoapiExecutor{client: http.DefaultClient, baseURL: sunoapiAPIBaseURL}
}

type sunoapiRoute struct {
	kind string // "task", "record", "object", "credits"
	path string
}

var sunoapiRoutes = map[string]sunoapiRoute{
	"sunoapi.get_remaining_credits":         {"credits", "/api/v1/generate/credit"},
	"sunoapi.generate_music":                {"task", "/api/v1/generate"},
	"sunoapi.get_music_generation_details":  {"record", "/api/v1/generate/record-info"},
	"sunoapi.generate_lyrics":               {"task", "/api/v1/lyrics"},
	"sunoapi.get_lyrics_generation_details": {"record", "/api/v1/lyrics/record-info"},
	"sunoapi.get_timestamped_lyrics":        {"object", "/api/v1/generate/get-timestamped-lyrics"},
	"sunoapi.generate_persona":              {"object", "/api/v1/generate/generate-persona"},
	"sunoapi.separate_vocals_from_music":    {"task", "/api/v1/vocal-removal/generate"},
	"sunoapi.get_vocal_separation_details":  {"record", "/api/v1/vocal-removal/record-info"},
	"sunoapi.extend_music":                  {"task", "/api/v1/generate/extend"},
	"sunoapi.upload_and_cover_audio":        {"task", "/api/v1/generate/upload-cover"},
	"sunoapi.upload_and_extend_audio":       {"task", "/api/v1/generate/upload-extend"},
	"sunoapi.add_vocals":                    {"task", "/api/v1/generate/add-vocals"},
	"sunoapi.add_instrumental":              {"task", "/api/v1/generate/add-instrumental"},
	"sunoapi.boost_music_style":             {"object", "/api/v1/style/generate"},
	"sunoapi.replace_music_section":         {"task", "/api/v1/generate/replace-section"},
	"sunoapi.generate_mashup":               {"task", "/api/v1/generate/mashup"},
	"sunoapi.generate_sounds":               {"task", "/api/v1/generate/sounds"},
	"sunoapi.generate_music_cover":          {"task", "/api/v1/suno/cover/generate"},
	"sunoapi.get_music_cover_details":       {"record", "/api/v1/suno/cover/record-info"},
	"sunoapi.create_music_video":            {"task", "/api/v1/mp4/generate"},
	"sunoapi.get_music_video_details":       {"record", "/api/v1/mp4/record-info"},
	"sunoapi.convert_to_wav_format":         {"task", "/api/v1/wav/generate"},
	"sunoapi.get_wav_conversion_details":    {"record", "/api/v1/wav/record-info"},
	"sunoapi.generate_midi":                 {"task", "/api/v1/midi/generate"},
	"sunoapi.get_midi_generation_details":   {"record", "/api/v1/midi/record-info"},
}

func (e *sunoapiExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "SunoAPI", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	route, ok := sunoapiRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	headers := map[string]string{
		auth.HeaderName: auth.HeaderValue,
		"accept":        "application/json",
		"content-type":  "application/json",
	}
	call := providers.ProviderCall{Method: http.MethodGet, Headers: headers}
	switch route.kind {
	case "credits":
		call.URL = e.baseURL + route.path
	case "record":
		taskID, err := providers.ProviderInputString(input, "taskId")
		if err != nil {
			return nil, err
		}
		call.URL = e.baseURL + route.path + "?taskId=" + providers.JSEncode(taskID)
	case "task", "object":
		if route.kind == "task" {
			if callback, ok := input["callBackUrl"].(string); ok && callback == "" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "An empty callBackUrl requires a Marketplace connection; supply a callback URL for a SunoAPI API key connection")
			}
		}
		call.Method = http.MethodPost
		call.URL = e.baseURL + route.path
		call.Body = input
	}

	raw, _, err := providers.ProviderRESTCall(ctx, e.client, call, "SunoAPI", secret, false)
	if err != nil {
		return nil, err
	}
	payload, err := providers.ProviderJSONObjectExact(raw, "SunoAPI response")
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if code, ok := sunoapiInteger(payload["code"]); ok && code != 200 {
		message := sunoapiErrorMessage(payload)
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "SunoAPI: %s (SunoAPI code %d)", message, code), secret)
	}
	data, hasData := payload["data"]
	if !hasData {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "SunoAPI response did not include data."), secret)
	}
	switch route.kind {
	case "credits":
		if _, ok := sunoapiNumber(data); !ok {
			return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "SunoAPI credit response did not include credits."), secret)
		}
		return map[string]any{"credits": data}, nil
	case "task":
		object, ok := data.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "SunoAPI task response did not include object data."), secret)
		}
		taskID, _ := object["taskId"].(string)
		if taskID == "" {
			return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "SunoAPI response did not include taskId."), secret)
		}
		return map[string]any{"taskId": taskID}, nil
	default:
		if _, ok := data.(map[string]any); !ok {
			return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "SunoAPI response did not include object data."), secret)
		}
		return data, nil
	}
}

func sunoapiInteger(value any) (int, bool) {
	switch typed := value.(type) {
	case json.Number:
		parsed, err := strconv.Atoi(typed.String())
		return parsed, err == nil
	case float64:
		return int(typed), typed == float64(int(typed))
	default:
		return providers.ProviderInteger(value)
	}
}

func sunoapiNumber(value any) (float64, bool) {
	switch typed := value.(type) {
	case json.Number:
		parsed, err := typed.Float64()
		return parsed, err == nil
	case float64:
		return typed, true
	case int:
		return float64(typed), true
	default:
		return 0, false
	}
}

func sunoapiErrorMessage(payload map[string]any) string {
	if text, ok := payload["msg"].(string); ok && text != "" {
		return text
	}
	if text, ok := payload["message"].(string); ok && text != "" {
		return text
	}
	if errorObject, ok := payload["error"].(map[string]any); ok {
		if text, ok := errorObject["message"].(string); ok && text != "" {
			return text
		}
	}
	if text, ok := payload["error"].(string); ok && text != "" {
		return text
	}
	return "SunoAPI request failed"
}
