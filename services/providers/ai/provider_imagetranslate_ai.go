package ai

import (
	"app/services/contract"
	"app/services/providers"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"app/models"
)

const (
	imagetranslateBaseURL        = "https://api.imagetranslate.ai"
	imagetranslatePath           = "/translate/image"
	imagetranslateMimeType       = "image/png"
	imagetranslateMaxSourceBytes = 20 << 20
	// The shared provider response cap and transit storage both stop at 10 MiB,
	// so the provider's larger rendered-PNG ceiling is unreachable.
	imagetranslateMaxResultBytes = 10 << 20
	imagetranslateRequestTimeout = 60 * time.Second
)

// imagetranslateExecutor translates text in a public image and delivers the
// rendered PNG through transit storage.
type imagetranslateExecutor struct {
	client              *http.Client
	baseURL             string
	allowPrivateNetwork bool
	// maxBytes bounds the translated PNG to the reachable response/transit
	// limit; the provider's own ceiling is larger.
	maxBytes int
	// upload stores the translated PNG in transit storage; tests replace it.
	upload func(ctx context.Context, token *models.RuntimeToken, filename string, body []byte, mimeType string) (*models.FileRecord, error)
}

func NewImageTranslateExecutor(upload providers.TransitUploader) *imagetranslateExecutor {
	return &imagetranslateExecutor{
		client:              http.DefaultClient,
		baseURL:             imagetranslateBaseURL,
		allowPrivateNetwork: providers.AllowPrivateNetwork(),
		maxBytes:            imagetranslateMaxResultBytes,
	}
}

func (e *imagetranslateExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if req.ActionID != "imagetranslate_ai.translate_image" {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "ImageTranslate.AI", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	imageURL, err := imagetranslateSourceURL(req.Input["imageUrl"])
	if err != nil {
		return nil, err
	}
	targetLanguage, err := providers.ProviderInputString(req.Input, "targetLanguage")
	if err != nil {
		return nil, err
	}
	if strings.EqualFold(strings.TrimSpace(targetLanguage), "auto") {
		return nil, contract.Errorf(contract.ErrInvalidInput, "targetLanguage must be an explicit language code and cannot be auto.")
	}
	idempotencyKey, err := providers.ProviderInputString(req.Input, "idempotencyKey")
	if err != nil {
		return nil, err
	}

	upload := e.upload
	if upload == nil {
		return nil, contract.Errorf(contract.ErrPolicyDenied, "Transit file storage is not enabled.")
	}

	source, sourceMimeType, err := e.downloadSource(ctx, imageURL)
	if err != nil {
		return nil, err
	}

	sourceLanguage := providers.ProviderOptionalString(req.Input, "sourceLanguage")
	if strings.TrimSpace(sourceLanguage) == "" {
		sourceLanguage = "auto"
	}
	body := map[string]any{
		"imageBase64":    "data:" + sourceMimeType + ";base64," + base64.StdEncoding.EncodeToString(source),
		"sourceLanguage": sourceLanguage,
		"targetLanguage": targetLanguage,
	}
	for _, name := range []string{"mode", "translator", "customPrompt"} {
		if value := providers.ProviderOptionalString(req.Input, name); value != "" {
			body[name] = value
		}
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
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
		return nil, providers.ProviderRedactError(err, auth.HeaderValue)
	}

	payload := map[string]any{}
	if len(strings.TrimSpace(string(raw))) > 0 {
		if err := json.Unmarshal(raw, &payload); err != nil {
			if status < 200 || status >= 300 {
				payload = map[string]any{}
			} else {
				return nil, contract.Errorf(contract.ErrProviderRequest, "ImageTranslate.AI returned malformed JSON.")
			}
		}
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderRedactKey(imagetranslateErrorMessage(payload), auth.HeaderValue)
		return nil, providers.ProviderStatusError(status, message)
	}

	return e.translateResult(ctx, payload, req.Token, upload)
}

// imagetranslateSourceURL validates the public image URL downloaded before
// translation.
func imagetranslateSourceURL(value any) (string, error) {
	text, ok := value.(string)
	if !ok || strings.TrimSpace(text) == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "imageUrl must be a non-empty string.")
	}
	text = strings.TrimSpace(text)
	parsed, err := url.Parse(text)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return "", contract.Errorf(contract.ErrInvalidInput, "imageUrl must be an absolute HTTP or HTTPS URL.")
	}

	return parsed.String(), nil
}

