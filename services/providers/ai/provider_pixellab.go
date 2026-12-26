package ai

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"app/models"
	"app/services/contract"
	"app/services/providers"
)

const (
	pixellabDefaultBaseURL = "https://api.pixellab.ai/v2"
	pixellabMaxFrames      = 64
)

type pixellabExecutor struct {
	client        *http.Client
	baseURL       string
	readTransit   providers.TransitReader
	uploadTransit providers.TransitUploader
}

func NewPixellabExecutor(readTransit providers.TransitReader, uploadTransit providers.TransitUploader) *pixellabExecutor {
	return &pixellabExecutor{
		client:        http.DefaultClient,
		baseURL:       pixellabDefaultBaseURL,
		readTransit:   readTransit,
		uploadTransit: uploadTransit,
	}
}

type pixellabRoute struct {
	method string
	path   string
	fields []string
	images map[string]string // input field -> image encoding kind
	consts map[string]any
	output string
}

var pixellabCamelCase = regexp.MustCompile(`[A-Z]`)

var pixellabRoutes = map[string]pixellabRoute{
	// runtime.ts
	"pixellab.start_text_animation": {
		method: http.MethodPost, path: "/animate-with-text-v3",
		fields: []string{"action", "frameCount", "seed", "noBackground", "enhancePrompt"},
		images: map[string]string{"firstFrame": "image", "lastFrame": "image"},
		output: "job",
	},
	"pixellab.get_background_job": {method: http.MethodGet, path: "/background-jobs/{jobId}", output: "background_job"},
	"pixellab.estimate_skeleton": {
		method: http.MethodPost, path: "/estimate-skeleton",
		images: map[string]string{"image": "image"}, output: "skeleton",
	},
	"pixellab.animate_with_skeleton": {
		method: http.MethodPost, path: "/animate-with-skeleton",
		fields: []string{"imageSize", "guidanceScale", "view", "direction", "isometric", "obliqueProjection", "seed"},
		images: map[string]string{"referenceImage": "image"},
		output: "frames",
	},
	// runtime-image.ts
	"pixellab.get_balance": {method: http.MethodGet, path: "/balance", output: "balance"},
	"pixellab.start_generate_image": {
		method: http.MethodPost, path: "/generate-image-v2",
		fields: []string{"description", "imageSize", "seed", "noBackground", "styleOptions"},
		images: map[string]string{"referenceImages": "sizedNestedList", "styleImage": "sizedNested"},
		output: "job",
	},
	"pixellab.start_generate_with_style": {
		method: http.MethodPost, path: "/generate-with-style-v2",
		fields: []string{"description", "imageSize", "styleDescription", "seed", "noBackground"},
		images: map[string]string{"styleImages": "sizedFlatList"},
		output: "job",
	},
	"pixellab.start_generate_ui": {
		method: http.MethodPost, path: "/generate-ui-v2",
		fields: []string{"description", "imageSize", "seed", "noBackground", "colorPalette"},
		images: map[string]string{"conceptImage": "sizedNested"},
		output: "job",
	},
	"pixellab.create_pixflux_image": {
		method: http.MethodPost, path: "/create-image-pixflux",
		fields: []string{"description", "imageSize", "textGuidanceScale", "outline", "shading", "detail", "view", "direction", "isometric", "noBackground", "backgroundRemovalTask", "initImageStrength", "seed"},
		images: map[string]string{"initImage": "image", "colorImage": "image"},
		output: "image",
	},
	"pixellab.create_pixen_image": {
		method: http.MethodPost, path: "/create-image-pixen",
		fields: []string{"description", "imageSize", "outline", "detail", "view", "direction", "noBackground", "backgroundRemovalTask", "seed", "enhancePrompt"},
		output: "pixen",
	},
	"pixellab.convert_to_pixel_art": {
		method: http.MethodPost, path: "/image-to-pixelart",
		fields: []string{"imageSize", "outputSize", "textGuidanceScale", "seed"},
		images: map[string]string{"image": "image"}, output: "image",
	},
	"pixellab.start_convert_to_pixel_art_pro": {
		method: http.MethodPost, path: "/image-to-pixelart-pro",
		fields: []string{"description", "seed"},
		images: map[string]string{"image": "image"}, output: "job",
	},
	"pixellab.resize_image": {
		method: http.MethodPost, path: "/resize",
		fields: []string{"description", "referenceImageSize", "targetSize", "view", "direction", "isometric", "obliqueProjection", "noBackground", "initImageStrength", "seed"},
		images: map[string]string{"referenceImage": "image", "colorImage": "image", "initImage": "image"},
		output: "image",
	},
	"pixellab.remove_background": {
		method: http.MethodPost, path: "/remove-background",
		fields: []string{"description", "imageSize", "backgroundRemovalTask", "text", "seed"},
		images: map[string]string{"image": "image"}, output: "image",
	},
	"pixellab.start_edit_images": {
		method: http.MethodPost, path: "/edit-images-v2",
		fields: []string{"method", "imageSize", "description", "seed", "noBackground"},
		images: map[string]string{"editImages": "sizedFlatList", "referenceImage": "sizedFlat"},
		output: "job",
	},
	"pixellab.start_inpaint": {
		method: http.MethodPost, path: "/inpaint-v3",
		fields: []string{"description", "imageSize", "seed", "noBackground", "cropToMask"},
		images: map[string]string{"image": "inpaintImage", "maskImage": "inpaintMask"},
		output: "job",
	},
	"pixellab.start_generate_rotations": {
		method: http.MethodPost, path: "/generate-8-rotations-v3",
		fields: []string{"noBackground", "seed"},
		images: map[string]string{"firstFrame": "image"}, output: "job",
	},
	"pixellab.enhance_pixen_prompt": {
		method: http.MethodPost, path: "/enhance-pixen-prompt",
		fields: []string{"description", "imageSize", "outline", "detail", "view", "direction", "noBackground"},
		output: "prompt",
	},
	"pixellab.enhance_character_prompt": {
		method: http.MethodPost, path: "/enhance-character-v3-prompt",
		fields: []string{"description", "imageSize", "view", "outline", "detail"},
		output: "prompt",
	},
	"pixellab.enhance_animation_prompt": {
		method: http.MethodPost, path: "/enhance-animation-v3-prompt",
		fields: []string{"action"},
		images: map[string]string{"firstFrame": "image", "lastFrame": "image"}, output: "prompt",
	},
	// runtime-image-extra.ts
	"pixellab.start_pixflux_background": {
		method: http.MethodPost, path: "/create-image-pixflux-background",
		fields: []string{"description", "imageSize", "textGuidanceScale", "outline", "shading", "detail", "view", "direction", "isometric", "noBackground", "backgroundRemovalTask", "initImageStrength", "seed"},
		images: map[string]string{"initImage": "image", "colorImage": "image"},
		output: "job",
	},
	"pixellab.start_edit_animation": {
		method: http.MethodPost, path: "/edit-animation-v2",
		fields: []string{"description", "imageSize", "seed", "noBackground"},
		images: map[string]string{"frames": "frameList"}, output: "job",
	},
	"pixellab.start_interpolation": {
		method: http.MethodPost, path: "/interpolation-v2",
		fields: []string{"action", "imageSize", "seed", "noBackground"},
		images: map[string]string{"startImage": "frame", "endImage": "frame"}, output: "job",
	},
	"pixellab.start_transfer_outfit": {
		method: http.MethodPost, path: "/transfer-outfit-v2",
		fields: []string{"imageSize", "seed", "noBackground", "additionalInstructions"},
		images: map[string]string{"referenceImage": "frame", "frames": "frameList"}, output: "job",
	},
	"pixellab.start_portrait_character_conversion": {
		method: http.MethodPost, path: "/portrait-character-pro",
		fields: []string{"direction", "view", "resultSize", "seed"},
		images: map[string]string{"image": "image"}, output: "job",
	},
	"pixellab.animate_with_text_legacy": {
		method: http.MethodPost, path: "/animate-with-text",
		fields: []string{"imageSize", "description", "action", "textGuidanceScale", "imageGuidanceScale", "frameCount", "startFrameIndex", "view", "direction", "seed"},
		images: map[string]string{"referenceImage": "image", "colorImage": "image"},
		output: "frames",
	},
	"pixellab.start_text_animation_pro": {
		method: http.MethodPost, path: "/animate-with-text-v2",
		fields: []string{"referenceImageSize", "action", "imageSize", "seed", "noBackground", "view", "direction"},
		images: map[string]string{"referenceImage": "image"}, output: "job",
	},
	"pixellab.start_generate_rotations_pro": {
		method: http.MethodPost, path: "/generate-8-rotations-v2",
		fields: []string{"method", "imageSize", "description", "styleDescription", "view", "seed", "noBackground"},
		images: map[string]string{"referenceImage": "sizedFlat", "conceptImage": "sizedFlat"}, output: "job",
	},
	"pixellab.rotate_image": {
		method: http.MethodPost, path: "/rotate",
		fields: []string{"imageSize", "imageGuidanceScale", "viewChange", "directionChange", "fromView", "toView", "fromDirection", "toDirection", "isometric", "obliqueProjection", "initImageStrength", "seed"},
		images: map[string]string{"initImage": "image", "maskImage": "image", "fromImage": "image", "colorImage": "image"},
		output: "image",
	},
	"pixellab.inpaint_image_legacy": {
		method: http.MethodPost, path: "/inpaint",
		fields: []string{"description", "imageSize", "textGuidanceScale", "outline", "shading", "detail", "view", "direction", "isometric", "obliqueProjection", "noBackground", "initImageStrength", "seed"},
		images: map[string]string{"initImage": "image", "inpaintingImage": "image", "maskImage": "image", "colorImage": "image"},
		output: "image",
	},
	"pixellab.start_edit_image_legacy": {
		method: http.MethodPost, path: "/edit-image",
		fields: []string{"imageSize", "description", "width", "height", "seed", "noBackground", "textGuidanceScale"},
		images: map[string]string{"image": "image", "colorImage": "image"}, output: "job",
	},
	// runtime-ui.ts
	"pixellab.start_create_ui_asset": {
		method: http.MethodPost, path: "/create-ui-asset",
		fields: []string{"description", "imageSize", "pieces", "elements", "colorPalette", "noBackground", "seed", "name", "projectId"},
		images: map[string]string{"styleImage": "image"}, output: "ui_asset_job",
	},
	"pixellab.list_ui_assets":  {method: http.MethodGet, path: "/ui-assets", output: "list_ui_assets"},
	"pixellab.get_ui_asset":    {method: http.MethodGet, path: "/ui-assets/{uiAssetId}", output: "get_ui_asset"},
	"pixellab.delete_ui_asset": {method: http.MethodDelete, path: "/ui-assets/{uiAssetId}", output: "delete_ui_asset"},
	// runtime-character.ts
	"pixellab.start_create_character_4_directions": {
		method: http.MethodPost, path: "/create-character-with-4-directions",
		fields: []string{"description", "imageSize", "textGuidanceScale", "outline", "shading", "detail", "view", "isometric", "forceColors", "templateId", "seed"},
		images: map[string]string{"colorImage": "image"}, consts: map[string]any{"async_mode": true},
		output: "character_job",
	},
	"pixellab.start_create_character_8_directions": {
		method: http.MethodPost, path: "/create-character-with-8-directions",
		fields: []string{"description", "imageSize", "mode", "textGuidanceScale", "outline", "shading", "detail", "view", "isometric", "forceColors", "templateId", "seed"},
		images: map[string]string{"colorImage": "image"}, consts: map[string]any{"async_mode": true},
		output: "character_job",
	},
	"pixellab.start_create_character_pro": {
		method: http.MethodPost, path: "/create-character-pro",
		fields: []string{"description", "imageSize", "method", "view", "templateId", "styleDescription", "seed", "noBackground"},
		images: map[string]string{"conceptImage": "image", "referenceImage": "image"},
		output: "character_job",
	},
	"pixellab.start_create_character_v3": {
		method: http.MethodPost, path: "/create-character-v3",
		fields: []string{"description", "imageSize", "view", "templateId", "name", "seed", "noBackground", "outline", "detail", "enhancePrompt"},
		images: map[string]string{"referenceImage": "image"}, output: "character_job",
	},
	"pixellab.start_create_character_animation": {
		method: http.MethodPost, path: "/characters/animations",
		fields: []string{"characterId", "animationName", "description", "actionDescription", "mode", "templateAnimationId", "frameCount", "keepFirstFrame", "directions", "seed", "enhancePrompt"},
		images: map[string]string{"customStartFrame": "image", "endFrame": "image"},
		output: "character_animation",
	},
	"pixellab.start_create_character_state": {
		method: http.MethodPost, path: "/create-character-state",
		fields: []string{"characterId", "editDescription", "noBackground", "seed", "useColorPaletteFromReference"},
		output: "character_job",
	},
	"pixellab.list_characters":        {method: http.MethodGet, path: "/characters", output: "list_characters"},
	"pixellab.get_character":          {method: http.MethodGet, path: "/characters/{characterId}", output: "get_character"},
	"pixellab.delete_character":       {method: http.MethodDelete, path: "/characters/{characterId}", output: "delete_character"},
	"pixellab.download_character_zip": {method: http.MethodGet, path: "/characters/{characterId}/zip", output: "download_zip"},
	"pixellab.update_character_tags": {
		method: http.MethodPatch, path: "/characters/{characterId}/tags",
		fields: []string{"tags"}, output: "update_tags",
	},
	// runtime-object.ts
	"pixellab.start_create_object_1_direction": {
		method: http.MethodPost, path: "/create-1-direction-object",
		fields: []string{"description", "size", "view", "itemDescriptions"},
		images: map[string]string{"styleImages": "imageList"}, output: "object_job_1",
	},
	"pixellab.start_create_object_8_directions": {
		method: http.MethodPost, path: "/create-8-direction-object",
		fields: []string{"description", "size", "view"},
		images: map[string]string{"referenceImage": "image", "styleImage": "image"}, output: "object_job",
	},
	"pixellab.start_animate_object": {
		method: http.MethodPost, path: "/objects/{objectId}/animations",
		fields: []string{"mode", "animationDescription", "directions", "animationGroupId", "displayName", "frameCount", "replaceExisting", "keepFirstFrame", "enhancePrompt"},
		images: map[string]string{"customStartFrame": "image", "endFrame": "image"},
		output: "object_animation",
	},
	"pixellab.start_create_object_state": {
		method: http.MethodPost, path: "/objects/{objectId}/states",
		fields: []string{"editDescription", "seed"}, output: "object_job",
	},
	"pixellab.select_object_frames": {
		method: http.MethodPost, path: "/objects/{objectId}/select-frames",
		fields: []string{"indices", "commonTag"}, output: "select_frames",
	},
	"pixellab.dismiss_object_review": {method: http.MethodPost, path: "/objects/{objectId}/dismiss-review", output: "dismiss_review"},
	"pixellab.list_objects":          {method: http.MethodGet, path: "/objects", output: "list_objects"},
	"pixellab.get_object":            {method: http.MethodGet, path: "/objects/{objectId}", output: "get_object"},
	"pixellab.delete_object":         {method: http.MethodDelete, path: "/objects/{objectId}", output: "delete_object"},
	"pixellab.update_object_tags": {
		method: http.MethodPatch, path: "/objects/{objectId}/tags",
		fields: []string{"tags"}, output: "update_tags",
	},
}

