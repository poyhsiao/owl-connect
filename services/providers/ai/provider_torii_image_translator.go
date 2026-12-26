package ai

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	toriiImageTranslatorBaseURL          = "https://api.toriitranslate.com"
	toriiImageTranslatorMaxSourceBytes   = 50 << 20
	toriiImageTranslatorMaxResponseBytes = 70 << 20
	toriiImageTranslatorPNGPrefix        = "data:image/png;base64,"
)

type toriiImageTranslatorExecutor struct {
	client              *http.Client
	baseURL             string
	upload              providers.TransitUploader
	AllowPrivateNetwork bool
}

func NewToriiImageTranslatorExecutor(upload providers.TransitUploader) *toriiImageTranslatorExecutor {
	return &toriiImageTranslatorExecutor{
		client:              http.DefaultClient,
		baseURL:             toriiImageTranslatorBaseURL,
		upload:              upload,
		AllowPrivateNetwork: providers.AllowPrivateNetwork(),
	}
}

func (e *toriiImageTranslatorExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Torii Image Translator", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}

	switch req.ActionID {
	case "torii_image_translator.get_credits":
		return e.getCredits(ctx, auth, secret)
	case "torii_image_translator.translate_image":
		return e.translateImage(ctx, req, input, auth, secret)
	case "torii_image_translator.extract_text":
		return e.extractText(ctx, input, auth, secret)
	case "torii_image_translator.inpaint_image":
		return e.inpaintImage(ctx, req, input, auth, secret)
	case "torii_image_translator.typeset_image":
		return e.typesetImage(ctx, req, input, auth, secret)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *toriiImageTranslatorExecutor) translateImage(ctx context.Context, req contract.ExecuteRequest, input map[string]any, auth providers.APIKeyAuth, secret string) (any, error) {
	imageURL, err := providers.ProviderInputString(input, "imageUrl")
	if err != nil {
		return nil, err
	}
	targetLanguage, err := providers.ProviderInputString(input, "targetLanguage")
	if err != nil {
		return nil, err
	}
	source, err := e.downloadSource(ctx, imageURL, "imageUrl")
	if err != nil {
		return nil, err
	}
	parts := []providers.MultipartPart{toriiImagePart("file", source)}
	parts = append(parts, toriiField("target_lang", targetLanguage))
	parts = append(parts, toriiField("translator", toriiString(input, "translator", "gemini-3.1-flash-lite")))
	parts = append(parts, toriiField("font", toriiString(input, "font", "noto")))
	toriiOptionalField(&parts, input, "textAlign", "text_align")
	toriiOptionalField(&parts, input, "strokeDisabled", "stroke_disabled")
	toriiOptionalField(&parts, input, "minFontSize", "min_font_size")
	toriiOptionalField(&parts, input, "bubblesOnly", "bubbles_only")
	toriiOptionalField(&parts, input, "customPrompt", "custom_prompt")
	toriiOptionalField(&parts, input, "context", "context")

	response, err := e.requestMultipart(ctx, "/api/upload", &providers.MultipartBody{Parts: parts}, auth, secret)
	if err != nil {
		return nil, err
	}
	payload, ok := response.payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Torii translation response must be an object.")
	}
	text, ok := payload["text"].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Torii translation response did not include text regions.")
	}
	for _, item := range text {
		if _, ok := item.(map[string]any); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Torii translation text region must be an object.")
		}
	}
	file, err := e.storePNG(ctx, req, payload["image"], "torii-translated.png")
	if err != nil {
		return nil, err
	}
	out := map[string]any{"translatedImage": file, "textRegions": text}
	if contextText, ok := payload["context"].(string); ok && contextText != "" {
		out["context"] = contextText
	}
	if response.creditsRemaining != nil {
		out["creditsRemaining"] = *response.creditsRemaining
	}
	return out, nil
}

