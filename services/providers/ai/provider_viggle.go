package ai

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const viggleAPIBaseURL = "https://apis.viggle.ai"

type viggleExecutor struct {
	client  *http.Client
	baseURL string
}

func NewViggleExecutor() *viggleExecutor {
	return &viggleExecutor{client: http.DefaultClient, baseURL: viggleAPIBaseURL}
}

var viggleRoutes = map[string]providers.RESTRoute{
	"viggle.get_credit_balance": {Path: "/api/credits"},
	"viggle.list_characters": {
		Path:  "/api/characters",
		Query: []string{"limit", "offset"},
	},
	"viggle.get_character": {
		Path:       "/api/characters/{characterId}",
		PathParams: map[string]string{"characterId": "character_id"},
	},
	"viggle.delete_character": {
		Method:     http.MethodDelete,
		Path:       "/api/characters/{characterId}",
		PathParams: map[string]string{"characterId": "character_id"},
	},
	"viggle.import_template": {
		Method:   http.MethodPost,
		Path:     "/api/scenes/import",
		Required: []string{"template_uuid"},
		Body:     []string{"template_uuid", "name"},
	},
	"viggle.list_scenes": {
		Path:  "/api/scenes",
		Query: []string{"limit", "offset"},
	},
	"viggle.get_scene": {
		Path:       "/api/scenes/{sceneId}",
		PathParams: map[string]string{"sceneId": "scene_id"},
	},
	"viggle.delete_scene": {
		Method:     http.MethodDelete,
		Path:       "/api/scenes/{sceneId}",
		PathParams: map[string]string{"sceneId": "scene_id"},
	},
}

func (e *viggleExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if req.ActionID == "viggle.create_character" || req.ActionID == "viggle.create_render_job" {
		return e.executeMultipart(ctx, req)
	}
	if req.ActionID == "viggle.get_render_job_status" {
		return e.getRenderJobStatus(ctx, req)
	}
	return providers.ExecuteREST(ctx, e.client, providers.RESTSpec{
		Label:   "Viggle",
		BaseURL: e.baseURL,
		Auth:    providers.APIKeyHeader("authorization", "Bearer "),
		Routes:  viggleRoutes,
		Message: viggleErrorMessage,
		Transform: func(action string, payload any, _ http.Header, _ map[string]any) (any, error) {
			return viggleTransform(action, payload)
		},
	}, req)
}

func (e *viggleExecutor) getRenderJobStatus(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	jobID, err := providers.ProviderInputString(input, "job_id")
	if err != nil {
		return nil, err
	}
	payload, err := providers.ProviderCallJSON(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet,
		URL:    strings.TrimRight(e.baseURL, "/") + "/api/render/" + providers.JSEncode(jobID),
	}, "Viggle", "")
	if err != nil {
		return nil, err
	}
	return viggleTransformWrap("render", payload)
}

func (e *viggleExecutor) executeMultipart(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Viggle", providers.APIKeyHeader("authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	var path, wrapKey string
	var parts []providers.MultipartPart
	switch req.ActionID {
	case "viggle.create_character":
		name, err := providers.ProviderInputString(input, "name")
		if err != nil {
			return nil, providers.ProviderRedactError(err, secret)
		}
		imageURL, err := providers.ProviderInputString(input, "image_url")
		if err != nil {
			return nil, providers.ProviderRedactError(err, secret)
		}
		path, wrapKey = "/api/characters/preprocess", "character"
		parts = viggleFormParts([]string{"name", "image_url", "model"}, map[string]any{
			"name": name, "image_url": imageURL,
		}, input)
	case "viggle.create_render_job":
		parts = viggleFormParts([]string{
			"ref_image_url", "driving_video_url", "character_id", "scene_id", "model", "background_mode", "bg_color",
		}, nil, input)
		fields := map[string]string{}
		for _, part := range parts {
			fields[part.Name] = string(part.Content)
		}
		if err := viggleValidateRender(fields); err != nil {
			return nil, providers.ProviderRedactError(err, secret)
		}
		path, wrapKey = "/api/render", "render"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	payload, err := providers.ProviderCallJSON(ctx, e.client, providers.ProviderCall{
		Method:    http.MethodPost,
		URL:       strings.TrimRight(e.baseURL, "/") + path,
		Multipart: &providers.MultipartBody{Parts: parts},
		Headers:   map[string]string{auth.HeaderName: auth.HeaderValue},
	}, "Viggle", secret)
	if err != nil {
		return nil, err
	}
	return viggleTransformWrap(wrapKey, payload)
}

func viggleFormParts(keys []string, forced map[string]any, input map[string]any) []providers.MultipartPart {
	parts := make([]providers.MultipartPart, 0, len(keys))
	for _, key := range keys {
		value, ok := forced[key]
		if !ok {
			value = input[key]
		}
		if text := providers.ProviderStringOrEmpty(value); text != "" {
			parts = append(parts, providers.MultipartPart{Name: key, Content: []byte(text)})
		}
	}
	return parts
}

func viggleValidateRender(fields map[string]string) error {
	hasOnDemand := fields["ref_image_url"] != "" || fields["driving_video_url"] != ""
	hasPreprocessed := fields["character_id"] != "" || fields["scene_id"] != ""
	if hasOnDemand && (fields["ref_image_url"] == "" || fields["driving_video_url"] == "") {
		return contract.Errorf(contract.ErrInvalidInput, "ref_image_url and driving_video_url are both required for on-demand rendering.")
	}
	if hasPreprocessed && (fields["character_id"] == "" || fields["scene_id"] == "") {
		return contract.Errorf(contract.ErrInvalidInput, "character_id and scene_id are both required for preprocessed rendering.")
	}
	if !hasOnDemand && !hasPreprocessed {
		return contract.Errorf(contract.ErrInvalidInput, "create_render_job requires either ref_image_url and driving_video_url, or character_id and scene_id.")
	}
	if fields["bg_color"] != "" && fields["background_mode"] != "solid" {
		return contract.Errorf(contract.ErrInvalidInput, "bg_color can only be used when background_mode is solid.")
	}
	return nil
}

func viggleErrorMessage(payload any, status int) string {
	message := providers.ProviderErrorMessage(payload)
	if message != "" {
		return message
	}
	if object, ok := payload.(map[string]any); ok {
		if detail, ok := object["detail"].(map[string]any); ok {
			if code, ok := detail["error_code"].(string); ok && code != "" {
				return code
			}
		}
	}
	return fmt.Sprintf("Viggle request failed with status %d", status)
}

func viggleTransform(action string, payload any) (any, error) {
	switch action {
	case "viggle.get_credit_balance", "viggle.get_character", "viggle.get_scene":
		key := strings.TrimPrefix(action, "viggle.get_")
		return viggleTransformWrap(key, payload)
	case "viggle.list_characters", "viggle.list_scenes":
		object, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Viggle returned an invalid payload.")
		}
		key := "characters"
		if action == "viggle.list_scenes" {
			key = "scenes"
		}
		items, ok := object[key].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Viggle response is missing %s.", key)
		}
		total, hasTotal := providers.ProviderInteger(object["total"])
		if !hasTotal {
			total = len(items)
		}
		return map[string]any{key: items, "total": total}, nil
	}
	return payload, nil
}

func viggleTransformWrap(key string, payload any) (any, error) {
	object, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Viggle %s must be a JSON object.", key)
	}
	return map[string]any{key: object}, nil
}