func pixellabFieldName(action, field string) string {
	if field == "frameCount" && (action == "pixellab.animate_with_text_legacy" ||
		action == "pixellab.start_text_animation" ||
		action == "pixellab.start_create_character_animation") {
		return "n_frames"
	}
	return pixellabSnakeCase(field)
}

func (e *pixellabExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	secret, err := providers.ProviderAPIKey(req.Credentials, "PixelLab", true)
	if err != nil {
		return nil, err
	}
	if secret == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The PixelLab Connection credential needs an apiKey.")
	}
	route, ok := pixellabRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	if err := pixellabValidate(req.ActionID, input); err != nil {
		return nil, err
	}
	path := route.path
	var query url.Values
	for _, match := range regexp.MustCompile(`\{([a-zA-Z]+)\}`).FindAllStringSubmatch(route.path, -1) {
		value, err := providers.ProviderInputString(input, match[1])
		if err != nil {
			return nil, err
		}
		path = strings.Replace(path, match[0], url.PathEscape(value), 1)
	}
	if strings.HasSuffix(path, "/characters") || strings.HasSuffix(path, "/objects") || strings.HasSuffix(path, "/ui-assets") {
		query = url.Values{}
		if limit, ok, err := providers.ProviderOptionalNumber(input, "limit"); err != nil {
			return nil, err
		} else if ok {
			query.Set("limit", providers.ProviderStringValue(limit))
		}
		if offset, ok, err := providers.ProviderOptionalNumber(input, "offset"); err != nil {
			return nil, err
		} else if ok {
			query.Set("offset", providers.ProviderStringValue(offset))
		}
	}

	body := map[string]any{}
	for key, value := range route.consts {
		body[key] = value
	}
	for _, field := range route.fields {
		value, exists := input[field]
		if !exists || value == nil {
			continue
		}
		name := pixellabFieldName(req.ActionID, field)
		if field == "styleOptions" {
			record, ok := value.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "styleOptions must be an object.")
			}
			style := map[string]any{}
			for source, target := range map[string]string{"colorPalette": "color_palette", "outline": "outline", "detail": "detail", "shading": "shading"} {
				if flag, ok, err := providers.ProviderOptionalBool(record, source); err != nil {
					return nil, err
				} else if ok {
					style[target] = flag
				}
			}
			if len(style) > 0 {
				body["style_options"] = style
			}
			continue
		}
		body[name] = value
	}
	for field, kind := range route.images {
		value, exists := input[field]
		if !exists || value == nil {
			continue
		}
		encoded, err := e.pixellabEncodeImage(ctx, req.Token, value, field, kind)
		if err != nil {
			return nil, err
		}
		if encoded == nil {
			continue
		}
		name := pixellabSnakeCase(field)
		if kind == "inpaintImage" {
			name, kind = "inpainting_image", "image"
		} else if kind == "inpaintMask" {
			name, kind = "mask_image", "image"
		}
		body[name] = encoded
	}
	if req.ActionID == "pixellab.animate_with_skeleton" {
		points, err := pixellabSkeletonFrames(input["skeletonKeypoints"])
		if err != nil {
			return nil, err
		}
		body["skeleton_keypoints"] = points
	}
	if req.ActionID == "pixellab.start_edit_images" {
		if _, ok := body["method"]; !ok {
			body["method"] = "edit_with_text"
		}
		if body["method"] == "edit_with_reference" {
			delete(body, "description")
		} else {
			delete(body, "reference_image")
		}
	}
	if req.ActionID == "pixellab.start_inpaint" {
		size := body["image_size"]
		delete(body, "image_size")
		body["inpainting_image"] = map[string]any{"image": body["inpainting_image"], "size": size}
		body["mask_image"] = map[string]any{"image": body["mask_image"], "size": size}
	}
	if route.method == http.MethodPost && route.output != "dismiss_review" && len(body) > 0 {
		for _, required := range pixellabRequiredFields(req.ActionID) {
			if _, ok := body[pixellabSnakeCase(required)]; !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s is required.", required)
			}
		}
	}

	headers := map[string]string{"accept": "application/json", "authorization": "Bearer " + secret}
	var rawBody string
	if route.method == http.MethodPost || route.method == http.MethodPatch {
		encoded, err := json.Marshal(body)
		if err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "PixelLab request body is invalid.")
		}
		rawBody = string(encoded)
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  route.method,
		URL:     providers.ProviderURL(strings.TrimRight(e.baseURL, "/"), "/"+strings.TrimPrefix(path, "/"), query),
		Headers: headers,
		RawBody: rawBody,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderExtractErrorMessage(raw)
		if message == "" {
			message = providers.ProviderJSONErrorMessage(raw, "detail", "error", "message")
		}
		if message == "" {
			message = "PixelLab request failed"
		}
		mapped := status
		if mapped == 422 {
			mapped = http.StatusBadRequest
		} else if mapped == 529 {
			mapped = http.StatusTooManyRequests
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(mapped, message), secret)
	}
	if route.output == "download_zip" {
		if e.uploadTransit == nil {
			return nil, contract.Errorf(contract.ErrPolicyDenied, "Transit file storage is not enabled.")
		}
		name := "pixellab-character-" + pixellabSafeFileSegment(providers.ProviderOptionalString(input, "characterId")) + ".zip"
		record, err := e.uploadTransit(ctx, req.Token, name, raw, "application/zip")
		if err != nil {
			return nil, err
		}
		return map[string]any{"file": pixellabFileRecord(record, "application/zip")}, nil
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "PixelLab returned invalid JSON.")
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "PixelLab response must be a JSON object.")
	}
	return e.pixellabShapeOutput(ctx, req, record, route.output)
}

