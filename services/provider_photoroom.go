package services

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/models"
	"app/services/contract"
)

const photoroomBaseURL = "https://image-api.photoroom.com"

const photoroomAIShadowsModelVersion = "2026-04-15"

var photoroomShadowModeByStyle = map[string]string{
	"auto": "ai.auto-with-overrides",
	"soft": "ai.preset-soft",
	"hard": "ai.preset-hard",
}

// photoroomExecutor implements the Photoroom product image edit action.
type photoroomExecutor struct {
	client  *http.Client
	baseURL string
	// upload stores the edited image in transit storage; tests replace it.
	upload func(ctx context.Context, token *models.RuntimeToken, filename string, body []byte, mimeType string) (*models.FileRecord, error)
}

func newPhotoroomExecutor() *photoroomExecutor {
	return &photoroomExecutor{client: http.DefaultClient, baseURL: photoroomBaseURL}
}

func (e *photoroomExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if req.ActionID != "photoroom.edit_product_image" {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := resolveAPIKey(req.Credentials, "Photoroom", apiKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}
	target, err := photoroomEditURL(e.baseURL, req.Input)
	if err != nil {
		return nil, err
	}
	accept := "image/png, image/jpeg, image/webp, application/json"
	headers := map[string]string{auth.HeaderName: auth.HeaderValue, "accept": accept}
	if _, ok := req.Input["shadowStyle"]; ok {
		headers["pr-ai-shadows-model-version"] = photoroomAIShadowsModelVersion
	}

	raw, status, err := doProviderCall(ctx, e.client, providerCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: headers,
	})
	if err != nil {
		return nil, providerRedactError(err, auth.HeaderValue)
	}
	if status < 200 || status >= 300 {
		return nil, photoroomStatusError(status, providerRedactKey(photoroomErrorMessage(raw, status), auth.HeaderValue))
	}
	if len(raw) == 0 {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Photoroom response did not include edited image bytes.")
	}
	mimeType := photoroomImageMimeType(raw)
	if mimeType == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Photoroom response was not a supported PNG, JPEG, or WebP image.")
	}

	upload := e.upload
	if upload == nil {
		if req.Token == nil {
			return nil, contract.Errorf(contract.ErrPolicyDenied, "Transit file storage is not enabled.")
		}
		upload = func(ctx context.Context, token *models.RuntimeToken, filename string, body []byte, mimeType string) (*models.FileRecord, error) {
			return From(ctx).Files.UploadTransit(ctx, token, filename, body, mimeType)
		}
	}

	name := "photoroom-product-image." + photoroomImageExtension(mimeType)
	record, err := upload(ctx, req.Token, name, raw, mimeType)
	if err != nil {
		return nil, err
	}

	_, hasLighting := req.Input["lightingMode"]
	_, hasTextRemoval := req.Input["textRemovalMode"]
	_, hasBeautify := req.Input["beautifyMode"]

	return map[string]any{
		"file": map[string]any{
			"fileId":      strconv.FormatInt(record.ID, 10),
			"downloadUrl": "/v1/files/" + strconv.FormatInt(record.ID, 10),
			"sizeBytes":   record.Size,
			"name":        record.Filename,
			"mimeType":    mimeType,
		},
		"humanReviewRecommended": hasLighting || hasTextRemoval || hasBeautify,
	}, nil
}