// downloadSource fetches the source image, detects its type from the bytes and
// bounds it to the provider's 20 MB input limit.
func (e *imagetranslateExecutor) downloadSource(ctx context.Context, imageURL string) ([]byte, string, error) {
	parsed, err := url.Parse(imageURL)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return nil, "", contract.Errorf(contract.ErrInvalidInput, "imageUrl must be an absolute HTTP or HTTPS URL.")
	}
	if !e.allowPrivateNetwork {
		if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
			return nil, "", contract.Errorf(contract.ErrInvalidInput, "imageUrl must not target a private address.")
		}
	}

	client := *e.client
	previousRedirect := client.CheckRedirect
	client.CheckRedirect = func(request *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return errors.New("stopped after 10 redirects")
		}
		if previousRedirect != nil {
			if err := previousRedirect(request, via); err != nil {
				return err
			}
		}
		if e.allowPrivateNetwork {
			return nil
		}

		return providers.CheckPublicProviderTarget(request.URL.Hostname())
	}

	ctx, cancel := context.WithTimeout(ctx, imagetranslateRequestTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), nil)
	if err != nil {
		return nil, "", contract.Errorf(contract.ErrInvalidInput, "imageUrl must be an absolute HTTP or HTTPS URL.")
	}
	request.Header.Set("accept", "image/jpeg, image/png, image/webp")
	request.Header.Set("user-agent", providers.ProviderUserAgent)

	response, err := client.Do(request)
	if err != nil {
		return nil, "", contract.Errorf(contract.ErrProviderRequest, "Failed to download imageUrl: %s.", err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, "", contract.Errorf(contract.ErrInvalidInput, "imageUrl returned %d.", response.StatusCode)
	}

	raw, err := io.ReadAll(io.LimitReader(response.Body, imagetranslateMaxSourceBytes+1))
	if err != nil {
		return nil, "", contract.Errorf(contract.ErrProviderRequest, "Failed to download imageUrl: %s.", err)
	}
	if len(raw) > imagetranslateMaxSourceBytes {
		return nil, "", contract.Errorf(contract.ErrFileTooLarge, "imageUrl exceeded %d bytes.", imagetranslateMaxSourceBytes)
	}
	mimeType := imagetranslateImageMimeType(raw)
	if mimeType == "" {
		return nil, "", contract.Errorf(contract.ErrInvalidInput, "imageUrl must return a JPG, PNG, or WebP image.")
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
		return nil, contract.Errorf(contract.ErrProviderRequest, "ImageTranslate.AI returned an invalid PNG data URL.")
	}
	pngBytes, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(resultImage, prefix))
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "ImageTranslate.AI returned an invalid PNG data URL.")
	}
	if len(pngBytes) == 0 {
		return nil, contract.Errorf(contract.ErrProviderRequest, "ImageTranslate.AI returned an empty PNG.")
	}
	limit := e.maxBytes
	if limit <= 0 || limit > contract.MaxFileBytes {
		limit = contract.MaxFileBytes
	}
	if len(pngBytes) > limit {
		return nil, contract.Errorf(contract.ErrFileTooLarge, "ImageTranslate.AI translated image exceeded %d bytes.", limit)
	}

	recordID, ok := payload["recordId"].(string)
	if !ok || strings.TrimSpace(recordID) == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "ImageTranslate.AI response is missing recordId.")
	}
	remainingCredit, ok := imagetranslateRemainingCredit(payload["remainingCredit"])
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "ImageTranslate.AI response is missing remainingCredit.")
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