func pixellabSnakeCase(value string) string {
	return pixellabCamelCase.ReplaceAllStringFunc(value, func(match string) string {
		return "_" + strings.ToLower(match)
	})
}

func pixellabRequiredFields(action string) []string {
	switch action {
	case "pixellab.start_text_animation", "pixellab.enhance_animation_prompt", "pixellab.start_interpolation", "pixellab.start_text_animation_pro":
		return []string{"action"}
	case "pixellab.start_generate_image", "pixellab.start_generate_with_style", "pixellab.start_generate_ui",
		"pixellab.create_pixflux_image", "pixellab.create_pixen_image", "pixellab.start_inpaint",
		"pixellab.resize_image", "pixellab.remove_background", "pixellab.enhance_pixen_prompt",
		"pixellab.enhance_character_prompt", "pixellab.start_pixflux_background", "pixellab.animate_with_text_legacy",
		"pixellab.start_edit_image_legacy", "pixellab.start_create_ui_asset", "pixellab.start_create_character_pro",
		"pixellab.start_create_character_v3", "pixellab.start_create_object_1_direction", "pixellab.start_create_object_8_directions":
		return []string{"description"}
	case "pixellab.convert_to_pixel_art", "pixellab.start_generate_rotations_pro", "pixellab.rotate_image",
		"pixellab.inpaint_image_legacy", "pixellab.start_create_character_4_directions",
		"pixellab.start_create_character_8_directions":
		return []string{"imageSize"}
	case "pixellab.start_create_character_state", "pixellab.start_create_object_state":
		return []string{"editDescription"}
	default:
		return nil
	}
}