func photoroomEditURL(baseURL string, input map[string]any) (string, error) {
	values := url.Values{}
	imageURL, err := photoroomRequiredTrimmed(input["imageUrl"], "imageUrl")
	if err != nil {
		return "", err
	}
	values.Set("imageUrl", imageURL)

	background, ok := input["background"].(map[string]any)
	if !ok {
		return "", contract.Errorf(contract.ErrInvalidInput, "background is required.")
	}
	backgroundType, ok := background["type"].(string)
	if !ok {
		return "", contract.Errorf(contract.ErrInvalidInput, "background.type is required.")
	}
	switch backgroundType {
	case "keep":
		values.Set("removeBackground", "false")
		photoroomSetString(values, "background.blur.mode", background["blurMode"])
		photoroomSetNumber(values, "background.blur.radius", background["blurRadius"])
	case "color":
		values.Set("removeBackground", "true")
		color, err := photoroomRequiredTrimmed(background["color"], "background.color")
		if err != nil {
			return "", err
		}
		values.Set("background.color", color)
	case "image":
		values.Set("removeBackground", "true")
		image, err := photoroomRequiredTrimmed(background["imageUrl"], "background.imageUrl")
		if err != nil {
			return "", err
		}
		values.Set("background.imageUrl", image)
		photoroomSetString(values, "background.scaling", background["scaling"])
	case "ai":
		values.Set("removeBackground", "true")
		prompt, err := photoroomRequiredTrimmed(background["prompt"], "background.prompt")
		if err != nil {
			return "", err
		}
		values.Set("background.prompt", prompt)
		photoroomSetNumber(values, "background.seed", background["seed"])
		photoroomSetString(values, "background.expandPrompt.mode", background["expandPromptMode"])
	default:
		return "", contract.Errorf(contract.ErrInvalidInput, "unsupported photoroom background type: %s", backgroundType)
	}

	if shadowStyle, ok := input["shadowStyle"].(string); ok {
		shadowMode, ok := photoroomShadowModeByStyle[shadowStyle]
		if !ok {
			return "", contract.Errorf(contract.ErrInvalidInput, "unsupported photoroom shadow style: %s", shadowStyle)
		}
		values.Set("shadow.mode", shadowMode)
	}
	photoroomSetString(values, "lighting.mode", input["lightingMode"])
	photoroomSetString(values, "textRemoval.mode", input["textRemovalMode"])
	photoroomSetString(values, "beautify.mode", input["beautifyMode"])
	photoroomSetNumber(values, "beautify.seed", input["beautifySeed"])

	if outline, ok := input["outline"].(map[string]any); ok {
		color, err := photoroomRequiredTrimmed(outline["color"], "outline.color")
		if err != nil {
			return "", err
		}
		values.Set("outline.color", color)
		photoroomSetNumber(values, "outline.width", outline["width"])
		photoroomSetNumber(values, "outline.blurRadius", outline["blurRadius"])
	}
	if canvas, ok := input["canvas"].(map[string]any); ok {
		width, widthOK := canvas["width"].(float64)
		height, heightOK := canvas["height"].(float64)
		if widthOK && heightOK {
			values.Set("outputSize", fmt.Sprintf("%sx%s", photoroomNumber(width), photoroomNumber(height)))
		}
		photoroomSetNumber(values, "padding", canvas["padding"])
		photoroomSetString(values, "scaling", canvas["scaling"])
		photoroomSetString(values, "horizontalAlignment", canvas["horizontalAlignment"])
		photoroomSetString(values, "verticalAlignment", canvas["verticalAlignment"])
	}
	photoroomSetString(values, "export.format", input["outputFormat"])
	photoroomSetNumber(values, "export.dpi", input["outputDpi"])

	return strings.TrimRight(baseURL, "/") + "/v2/edit?" + values.Encode(), nil
}

func photoroomRequiredTrimmed(value any, field string) (string, error) {
	text, ok := value.(string)
	if !ok || strings.TrimSpace(text) == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s is required.", field)
	}

	return strings.TrimSpace(text), nil
}

func photoroomSetString(values url.Values, name string, value any) {
	if text, ok := value.(string); ok {
		values.Set(name, text)
	}
}

func photoroomSetNumber(values url.Values, name string, value any) {
	if number, ok := value.(float64); ok {
		values.Set(name, photoroomNumber(number))
	}
}

func photoroomNumber(number float64) string {
	return strconv.FormatFloat(number, 'f', -1, 64)
}

func photoroomStatusError(status int, message string) error {
	switch {
	case status == http.StatusTooManyRequests:
		return providerStatusError(status, message)
	case status == http.StatusPaymentRequired:
		return providerStatusError(http.StatusBadGateway, message)
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return providerStatusError(http.StatusBadGateway, message)
	case status >= 400 && status < 500:
		return providerStatusError(http.StatusBadRequest, message)
	default:
		return providerStatusError(http.StatusBadGateway, message)
	}
}

func photoroomErrorMessage(raw []byte, status int) string {
	payload, err := providerJSONValue(raw)
	if err == nil {
		if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text)
		}
		if record, ok := payload.(map[string]any); ok {
			if object, ok := record["error"].(map[string]any); ok {
				for _, name := range []string{"message", "detail"} {
					if text, ok := object[name].(string); ok && text != "" {
						return text
					}
				}
			}
			for _, name := range []string{"message", "error"} {
				if text, ok := record[name].(string); ok && text != "" {
					return text
				}
			}
		}
	}

	return fmt.Sprintf("Photoroom request failed with status %d", status)
}

func photoroomImageMimeType(body []byte) string {
	switch {
	case photoroomStartsWith(body, []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a}):
		return "image/png"
	case photoroomStartsWith(body, []byte{0xff, 0xd8, 0xff}):
		return "image/jpeg"
	case photoroomStartsWith(body, []byte{0x52, 0x49, 0x46, 0x46}) && len(body) >= 12 &&
		body[8] == 0x57 && body[9] == 0x45 && body[10] == 0x42 && body[11] == 0x50:
		return "image/webp"
	default:
		return ""
	}
}

func photoroomStartsWith(body, signature []byte) bool {
	if len(body) < len(signature) {
		return false
	}
	for index, value := range signature {
		if body[index] != value {
			return false
		}
	}

	return true
}

func photoroomImageExtension(mimeType string) string {
	switch mimeType {
	case "image/png":
		return "png"
	case "image/jpeg":
		return "jpg"
	default:
		return "webp"
	}
}