func (e *toriiImageTranslatorExecutor) extractText(ctx context.Context, input map[string]any, auth providers.APIKeyAuth, secret string) (any, error) {
	imageURL, err := providers.ProviderInputString(input, "imageUrl")
	if err != nil {
		return nil, err
	}
	source, err := e.downloadSource(ctx, imageURL, "imageUrl")
	if err != nil {
		return nil, err
	}
	response, err := e.requestMultipart(ctx, "/api/ocr", &providers.MultipartBody{
		Parts: []providers.MultipartPart{toriiImagePart("file", source)},
	}, auth, secret)
	if err != nil {
		return nil, err
	}
	paragraphs, ok := response.payload.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Torii OCR response was not an array.")
	}
	for _, item := range paragraphs {
		if _, ok := item.(map[string]any); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Torii OCR paragraph must be an object.")
		}
	}
	out := map[string]any{"paragraphs": paragraphs}
	if response.creditsRemaining != nil {
		out["creditsRemaining"] = *response.creditsRemaining
	}
	return out, nil
}

func (e *toriiImageTranslatorExecutor) inpaintImage(ctx context.Context, req contract.ExecuteRequest, input map[string]any, auth providers.APIKeyAuth, secret string) (any, error) {
	imageURL, err := providers.ProviderInputString(input, "imageUrl")
	if err != nil {
		return nil, err
	}
	maskURL, err := providers.ProviderInputString(input, "maskUrl")
	if err != nil {
		return nil, err
	}
	source, err := e.downloadSource(ctx, imageURL, "imageUrl")
	if err != nil {
		return nil, err
	}
	mask, err := e.downloadSource(ctx, maskURL, "maskUrl")
	if err != nil {
		return nil, err
	}
	response, err := e.requestMultipart(ctx, "/api/inpaint", &providers.MultipartBody{
		Parts: []providers.MultipartPart{toriiImagePart("image", source), toriiImagePart("mask", mask)},
	}, auth, secret)
	if err != nil {
		return nil, err
	}
	payload, ok := response.payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Torii inpaint response must be an object.")
	}
	return e.imageResult(ctx, req, payload, "torii-inpainted.png", response.creditsRemaining)
}

func (e *toriiImageTranslatorExecutor) typesetImage(ctx context.Context, req contract.ExecuteRequest, input map[string]any, auth providers.APIKeyAuth, secret string) (any, error) {
	imageURL, err := providers.ProviderInputString(input, "imageUrl")
	if err != nil {
		return nil, err
	}
	boxes, ok := input["textBoxes"].([]any)
	if !ok || len(boxes) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "textBoxes must be a non-empty array of objects.")
	}
	normalized := make([]any, 0, len(boxes))
	for _, item := range boxes {
		box, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "textBoxes must contain objects.")
		}
		normalized = append(normalized, toriiNormalizeTextBox(box))
	}
	encoded, err := json.Marshal(normalized)
	if err != nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "textBoxes could not be encoded.")
	}
	source, err := e.downloadSource(ctx, imageURL, "imageUrl")
	if err != nil {
		return nil, err
	}
	parts := []providers.MultipartPart{toriiImagePart("file", source), toriiField("text_boxes", string(encoded))}
	parts = append(parts, toriiField("font", toriiString(input, "font", "noto")))
	toriiOptionalField(&parts, input, "minFontSize", "min_font_size")
	toriiOptionalField(&parts, input, "strokeDisabled", "stroke_disabled")
	response, err := e.requestMultipart(ctx, "/api/typeset", &providers.MultipartBody{Parts: parts}, auth, secret)
	if err != nil {
		return nil, err
	}
	payload, ok := response.payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Torii typeset response must be an object.")
	}
	return e.imageResult(ctx, req, payload, "torii-typeset.png", response.creditsRemaining)
}

func (e *toriiImageTranslatorExecutor) getCredits(ctx context.Context, auth providers.APIKeyAuth, secret string) (any, error) {
	response, err := e.requestMultipart(ctx, "/api/credits", nil, auth, secret)
	if err != nil {
		return nil, err
	}
	payload, ok := response.payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Torii credits response must be an object.")
	}
	credits := response.creditsRemaining
	if value, ok := payload["credits"].(float64); ok && value >= 0 {
		credits = &value
	}
	if credits == nil || *credits < 0 {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Torii credits response did not include a valid balance.")
	}
	return map[string]any{"credits": *credits}, nil
}