func pixellabValidate(action string, input map[string]any) error {
	frameCount, hasFrameCount, err := providers.ProviderOptionalNumber(input, "frameCount")
	if err != nil {
		return err
	}
	evenFrames := map[string]bool{
		"pixellab.start_text_animation":             true,
		"pixellab.start_create_character_animation": true,
	}
	if hasFrameCount && evenFrames[action] && int(frameCount)%2 != 0 {
		return contract.Errorf(contract.ErrInvalidInput, "frameCount must be even.")
	}
	switch action {
	case "pixellab.create_pixen_image", "pixellab.enhance_pixen_prompt":
		size, ok, err := providers.ProviderObject(input, "imageSize")
		if err != nil || !ok {
			return contract.Errorf(contract.ErrInvalidInput, "imageSize is required.")
		}
		width, wOK, wErr := providers.ProviderOptionalNumber(size, "width")
		height, hOK, hErr := providers.ProviderOptionalNumber(size, "height")
		if wErr != nil || hErr != nil || !wOK || !hOK || int(width)%4 != 0 || int(height)%4 != 0 || width*height > 512*512 {
			return contract.Errorf(contract.ErrInvalidInput, "imageSize width and height must be divisible by 4 and area cannot exceed 512 by 512 pixels.")
		}
	case "pixellab.start_edit_images":
		method := providers.ProviderOptionalString(input, "method")
		if method == "" {
			method = "edit_with_text"
		}
		if method != "edit_with_text" && method != "edit_with_reference" {
			return contract.Errorf(contract.ErrInvalidInput, "method must be edit_with_text or edit_with_reference.")
		}
		if method == "edit_with_text" && providers.ProviderOptionalString(input, "description") == "" {
			return contract.Errorf(contract.ErrInvalidInput, "description is required when method is edit_with_text.")
		}
		if method == "edit_with_reference" {
			if ref, ok, _ := providers.ProviderObject(input, "referenceImage"); !ok || ref["file"] == nil {
				return contract.Errorf(contract.ErrInvalidInput, "referenceImage is required when method is edit_with_reference.")
			}
		}
	case "pixellab.start_generate_rotations_pro":
		method := providers.ProviderOptionalString(input, "method")
		if method == "" {
			method = "rotate_character"
		}
		switch method {
		case "rotate_character":
			if ref, ok, _ := providers.ProviderObject(input, "referenceImage"); !ok || ref["file"] == nil {
				return contract.Errorf(contract.ErrInvalidInput, "referenceImage is required when method is rotate_character.")
			}
		case "create_with_style":
			if providers.ProviderOptionalString(input, "description") == "" {
				return contract.Errorf(contract.ErrInvalidInput, "description is required when method is create_with_style.")
			}
		case "create_from_concept":
			if concept, ok, _ := providers.ProviderObject(input, "conceptImage"); !ok || concept["file"] == nil {
				return contract.Errorf(contract.ErrInvalidInput, "conceptImage is required when method is create_from_concept.")
			}
		}
	case "pixellab.rotate_image":
		_, hasInit := input["initImage"]
		_, hasMask := input["maskImage"]
		if hasMask && !hasInit {
			return contract.Errorf(contract.ErrInvalidInput, "initImage is required when maskImage is provided.")
		}
	case "pixellab.start_create_character_pro":
		method := providers.ProviderOptionalString(input, "method")
		if method == "" {
			method = "create_with_style"
		}
		if method == "create_from_concept" && input["conceptImage"] == nil {
			return contract.Errorf(contract.ErrInvalidInput, "conceptImage is required when method is create_from_concept.")
		}
		if method == "rotate_character" && input["referenceImage"] == nil {
			return contract.Errorf(contract.ErrInvalidInput, "referenceImage is required when method is rotate_character.")
		}
	case "pixellab.start_create_character_v3":
		if input["referenceImage"] != nil && providers.ProviderOptionalString(input, "enhancePrompt") == "true" {
			return contract.Errorf(contract.ErrInvalidInput, "enhancePrompt cannot be used with referenceImage.")
		}
		if flag, ok, _ := providers.ProviderOptionalBool(input, "enhancePrompt"); ok && flag && input["referenceImage"] != nil {
			return contract.Errorf(contract.ErrInvalidInput, "enhancePrompt cannot be used with referenceImage.")
		}
	case "pixellab.start_create_character_animation":
		if frameCount, ok, _ := providers.ProviderOptionalNumber(input, "frameCount"); ok && frameCount < 1 {
			return contract.Errorf(contract.ErrInvalidInput, "frameCount must be positive.")
		}
		if (input["customStartFrame"] != nil || input["endFrame"] != nil) && len(pixellabStringSlice(input["directions"])) != 1 {
			return contract.Errorf(contract.ErrInvalidInput, "customStartFrame and endFrame require exactly one direction.")
		}
	case "pixellab.start_create_object_1_direction":
		_, hasSize := input["size"]
		_, hasStyle := input["styleImages"]
		if hasSize && hasStyle {
			return contract.Errorf(contract.ErrInvalidInput, "size cannot be used with styleImages.")
		}
	case "pixellab.start_create_object_8_directions":
		count := 0
		if _, ok := input["size"]; ok {
			count++
		}
		if _, ok := input["referenceImage"]; ok {
			count++
		}
		if _, ok := input["styleImage"]; ok {
			count++
		}
		if count > 1 {
			return contract.Errorf(contract.ErrInvalidInput, "Only one of size, referenceImage, and styleImage may be provided.")
		}
	case "pixellab.start_animate_object":
		mode := providers.ProviderOptionalString(input, "mode")
		if mode == "" {
			mode = "v3"
		}
		if mode == "v3" && hasFrameCount && (frameCount < 4 || frameCount > 16 || int(frameCount)%2 != 0) {
			return contract.Errorf(contract.ErrInvalidInput, "frameCount must be an even number from 4 to 16 in v3 mode.")
		}
		if (input["customStartFrame"] != nil || input["endFrame"] != nil) && mode != "v3" {
			return contract.Errorf(contract.ErrInvalidInput, "customStartFrame and endFrame require v3 mode.")
		}
		if (input["customStartFrame"] != nil || input["endFrame"] != nil) && len(pixellabStringSlice(input["directions"])) > 1 {
			return contract.Errorf(contract.ErrInvalidInput, "customStartFrame and endFrame allow at most one direction.")
		}
		if enhance, ok, _ := providers.ProviderOptionalBool(input, "enhancePrompt"); ok && enhance && providers.ProviderOptionalString(input, "animationDescription") == "" {
			return contract.Errorf(contract.ErrInvalidInput, "animationDescription is required when enhancePrompt is true.")
		}
	}
	return nil
}

