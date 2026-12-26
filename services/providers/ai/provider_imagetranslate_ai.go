package ai

import (
	"context"
	"encoding/base64"
	"errors"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	imagetranslateAIBaseURL        = "https://api.imagetranslate.ai"
	imagetranslateAITranslatePath  = "/translate/image"
	imagetranslateAIMaxSourceBytes = 20 << 20
	// The API returns the translated PNG as a base64 data URL, so the
	// response can be a third larger than the largest file transit accepts.
	imagetranslateAIMaxResponseBytes = (contract.MaxFileBytes*4)/3 + (2 << 20)
	imagetranslateAIPNGPrefix        = "data:image/png;base64,"
	imagetranslateAIKeyPrefix        = "sk_imagetranslate_"
)

// imageTranslateAIExecutor translates text in a public image and stores the
// rendered PNG in transit storage.
type imageTranslateAIExecutor struct {
	client  *http.Client
	baseURL string
	// upload stores the translated PNG in transit storage; tests replace it.
	upload providers.TransitUploader
	// AllowPrivateNetwork disables the public-target check for imageUrl.
	AllowPrivateNetwork bool
}

func NewImageTranslateAIExecutor(upload providers.TransitUploader) *imageTranslateAIExecutor {
	return &imageTranslateAIExecutor{
		client:              http.DefaultClient,
		baseURL:             imagetranslateAIBaseURL,
		upload:              upload,
		AllowPrivateNetwork: providers.AllowPrivateNetwork(),
	}
}

func (e *imageTranslateAIExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if req.ActionID != "imagetranslate_ai.translate_image" {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "ImageTranslate.AI", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	if !strings.HasPrefix(secret, imagetranslateAIKeyPrefix) || len(secret) == len(imagetranslateAIKeyPrefix) {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "ImageTranslate.AI API keys must start with %s.", imagetranslateAIKeyPrefix)
	}

	return e.translateImage(ctx, req, auth, secret)
}