func (e *toriiImageTranslatorExecutor) imageResult(ctx context.Context, req contract.ExecuteRequest, payload map[string]any, name string, credits *float64) (any, error) {
	file, err := e.storePNG(ctx, req, payload["image"], name)
	if err != nil {
		return nil, err
	}
	out := map[string]any{"image": file}
	if credits != nil {
		out["creditsRemaining"] = *credits
	}
	return out, nil
}

func (e *toriiImageTranslatorExecutor) storePNG(ctx context.Context, req contract.ExecuteRequest, value any, name string) (any, error) {
	if e.upload == nil {
		return nil, contract.Errorf(contract.ErrPolicyDenied, "Transit file storage is not enabled.")
	}
	dataURL, ok := value.(string)
	if !ok || !strings.HasPrefix(dataURL, toriiImageTranslatorPNGPrefix) {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Torii returned an invalid PNG data URL.")
	}
	bytes, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(dataURL, toriiImageTranslatorPNGPrefix))
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Torii returned invalid PNG base64.")
	}
	record, err := e.upload(ctx, req.Token, name, bytes, "image/png")
	if err != nil {
		return nil, err
	}
	id := strconv.FormatInt(record.ID, 10)
	return map[string]any{
		"fileId":      id,
		"downloadUrl": "/v1/files/" + id,
		"sizeBytes":   record.Size,
		"name":        record.Filename,
		"mimeType":    "image/png",
	}, nil
}

type toriiImageTranslatorResponse struct {
	payload          any
	creditsRemaining *float64
}

func (e *toriiImageTranslatorExecutor) requestMultipart(ctx context.Context, path string, body *providers.MultipartBody, auth providers.APIKeyAuth, secret string) (toriiImageTranslatorResponse, error) {
	method := http.MethodGet
	if body != nil {
		method = http.MethodPost
	}
	headers := map[string]string{"accept": "application/json"}
	if auth.HeaderName != "" {
		headers[auth.HeaderName] = auth.HeaderValue
	}
	var responseHeader http.Header
	call := providers.ProviderCall{
		Method:           method,
		URL:              strings.TrimRight(e.baseURL, "/") + path,
		Headers:          headers,
		ResponseHeader:   &responseHeader,
		MaxResponseBytes: toriiImageTranslatorMaxResponseBytes,
	}
	if body != nil {
		call.Multipart = body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return toriiImageTranslatorResponse{}, providers.ProviderRedactError(err, secret)
	}
	var payload any
	if len(strings.TrimSpace(string(raw))) > 0 {
		if err := json.Unmarshal(raw, &payload); err != nil {
			return toriiImageTranslatorResponse{}, providers.ProviderRedactError(
				contract.Errorf(contract.ErrProviderRequest, "Torii returned malformed JSON."), secret)
		}
	}
	if status < 200 || status >= 300 {
		return toriiImageTranslatorResponse{}, providers.ProviderRedactError(toriiImageTranslatorStatusError(status, payload), secret)
	}
	var credits *float64
	if value, err := strconv.ParseFloat(responseHeader.Get("credits"), 64); err == nil {
		credits = &value
	}
	if value, ok := payload.(map[string]any); ok && value["success"] == false {
		return toriiImageTranslatorResponse{}, providers.ProviderRedactError(toriiImageTranslatorStatusError(status, payload), secret)
	}
	return toriiImageTranslatorResponse{payload: payload, creditsRemaining: credits}, nil
}