func pixellabStringSlice(value any) []string {
	items, ok := value.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		if text, ok := item.(string); ok {
			out = append(out, text)
		}
	}
	return out
}

func (e *pixellabExecutor) pixellabEncodeImage(ctx context.Context, token *models.RuntimeToken, value any, field, kind string) (any, error) {
	switch kind {
	case "image", "inpaintImage", "inpaintMask":
		return e.pixellabTransitImage(ctx, token, value, field)
	case "imageList":
		items, ok := value.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an array.", field)
		}
		out := make([]any, 0, len(items))
		for index, item := range items {
			encoded, err := e.pixellabTransitImage(ctx, token, item, fmt.Sprintf("%s[%d]", field, index))
			if err != nil {
				return nil, err
			}
			out = append(out, encoded)
		}
		return out, nil
	case "sizedFlat", "sizedNested":
		return e.pixellabSizedImage(ctx, token, value, field, kind)
	case "sizedFlatList", "sizedNestedList":
		items, ok := value.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an array.", field)
		}
		out := make([]any, 0, len(items))
		for index, item := range items {
			encoded, err := e.pixellabSizedImage(ctx, token, item, fmt.Sprintf("%s[%d]", field, index), kind)
			if err != nil {
				return nil, err
			}
			out = append(out, encoded)
		}
		return out, nil
	case "frame":
		return e.pixellabFrame(ctx, token, value, field)
	case "frameList":
		items, ok := value.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an array.", field)
		}
		out := make([]any, 0, len(items))
		for index, item := range items {
			encoded, err := e.pixellabFrame(ctx, token, item, fmt.Sprintf("%s[%d]", field, index))
			if err != nil {
				return nil, err
			}
			out = append(out, encoded)
		}
		return out, nil
	default:
		return nil, contract.Errorf(contract.ErrInvalidInput, "unsupported image encoding %s", kind)
	}
}

func (e *pixellabExecutor) pixellabTransitImage(ctx context.Context, token *models.RuntimeToken, value any, field string) (map[string]any, error) {
	if e.readTransit == nil {
		return nil, contract.Errorf(contract.ErrPolicyDenied, "Transit file storage is not enabled.")
	}
	reference, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a transit file reference.", field)
	}
	fileID, err := providers.ProviderInputString(reference, "fileId")
	if err != nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s.fileId is required.", field)
	}
	_, bytes, err := e.readTransit(ctx, token, pixellabParseFileID(fileID))
	if err != nil {
		return nil, err
	}
	mimeType, format, err := pixellabDetectImage(bytes)
	if err != nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s must contain a PNG or JPEG image.", field)
	}
	return map[string]any{
		"type":   "base64",
		"base64": "data:" + mimeType + ";base64," + base64.StdEncoding.EncodeToString(bytes),
		"format": format,
	}, nil
}

func pixellabParseFileID(value string) int64 {
	id, _ := strconv.ParseInt(value, 10, 64)
	return id
}

func pixellabDetectImage(bytes []byte) (string, string, error) {
	if len(bytes) >= 8 && bytes[0] == 0x89 && bytes[1] == 0x50 && bytes[2] == 0x4e && bytes[3] == 0x47 &&
		bytes[4] == 0x0d && bytes[5] == 0x0a && bytes[6] == 0x1a && bytes[7] == 0x0a {
		return "image/png", "png", nil
	}
	if len(bytes) >= 3 && bytes[0] == 0xff && bytes[1] == 0xd8 && bytes[2] == 0xff {
		return "image/jpeg", "jpeg", nil
	}
	return "", "", contract.Errorf(contract.ErrInvalidInput, "image must be PNG or JPEG.")
}

func (e *pixellabExecutor) pixellabSizedImage(ctx context.Context, token *models.RuntimeToken, value any, field, layout string) (map[string]any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an object.", field)
	}
	image, err := e.pixellabTransitImage(ctx, token, record["file"], field+".file")
	if err != nil {
		return nil, err
	}
	width, _, err := providers.ProviderOptionalNumber(record, "width")
	height, _, err2 := providers.ProviderOptionalNumber(record, "height")
	if err != nil || err2 != nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s.width and %s.height must be numbers.", field, field)
	}
	if layout == "flat" {
		return map[string]any{"image": image, "width": width, "height": height}, nil
	}
	out := map[string]any{"image": image, "size": map[string]any{"width": width, "height": height}}
	if usage := providers.ProviderOptionalString(record, "usageDescription"); usage != "" {
		out["usage_description"] = usage
	}
	return out, nil
}