func (e *imageTranslateAIExecutor) translateImage(ctx context.Context, req contract.ExecuteRequest, auth providers.APIKeyAuth, secret string) (any, error) {
	if e.upload == nil {
		return nil, contract.Errorf(contract.ErrPolicyDenied, "Transit file storage is not enabled.")
	}
	imageURL, err := providers.ProviderInputString(req.Input, "imageUrl")
	if err != nil {
		return nil, err
	}
	imageURL, err = e.imageSourceURL(imageURL)
	if err != nil {
		return nil, err
	}
	targetLanguage, err := providers.ProviderInputString(req.Input, "targetLanguage")
	if err != nil {
		return nil, err
	}
	if strings.EqualFold(targetLanguage, "auto") {
		return nil, contract.Errorf(contract.ErrInvalidInput, "targetLanguage must be an explicit language code and cannot be auto.")
	}
	idempotencyKey, err := providers.ProviderInputString(req.Input, "idempotencyKey")
	if err != nil {
		return nil, err
	}

	source, status, err := providers.DoProviderCall(ctx, e.sourceClient(), providers.ProviderCall{
		Method:           http.MethodGet,
		URL:              imageURL,
		Headers:          map[string]string{"accept": "image/jpeg, image/png, image/webp"},
		MaxResponseBytes: imagetranslateAIMaxSourceBytes,
	})
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "imageUrl returned %d.", status)
	}
	mimeType := imagetranslateAIImageMimeType(source)
	if mimeType == "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "imageUrl must return a JPG, PNG, or WebP image.")
	}

	body := map[string]any{
		"imageBase64":    "data:" + mimeType + ";base64," + base64.StdEncoding.EncodeToString(source),
		"sourceLanguage": "auto",
		"targetLanguage": targetLanguage,
	}
	if value := providers.ProviderOptionalString(req.Input, "sourceLanguage"); value != "" {
		body["sourceLanguage"] = value
	}
	for _, name := range []string{"mode", "translator", "customPrompt"} {
		if value := providers.ProviderOptionalString(req.Input, name); value != "" {
			body[name] = value
		}
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodPost,
		URL:    e.baseURL + imagetranslateAITranslatePath,
		Body:   body,
		Headers: map[string]string{
			auth.HeaderName:   auth.HeaderValue,
			"accept":          "application/json",
			"idempotency-key": idempotencyKey,
		},
		MaxResponseBytes: imagetranslateAIMaxResponseBytes,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	response := map[string]any{}
	if len(raw) > 0 {
		value, err := providers.ProviderJSONValue(raw)
		if err != nil {
			if status < 200 || status >= 300 {
				return nil, providers.ProviderStatusError(status, "ImageTranslate.AI request failed.")
			}
			return nil, err
		}
		record, ok := value.(map[string]any)
		if !ok && value != nil {
			if status >= 200 && status < 300 {
				return nil, contract.Errorf(contract.ErrProviderRequest, "ImageTranslate.AI returned a non-object JSON response.")
			}
		}
		response = record
	}
	if status < 200 || status >= 300 {
		message := ""
		for _, name := range []string{"message", "error"} {
			if text, ok := response[name].(string); ok && strings.TrimSpace(text) != "" {
				message = strings.TrimSpace(text)
				break
			}
		}
		if message == "" {
			message = http.StatusText(status)
		}
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(message, secret))
	}

	resultImage, ok := response["resultImage"].(string)
	if !ok || !strings.HasPrefix(resultImage, imagetranslateAIPNGPrefix) {
		return nil, contract.Errorf(contract.ErrProviderRequest, "ImageTranslate.AI returned an invalid PNG data URL.")
	}
	translated, err := base64.StdEncoding.DecodeString(resultImage[len(imagetranslateAIPNGPrefix):])
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "ImageTranslate.AI returned an invalid PNG data URL.")
	}
	if len(translated) == 0 {
		return nil, contract.Errorf(contract.ErrProviderRequest, "ImageTranslate.AI returned an empty PNG.")
	}
	if len(translated) > contract.MaxFileBytes {
		return nil, contract.Errorf(contract.ErrFileTooLarge, "ImageTranslate.AI translated image exceeds the local transit limit.")
	}

	recordID, ok := response["recordId"].(string)
	if !ok || strings.TrimSpace(recordID) == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "ImageTranslate.AI response is missing recordId.")
	}
	remainingCredit, ok := response["remainingCredit"].(float64)
	if !ok || remainingCredit < 0 || remainingCredit != math.Trunc(remainingCredit) {
		return nil, contract.Errorf(contract.ErrProviderRequest, "ImageTranslate.AI response is missing remainingCredit.")
	}

	record, err := e.upload(ctx, req.Token, "imagetranslate-result.png", translated, "image/png")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"recordId":        recordID,
		"remainingCredit": int64(remainingCredit),
		"file": map[string]any{
			"fileId":      strconv.FormatInt(record.ID, 10),
			"downloadUrl": "/v1/files/" + strconv.FormatInt(record.ID, 10),
			"sizeBytes":   record.Size,
			"name":        record.Filename,
			"mimeType":    "image/png",
		},
	}, nil
}

// sourceClient clones the HTTP client with a redirect policy that re-checks
// every redirect target, so a public image URL cannot bounce into a private
// address.
func (e *imageTranslateAIExecutor) sourceClient() *http.Client {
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
		if e.AllowPrivateNetwork {
			return nil
		}

		return providers.CheckPublicProviderTarget(request.URL.Hostname())
	}

	return &client
}

// imageSourceURL accepts an absolute http(s) image URL and, unless private
// targets are allowed, rejects hosts that resolve to private addresses.
func (e *imageTranslateAIExecutor) imageSourceURL(value string) (string, error) {
	parsed, err := url.Parse(value)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return "", contract.Errorf(contract.ErrInvalidInput, "imageUrl must be an absolute http(s) URL.")
	}
	if !e.AllowPrivateNetwork {
		if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
			return "", contract.Errorf(contract.ErrInvalidInput, "imageUrl must not target a private address.")
		}
	}

	return parsed.String(), nil
}

func imagetranslateAIImageMimeType(body []byte) string {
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