func toriiImageTranslatorStatusError(status int, payload any) error {
	message := "Torii request failed with HTTP " + strconv.Itoa(status)
	if record, ok := payload.(map[string]any); ok {
		for _, key := range []string{"message", "error"} {
			if text, ok := record[key].(string); ok && text != "" {
				message = text
			}
		}
	}
	if status == http.StatusTooManyRequests {
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(http.StatusBadGateway, message)
}

func (e *toriiImageTranslatorExecutor) downloadSource(ctx context.Context, rawURL, fieldName string) (toriiSourceImage, error) {
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return toriiSourceImage{}, contract.Errorf(contract.ErrInvalidInput, "%s must be an absolute http(s) URL.", fieldName)
	}
	if !e.AllowPrivateNetwork {
		if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
			return toriiSourceImage{}, contract.Errorf(contract.ErrInvalidInput, "%s must not target a private address.", fieldName)
		}
	}
	client := *e.client
	if !e.AllowPrivateNetwork {
		client.CheckRedirect = func(request *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return contract.Errorf(contract.ErrProviderRequest, "%s stopped after 10 redirects.", fieldName)
			}
			return providers.CheckPublicProviderTarget(request.URL.Hostname())
		}
	}
	raw, status, err := providers.DoProviderCall(ctx, &client, providers.ProviderCall{
		Method:           http.MethodGet,
		URL:              parsed.String(),
		Headers:          map[string]string{"accept": "image/jpeg, image/png, image/webp"},
		MaxResponseBytes: toriiImageTranslatorMaxSourceBytes,
	})
	if err != nil {
		return toriiSourceImage{}, err
	}
	if status < 200 || status >= 300 {
		return toriiSourceImage{}, contract.Errorf(contract.ErrInvalidInput, "%s returned %d.", fieldName, status)
	}
	mimeType := toriiImageMimeType(raw)
	if mimeType == "" {
		return toriiSourceImage{}, contract.Errorf(contract.ErrInvalidInput, "%s must return a JPG, PNG, or WebP image.", fieldName)
	}
	return toriiSourceImage{content: raw, mimeType: mimeType, name: fieldName + "." + strings.TrimPrefix(mimeType, "image/")}, nil
}

type toriiSourceImage struct {
	content  []byte
	mimeType string
	name     string
}

func toriiImageMimeType(body []byte) string {
	switch {
	case len(body) >= 2 && body[0] == 0xff && body[1] == 0xd8:
		return "image/jpeg"
	case len(body) >= 4 && body[0] == 0x89 && body[1] == 0x50 && body[2] == 0x4e && body[3] == 0x47:
		return "image/png"
	case len(body) >= 12 && string(body[0:4]) == "RIFF" && string(body[8:12]) == "WEBP":
		return "image/webp"
	default:
		return ""
	}
}

func toriiImagePart(name string, image toriiSourceImage) providers.MultipartPart {
	return providers.MultipartPart{Name: name, FileName: image.name, ContentType: image.mimeType, Content: image.content}
}

func toriiField(name, value string) providers.MultipartPart {
	return providers.MultipartPart{Name: name, Content: []byte(value)}
}

func toriiOptionalField(parts *[]providers.MultipartPart, input map[string]any, inputKey, field string) {
	value, ok := input[inputKey]
	if !ok || value == nil {
		return
	}
	*parts = append(*parts, toriiField(field, providers.ProviderQueryString(value)))
}

func toriiString(input map[string]any, key, fallback string) string {
	if value := providers.ProviderOptionalString(input, key); value != "" {
		return value
	}
	return fallback
}

func toriiNormalizeTextBox(box map[string]any) map[string]any {
	out := map[string]any{}
	if value, ok := box["polygon"]; ok {
		out["polygon"] = value
	}
	for inputKey, outputKey := range map[string]string{
		"textColor": "text_color", "strokeColor": "stroke_color",
		"sourceLanguage": "source_lang", "fontSize": "fontsize",
	} {
		if value, ok := box[inputKey]; ok && value != nil {
			out[outputKey] = value
		}
	}
	for _, key := range []string{"x", "y", "width", "height", "text", "alignment", "direction", "angle"} {
		if value, ok := box[key]; ok && value != nil {
			out[key] = value
		}
	}
	return out
}