func (e *pixellabExecutor) pixellabFrame(ctx context.Context, token *models.RuntimeToken, value any, field string) (map[string]any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an object.", field)
	}
	image, err := e.pixellabTransitImage(ctx, token, record["file"], field+".file")
	if err != nil {
		return nil, err
	}
	width, _, err := providers.ProviderOptionalNumber(record, "width")
	height, _, err2 := providers.ProviderOptionalNumber(record, "height")
	if err != nil || err2 != nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s.width and %s.height must be numbers.", field, field)
	}
	return map[string]any{
		"image": image,
		"size":  map[string]any{"width": width, "height": height},
	}, nil
}

func pixellabSkeletonFrames(value any) ([]any, error) {
	frames, ok := value.([]any)
	if !ok || len(frames) == 0 || len(frames) > pixellabMaxFrames {
		return nil, contract.Errorf(contract.ErrInvalidInput, "skeletonKeypoints must contain 1 to %d frames.", pixellabMaxFrames)
	}
	out := make([]any, 0, len(frames))
	for fi, frame := range frames {
		points, ok := frame.([]any)
		if !ok || len(points) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "skeletonKeypoints[%d] must contain at least one point.", fi)
		}
		parsed := make([]any, 0, len(points))
		for pi, point := range points {
			record, ok := point.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "skeletonKeypoints[%d][%d] must be an object.", fi, pi)
			}
			x, _, err := providers.ProviderOptionalNumber(record, "x")
			y, _, err2 := providers.ProviderOptionalNumber(record, "y")
			label, labelErr := providers.ProviderInputString(record, "label")
			if err != nil || err2 != nil || labelErr != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "skeletonKeypoints[%d][%d] is invalid.", fi, pi)
			}
			entry := map[string]any{"x": x, "y": y, "label": label}
			if z, ok, _ := providers.ProviderOptionalNumber(record, "zIndex"); ok {
				entry["z_index"] = z
			}
			parsed = append(parsed, entry)
		}
		out = append(out, parsed)
	}
	return out, nil
}

