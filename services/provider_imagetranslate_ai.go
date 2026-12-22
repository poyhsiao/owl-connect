package services

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/models"
)

const (
	imagetranslateBaseURL        = "https://api.imagetranslate.ai"
	imagetranslatePath           = "/translate/image"
	imagetranslateMimeType       = "image/png"
	imagetranslateMaxSourceBytes = 20 << 20
	imagetranslateMaxResultBytes = 50 << 20
)

// imagetranslateExecutor translates text in a public image and delivers the
// rendered PNG through transit storage.
type imagetranslateExecutor struct {
	client  *http.Client
	baseURL string
	// maxBytes bounds the translated PNG. Transit storage is tighter than the
	// provider's 50 MB ceiling, so UploadTransit's limit still applies.
	maxBytes int
	// upload stores the translated PNG in transit storage; tests replace it.
	upload func(ctx context.Context, token *models.RuntimeToken, filename string, body []byte, mimeType string) (*models.FileRecord, error)
}

func newImageTranslateExecutor() *imagetranslateExecutor {
	return &imagetranslateExecutor{client: http.DefaultClient, baseURL: imagetranslateBaseURL, maxBytes: imagetranslateMaxResultBytes}
}

func (e *imagetranslateExecutor) Execute(ctx context.Context, req ExecuteRequest) (any, error) {
	if req.ActionID != "imagetranslate_ai.translate_image" {
		return nil, runtimeErr(ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := resolveAPIKey(req.Credentials, "ImageTranslate.AI", apiKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	imageURL, err := imagetranslateSourceURL(req.Input["imageUrl"])
	if err != nil {
		return nil, err
	}
	targetLanguage, err := providerInputString(req.Input, "targetLanguage")
	if err != nil {
		return nil, err
	}
	if strings.EqualFold(strings.TrimSpace(targetLanguage), "auto") {
		return nil, runtimeErr(ErrInvalidInput, "targetLanguage must be an explicit language code and cannot be auto.")
	}
	idempotencyKey, err := providerInputString(req.Input, "idempotencyKey")
	if err != nil {
		return nil, err
	}

	upload := e.upload
	if upload == nil {
		if req.Token == nil {
			return nil, runtimeErr(ErrPolicyDenied, "Transit file storage is not enabled.")
		}
		upload = func(ctx context.Context, token *models.RuntimeToken, filename string, body []byte, mimeType string) (*models.FileRecord, error) {
			return From(ctx).Files.UploadTransit(ctx, token, filename, body, mimeType)
		}
	}

	source, sourceMimeType, err := e.downloadSource(ctx, imageURL)
	if err != nil {
		return nil, err
	}

	sourceLanguage := providerOptionalString(req.Input, "sourceLanguage")
	if strings.TrimSpace(sourceLanguage) == "" {
		sourceLanguage = "auto"
	}
	body := map[string]any{
		"imageBase64":    "data:" + sourceMimeType + ";base64," + base64.StdEncoding.EncodeToString(source),
		"sourceLanguage": sourceLanguage,
		"targetLanguage": targetLanguage,
	}
	for _, name := range []string{"mode", "translator", "customPrompt"} {
		if value := providerOptionalString(req.Input, name); value != "" {
			body[name] = value
		}
	}

	raw, status, err := doProviderCall(ctx, e.client, providerCall{
		Method: http.MethodPost,
		URL:    e.baseURL + imagetranslatePath,
		Body:   body,
		Headers: map[string]string{
			auth.HeaderName:   auth.HeaderValue,
			"accept":          "application/json",
			"idempotency-key": idempotencyKey,
		},
	})
	if err != nil {
		return nil, providerRedactError(err, auth.HeaderValue)
	}

	payload := map[string]any{}
	if len(strings.TrimSpace(string(raw))) > 0 {
		if err := json.Unmarshal(raw, &payload); err != nil {
			if status < 200 || status >= 300 {
				payload = map[string]any{}
			} else {
				return nil, runtimeErr(ErrProviderRequest, "ImageTranslate.AI returned malformed JSON.")
			}
		}
	}
	if status < 200 || status >= 300 {
		message := providerRedactKey(imagetranslateErrorMessage(payload), auth.HeaderValue)
		return nil, providerStatusError(status, message)
	}

	return e.translateResult(ctx, payload, req.Token, upload)
}

// imagetranslateSourceURL validates the public image URL downloaded before
// translation.
func imagetranslateSourceURL(value any) (string, error) {
	text, ok := value.(string)
	if !ok || strings.TrimSpace(text) == "" {
		return "", runtimeErr(ErrInvalidInput, "imageUrl must be a non-empty string.")
	}
	text = strings.TrimSpace(text)
	parsed, err := url.Parse(text)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return "", runtimeErr(ErrInvalidInput, "imageUrl must be an absolute HTTP or HTTPS URL.")
	}

	return parsed.String(), nil
}

// downloadSource fetches the source image, detects its type from the bytes and
// bounds it to the provider's 20 MB input limit.
func (e *imagetranslateExecutor) downloadSource(ctx context.Context, imageURL string) ([]byte, string, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, imageURL, nil)
	if err != nil {
		return nil, "", runtimeErr(ErrInvalidInput, "imageUrl must be an absolute HTTP or HTTPS URL.")
	}
	request.Header.Set("accept", "image/jpeg, image/png, image/webp")
	request.Header.Set("user-agent", providerUserAgent)

	response, err := e.client.Do(request)
	if err != nil {
		return nil, "", runtimeErr(ErrProviderRequest, "Failed to download imageUrl: %s.", err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, "", runtimeErr(ErrInvalidInput, "imageUrl returned %d.", response.StatusCode)
	}

	raw, err := io.ReadAll(io.LimitReader(response.Body, imagetranslateMaxSourceBytes+1))
	if err != nil {
		return nil, "", runtimeErr(ErrProviderRequest, "Failed to download imageUrl: %s.", err)
	}
	if len(raw) > imagetranslateMaxSourceBytes {
		return nil, "", runtimeErr(ErrFileTooLarge, "imageUrl exceeded %d bytes.", imagetranslateMaxSourceBytes)
	}
	mimeType := imagetranslateImageMimeType(raw)
	if mimeType == "" {
		return nil, "", runtimeErr(ErrInvalidInput, "imageUrl must return a JPG, PNG, or WebP image.")
	}

	return raw, mimeType, nil
}

func imagetranslateImageMimeType(body []byte) string {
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

func (e *imagetranslateExecutor) translateResult(
	ctx context.Context,
	payload map[string]any,
	token *models.RuntimeToken,
	upload func(ctx context.Context, token *models.RuntimeToken, filename string, body []byte, mimeType string) (*models.FileRecord, error),
) (map[string]any, error) {
	resultImage, _ := payload["resultImage"].(string)
	const prefix = "data:image/png;base64,"
	if !strings.HasPrefix(resultImage, prefix) {
		return nil, runtimeErr(ErrProviderRequest, "ImageTranslate.AI returned an invalid PNG data URL.")
	}
	pngBytes, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(resultImage, prefix))
	if err != nil {
		return nil, runtimeErr(ErrProviderRequest, "ImageTranslate.AI returned an invalid PNG data URL.")
	}
	if len(pngBytes) == 0 {
		return nil, runtimeErr(ErrProviderRequest, "ImageTranslate.AI returned an empty PNG.")
	}
	limit := e.maxBytes
	if limit <= 0 || limit > MaxFileBytes {
		limit = MaxFileBytes
	}
	if len(pngBytes) > limit {
		return nil, runtimeErr(ErrFileTooLarge, "ImageTranslate.AI translated image exceeded %d bytes.", limit)
	}

	recordID, ok := payload["recordId"].(string)
	if !ok || strings.TrimSpace(recordID) == "" {
		return nil, runtimeErr(ErrProviderRequest, "ImageTranslate.AI response is missing recordId.")
	}
	remainingCredit, ok := imagetranslateRemainingCredit(payload["remainingCredit"])
	if !ok {
		return nil, runtimeErr(ErrProviderRequest, "ImageTranslate.AI response is missing remainingCredit.")
	}

	record, err := upload(ctx, token, "imagetranslate-result.png", pngBytes, imagetranslateMimeType)
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"recordId":        recordID,
		"remainingCredit": remainingCredit,
		"file": map[string]any{
			"name":        record.Filename,
			"mimeType":    imagetranslateMimeType,
			"fileId":      strconv.FormatInt(record.ID, 10),
			"downloadUrl": "/v1/files/" + strconv.FormatInt(record.ID, 10),
			"sizeBytes":   record.Size,
		},
	}, nil
}

func imagetranslateRemainingCredit(value any) (int64, bool) {
	switch number := value.(type) {
	case float64:
		if number < 0 || number != math.Trunc(number) {
			return 0, false
		}
		return int64(number), true
	case json.Number:
		parsed, err := number.Int64()
		if err != nil || parsed < 0 {
			return 0, false
		}
		return parsed, true
	case int64:
		if number < 0 {
			return 0, false
		}
		return number, true
	default:
		return 0, false
	}
}

// imagetranslateErrorMessage prefers the provider's own message for an error
// response.
func imagetranslateErrorMessage(payload map[string]any) string {
	for _, name := range []string{"message", "error"} {
		if text, ok := payload[name].(string); ok && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text)
		}
	}

	return ""
}