func pixellabSafeFileSegment(value string) string {
	var b strings.Builder
	for _, r := range value {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	out := b.String()
	if len(out) > 80 {
		out = out[:80]
	}
	if out == "" {
		return "export"
	}
	return out
}
func pixellabFileRecord(record *models.FileRecord, mimeType string) map[string]any {
	return map[string]any{
		"fileId":      strconv.FormatInt(record.ID, 10),
		"downloadUrl": "/v1/files/" + strconv.FormatInt(record.ID, 10),
		"sizeBytes":   record.Size,
		"name":        record.Filename,
		"mimeType":    mimeType,
	}
}

func (e *pixellabExecutor) pixellabShapeOutput(ctx context.Context, req contract.ExecuteRequest, record map[string]any, mode string) (any, error) {
	switch mode {
	case "job", "character_job", "object_job", "ui_asset_job":
		out, err := pixellabStartedJob(record)
		if err != nil {
			return nil, err
		}
		switch mode {
		case "character_job":
			out["characterId"] = record["character_id"]
		case "object_job":
			out["objectId"] = record["object_id"]
		case "object_job_1":
			out["objectId"] = record["object_id"]
			out["candidateFrameCount"] = record["n_frames"]
		case "ui_asset_job":
			out["uiAssetId"] = record["ui_asset_id"]
		}
		return out, nil
	case "background_job":
		status, err := pixellabJobStatus(record["status"])
		if err != nil {
			return nil, err
		}
		jobID, _ := record["id"].(string)
		createdAt, _ := record["created_at"].(string)
		lastResponse := pixellabMap(record["last_response"])
		var images []any
		if len(lastResponse) > 0 {
			var rawImages []any
			if items, ok := lastResponse["images"].([]any); ok {
				rawImages = items
			} else if lastResponse["image"] != nil {
				rawImages = []any{lastResponse["image"]}
			}
			stored, err := e.pixellabStoreImages(ctx, req.Token, rawImages, "pixellab-image")
			if err != nil {
				return nil, err
			}
			images = stored
		}
		result := map[string]any{}
		for key, value := range lastResponse {
			if key != "image" && key != "images" {
				result[key] = value
			}
		}
		out := map[string]any{"jobId": jobID, "status": status, "createdAt": createdAt, "images": pixellabNonNilSlice(images)}
		if len(images) > 0 {
			out["imageCount"] = len(images)
		}
		if len(result) > 0 {
			out["result"] = result
		}
		if status == "failed" {
			out["error"] = pixellabErrorMessage(lastResponse)
		}
		if usage := pixellabUsage(record["usage"]); usage != nil {
			out["usage"] = usage
		}
		return out, nil
	case "skeleton":
		items, ok := record["keypoints"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "PixelLab estimate-skeleton response is missing keypoints.")
		}
		keypoints := make([]any, 0, len(items))
		for _, item := range items {
			point := pixellabMap(item)
			keypoints = append(keypoints, map[string]any{
				"x":      point["x"],
				"y":      point["y"],
				"label":  point["label"],
				"zIndex": point["z_index"],
			})
		}
		return providers.ProviderCompactMap(map[string]any{"keypoints": keypoints, "usage": pixellabUsage(record["usage"])}), nil
	case "frames":
		frames, err := e.pixellabStoreImages(ctx, req.Token, pixellabAnySlice(record["images"]), "pixellab-frame")
		if err != nil {
			return nil, err
		}
		return providers.ProviderCompactMap(map[string]any{
			"frames":     frames,
			"frameCount": len(frames),
			"usage":      pixellabUsage(record["usage"]),
		}), nil
	case "image":
		stored, err := e.pixellabStoreImages(ctx, req.Token, []any{record["image"]}, "pixellab-image")
		if err != nil {
			return nil, err
		}
		return providers.ProviderCompactMap(map[string]any{"image": pixellabFirst(stored), "usage": pixellabUsage(record["usage"])}), nil
	case "pixen":
		stored, err := e.pixellabStoreImages(ctx, req.Token, []any{record["image"]}, "pixellab-pixen")
		if err != nil {
			return nil, err
		}
		return providers.ProviderCompactMap(map[string]any{
			"image":          pixellabFirst(stored),
			"enhancedPrompt": providers.ProviderNullableString(record["enhanced_prompt"]),
			"usage":          pixellabUsage(record["usage"]),
			"enhanceUsage":   pixellabUsage(record["enhance_usage"]),
		}), nil
	case "prompt":
		prompt, _ := record["enhanced_prompt"].(string)
		if prompt == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "PixelLab response is missing enhanced_prompt.")
		}
		return providers.ProviderCompactMap(map[string]any{"enhancedPrompt": prompt, "usage": pixellabUsage(record["usage"])}), nil
	case "balance":
		credits, subscription := pixellabMap(record["credits"]), pixellabMap(record["subscription"])
		status, _ := subscription["status"].(string)
		return map[string]any{
			"creditsUsd":           credits["usd"],
			"subscriptionStatus":   status,
			"subscriptionPlan":     providers.ProviderNullableString(subscription["plan"]),
			"generationsRemaining": subscription["generations"],
			"generationsTotal":     subscription["total"],
		}, nil
	case "character_animation":
		jobIDs := pixellabStringSlice(record["background_job_ids"])
		directions := pixellabStringSlice(record["directions"])
		status, err := pixellabJobStatus(record["status"])
		if err != nil {
			return nil, err
		}
		return providers.ProviderCompactMap(map[string]any{
			"jobIds":         jobIDs,
			"directions":     directions,
			"status":         status,
			"enhancedPrompt": providers.ProviderNullableString(record["enhanced_prompt"]),
			"enhanceUsage":   pixellabUsage(record["enhance_usage"]),
		}), nil
	case "object_animation":
		submissions, ok := record["submissions"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "PixelLab object animation response is missing submissions.")
		}
		out := make([]any, 0, len(submissions))
		for _, item := range submissions {
			entry := pixellabMap(item)
			out = append(out, providers.ProviderCompactMap(map[string]any{
				"direction":   entry["direction"],
				"status":      entry["status"],
				"jobId":       providers.ProviderNullableString(entry["background_job_id"]),
				"animationId": providers.ProviderNullableString(entry["animation_id"]),
			}))
		}
		return providers.ProviderCompactMap(map[string]any{
			"animationGroupId": record["animation_group_id"],
			"mode":             record["mode"],
			"frameCount":       record["frame_count"],
			"displayName":      providers.ProviderNullableString(record["display_name"]),
			"description":      record["description"],
			"objectId":         record["object_id"],
			"submissions":      out,
			"enhancedPrompt":   providers.ProviderNullableString(record["enhanced_prompt"]),
			"usage":            pixellabUsage(record["usage"]),
			"enhanceUsage":     pixellabUsage(record["enhance_usage"]),
		}), nil
	case "list_ui_assets":
		items, ok := record["ui_assets"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "PixelLab UI asset list is missing ui_assets.")
		}
		assets := make([]any, 0, len(items))
		for _, item := range items {
			assets = append(assets, pixellabNormalizeAsset(pixellabMap(item)))
		}
		return providers.ProviderCompactMap(map[string]any{"assets": assets, "total": record["total"], "usage": pixellabUsage(record["usage"])}), nil
	case "get_ui_asset":
		return map[string]any{"asset": pixellabNormalizeAsset(record)}, nil
	case "delete_ui_asset":
		return providers.ProviderCompactMap(map[string]any{"success": record["success"] == true, "usage": pixellabUsage(record["usage"])}), nil
	case "list_characters":
		items, ok := record["characters"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "PixelLab character list is missing characters.")
		}
		characters := make([]any, 0, len(items))
		for _, item := range items {
			characters = append(characters, pixellabNormalizeCharacter(pixellabMap(item)))
		}
		return providers.ProviderCompactMap(map[string]any{"characters": characters, "total": record["total"], "usage": pixellabUsage(record["usage"])}), nil
	case "get_character":
		return map[string]any{"character": pixellabNormalizeCharacter(record)}, nil
	case "delete_character":
		return providers.ProviderCompactMap(map[string]any{
			"success":           record["success"] == true,
			"characterId":       providers.ProviderNullableString(record["character_id"]),
			"filesDeleted":      providers.ProviderNullableNumber(record["files_deleted"]),
			"animationsDeleted": providers.ProviderNullableNumber(record["animations_deleted"]),
			"error":             providers.ProviderNullableString(record["error"]),
			"usage":             pixellabUsage(record["usage"]),
		}), nil
	case "list_objects":
		items, ok := record["objects"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "PixelLab object list is missing objects.")
		}
		objects := make([]any, 0, len(items))
		for _, item := range items {
			objects = append(objects, pixellabNormalizeObject(pixellabMap(item)))
		}
		return providers.ProviderCompactMap(map[string]any{"objects": objects, "total": record["total"], "usage": pixellabUsage(record["usage"])}), nil
	case "get_object":
		return map[string]any{"object": pixellabNormalizeObject(record)}, nil
	case "delete_object":
		return providers.ProviderCompactMap(map[string]any{
			"success":  record["success"] == true,
			"objectId": providers.ProviderNullableString(record["object_id"]),
			"error":    providers.ProviderNullableString(record["error"]),
			"usage":    pixellabUsage(record["usage"]),
		}), nil
	case "update_tags":
		tags := pixellabStringSlice(record["tags"])
		return providers.ProviderCompactMap(map[string]any{"tags": tags, "usage": pixellabUsage(record["usage"])}), nil
	case "select_frames":
		return providers.ProviderCompactMap(map[string]any{
			"createdObjectIds": pixellabStringSlice(record["created_object_ids"]),
			"usage":            pixellabUsage(record["usage"]),
		}), nil
	case "dismiss_review":
		return providers.ProviderCompactMap(map[string]any{"dismissed": true, "usage": pixellabUsage(record["usage"])}), nil
	default:
		return record, nil
	}
}

func (e *pixellabExecutor) pixellabStoreImages(ctx context.Context, token *models.RuntimeToken, raw []any, prefix string) ([]any, error) {
	if len(raw) == 0 {
		return []any{}, nil
	}
	if len(raw) > pixellabMaxFrames {
		return nil, contract.Errorf(contract.ErrProviderRequest, "PixelLab returned more than %d animation frames.", pixellabMaxFrames)
	}
	if e.uploadTransit == nil {
		return nil, contract.Errorf(contract.ErrPolicyDenied, "Transit file storage is not enabled.")
	}
	out := make([]any, 0, len(raw))
	for index, item := range raw {
		record := pixellabMap(item)
		encoded, _ := record["base64"].(string)
		data := encoded
		mimeType := "image/png"
		if strings.HasPrefix(encoded, "data:") {
			parts := strings.SplitN(encoded, ",", 2)
			if len(parts) == 2 {
				header := strings.TrimPrefix(parts[0], "data:")
				header = strings.TrimSuffix(header, ";base64")
				if header == "image/png" || header == "image/jpeg" || header == "image/jpg" {
					mimeType = header
				}
				data = parts[1]
			}
		}
		bytes, err := base64.StdEncoding.DecodeString(data)
		if err != nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "PixelLab response image %d has invalid base64.", index+1)
		}
		detected, _, err := pixellabDetectImage(bytes)
		if err != nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "PixelLab response image %d is not PNG or JPEG.", index+1)
		}
		if mimeType != "image/jpeg" && mimeType != "image/jpg" {
			mimeType = detected
		}
		extension := "png"
		if mimeType == "image/jpeg" || mimeType == "image/jpg" {
			extension = "jpg"
		}
		name := fmt.Sprintf("%s-%03d.%s", prefix, index+1, extension)
		stored, err := e.uploadTransit(ctx, token, name, bytes, mimeType)
		if err != nil {
			return nil, err
		}
		out = append(out, pixellabFileRecord(stored, mimeType))
	}
	return out, nil
}

func pixellabStartedJob(record map[string]any) (map[string]any, error) {
	jobID, _ := record["background_job_id"].(string)
	if jobID == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "PixelLab response is missing background_job_id.")
	}
	statusValue := record["status"]
	if statusValue == nil {
		statusValue = "processing"
	}
	status, err := pixellabJobStatus(statusValue)
	if err != nil {
		return nil, err
	}
	return providers.ProviderCompactMap(map[string]any{
		"jobId":          jobID,
		"status":         status,
		"enhancedPrompt": providers.ProviderNullableString(record["enhanced_prompt"]),
		"usage":          pixellabUsage(record["usage"]),
		"enhanceUsage":   pixellabUsage(record["enhance_usage"]),
	}), nil
}

func pixellabJobStatus(value any) (string, error) {
	status, _ := value.(string)
	switch status {
	case "queued", "processing", "completed", "failed":
		return status, nil
	default:
		return "", contract.Errorf(contract.ErrProviderRequest, "PixelLab returned unsupported job status: %s", status)
	}
}

func pixellabUsage(value any) map[string]any {
	record, ok := value.(map[string]any)
	if !ok {
		return nil
	}
	usd, hasUSD, _ := providers.ProviderOptionalNumber(record, "usd")
	generations, hasGenerations, _ := providers.ProviderOptionalNumber(record, "generations")
	kind, _ := record["type"].(string)
	if kind != "" && kind != "usd" && kind != "generations" {
		return nil
	}
	if kind == "" {
		if hasGenerations && !hasUSD {
			kind = "generations"
		} else {
			kind = "usd"
		}
	}
	out := map[string]any{"type": kind}
	if hasUSD {
		out["usd"] = usd
	}
	if hasGenerations {
		out["generations"] = generations
	}
	return out
}

func pixellabErrorMessage(record map[string]any) string {
	if detail, ok := record["detail"].(string); ok && detail != "" {
		return detail
	}
	if items, ok := record["detail"].([]any); ok {
		messages := make([]string, 0, len(items))
		for _, item := range items {
			if msg, ok := pixellabMap(item)["msg"].(string); ok && msg != "" {
				messages = append(messages, msg)
			}
		}
		if len(messages) > 0 {
			return strings.Join(messages, "; ")
		}
	}
	for _, key := range []string{"error", "message"} {
		if text, ok := record[key].(string); ok && text != "" {
			return text
		}
	}
	return ""
}

func pixellabNormalizeAsset(record map[string]any) map[string]any {
	return providers.ProviderCompactMap(map[string]any{
		"id":              record["id"],
		"name":            providers.ProviderNullableString(record["name"]),
		"prompt":          record["prompt"],
		"size":            pixellabNormalizeSize(record["size"]),
		"imageUrl":        providers.ProviderNullableString(record["image_url"]),
		"status":          providers.ProviderNullableString(record["status"]),
		"createdAt":       record["created_at"],
		"progressPercent": providers.ProviderNullableNumber(record["progress_percent"]),
		"etaSeconds":      providers.ProviderNullableNumber(record["eta_seconds"]),
	})
}

func pixellabNormalizeCharacter(record map[string]any) map[string]any {
	return providers.ProviderCompactMap(map[string]any{
		"id":             record["id"],
		"name":           record["name"],
		"prompt":         record["prompt"],
		"size":           pixellabNormalizeSize(record["size"]),
		"directions":     record["directions"],
		"createdAt":      record["created_at"],
		"animationCount": record["animation_count"],
		"templateId":     record["template_id"],
		"view":           providers.ProviderNullableString(record["view"]),
		"previewUrl":     providers.ProviderNullableString(record["preview_url"]),
		"tags":           pixellabIfStrings(record["tags"]),
		"groupId":        providers.ProviderNullableString(record["group_id"]),
		"rotationUrls":   providers.ProviderNullableObject(record["rotation_urls"]),
		"animations":     pixellabIfArray(record["animations"]),
	})
}

func pixellabNormalizeObject(record map[string]any) map[string]any {
	return providers.ProviderCompactMap(map[string]any{
		"id":              record["id"],
		"name":            providers.ProviderNullableString(record["name"]),
		"prompt":          record["prompt"],
		"size":            pixellabNormalizeSize(record["size"]),
		"directions":      record["directions"],
		"createdAt":       record["created_at"],
		"view":            providers.ProviderNullableString(record["view"]),
		"previewUrl":      providers.ProviderNullableString(record["preview_url"]),
		"rotationUrls":    providers.ProviderNullableObject(record["rotation_urls"]),
		"storageUrls":     providers.ProviderNullableObject(record["storage_urls"]),
		"frameUrls":       pixellabIfStrings(record["frame_urls"]),
		"styleSettings":   providers.ProviderNullableObject(record["style_settings"]),
		"tags":            pixellabIfStrings(record["tags"]),
		"status":          providers.ProviderNullableString(record["status"]),
		"groupId":         providers.ProviderNullableString(record["group_id"]),
		"progressPercent": providers.ProviderNullableNumber(record["progress_percent"]),
		"etaSeconds":      providers.ProviderNullableNumber(record["eta_seconds"]),
		"animations":      pixellabIfArray(record["animations"]),
	})
}

func pixellabNormalizeSize(value any) any {
	record, ok := value.(map[string]any)
	if !ok {
		return nil
	}
	return map[string]any{"width": record["width"], "height": record["height"]}
}

func pixellabMap(value any) map[string]any {
	record, _ := value.(map[string]any)
	return record
}

func pixellabAnySlice(value any) []any {
	items, _ := value.([]any)
	return items
}

func pixellabNonNilSlice(items []any) []any {
	if items == nil {
		return []any{}
	}
	return items
}

func pixellabFirst(items []any) any {
	if len(items) == 0 {
		return nil
	}
	return items[0]
}

func pixellabIfStrings(value any) []string {
	if value == nil {
		return nil
	}
	return pixellabStringSlice(value)
}

func pixellabIfArray(value any) []any {
	items, ok := value.([]any)
	if !ok {
		return nil
	}
	return items
}
