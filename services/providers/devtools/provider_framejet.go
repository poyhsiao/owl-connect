package devtools

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"app/models"
	"app/services/contract"
	"app/services/providers"
)

const framejetDefaultBaseURL = "https://framejet.dev"

var framejetCaptureParams = []string{"format", "full_page", "width", "height", "dpr", "clean", "delay", "actions"}

type framejetExecutor struct {
	client  *http.Client
	baseURL string
	upload  providers.TransitUploader
}

func NewFramejetExecutor(upload providers.TransitUploader) *framejetExecutor {
	return &framejetExecutor{client: http.DefaultClient, baseURL: framejetDefaultBaseURL, upload: upload}
}

func (e *framejetExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Framejet", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	if req.ActionID != "framejet.create_signed_url" && req.ActionID != "framejet.take_screenshot" {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if providers.ProviderOptionalString(input, "url") == "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "url is required.")
	}
	query := framejetQuery(input, []string{"goal", "values", "cache"})
	if len([]rune(query.Get("values"))) > 1000 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "values must total at most 1000 characters, including the | separators.")
	}

	if req.ActionID == "framejet.create_signed_url" {
		return e.createSignedURL(ctx, auth.HeaderValue, secret, input, query)
	}
	return e.takeScreenshot(ctx, req, auth.HeaderValue, secret, query)
}

func (e *framejetExecutor) createSignedURL(ctx context.Context, apiKey, secret string, input map[string]any, query url.Values) (any, error) {
	var header http.Header
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:         http.MethodGet,
		URL:            strings.TrimRight(e.baseURL, "/") + "/v1/signing-key",
		Headers:        map[string]string{"x-api-key": apiKey},
		ResponseHeader: &header,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(framejetStatusError(status, framejetErrorMessage(raw)), secret)
	}
	record, err := providers.ProviderJSONObject(raw, "Framejet")
	if err != nil {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Framejet signing key response is missing key_id or signing_secret."), secret)
	}
	keyID := providers.ProviderOptionalString(record, "key_id")
	signingSecret := providers.ProviderOptionalString(record, "signing_secret")
	if keyID == "" || signingSecret == "" {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Framejet signing key response is missing key_id or signing_secret."), secret)
	}
	query.Set("key_id", keyID)
	if expires, ok, err := providers.ProviderOptionalNumber(input, "expires_in"); err != nil {
		return nil, err
	} else if ok {
		query.Set("expires", strconv.FormatInt(time.Now().Unix()+int64(expires), 10))
	}
	signed := query.Encode()
	mac := hmac.New(sha256.New, []byte(signingSecret))
	mac.Write([]byte(signed))
	signature := hex.EncodeToString(mac.Sum(nil))
	result := fmt.Sprintf("%s/v1/take?%s&sig=%s", strings.TrimRight(e.baseURL, "/"), signed, signature)
	return map[string]any{"signed_url": providers.ProviderRedactKey(result, signingSecret)}, nil
}

func (e *framejetExecutor) takeScreenshot(ctx context.Context, req contract.ExecuteRequest, apiKey, secret string, query url.Values) (any, error) {
	if e.upload == nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Framejet screenshot requires transit file storage.")
	}
	target := strings.TrimRight(e.baseURL, "/") + "/v1/take?" + query.Encode()
	var header http.Header
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:           http.MethodGet,
		URL:              target,
		Headers:          map[string]string{"x-api-key": apiKey},
		ResponseHeader:   &header,
		MaxResponseBytes: 25 << 20,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(framejetStatusError(status, framejetErrorMessage(raw)), secret)
	}
	mimeType := strings.TrimSpace(strings.Split(header.Get("content-type"), ";")[0])
	if mimeType == "" {
		mimeType = "image/png"
	}
	name := "framejet-screenshot.png"
	if mimeType == "image/jpeg" {
		name = "framejet-screenshot.jpg"
	}
	record, err := e.upload(ctx, req.Token, name, raw, mimeType)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	remaining := any(nil)
	if value, err := strconv.Atoi(strings.TrimSpace(header.Get("x-framejet-remaining"))); err == nil {
		remaining = value
	}
	cache := "MISS"
	if header.Get("x-framejet-cache") == "HIT" {
		cache = "HIT"
	}
	return map[string]any{
		"file": map[string]any{
			"fileId":      strconv.FormatInt(record.ID, 10),
			"downloadUrl": "/v1/files/" + strconv.FormatInt(record.ID, 10),
			"sizeBytes":   record.Size,
			"name":        record.Filename,
			"mimeType":    framejetFileMime(record),
		},
		"cache":     cache,
		"remaining": remaining,
	}, nil
}

func framejetFileMime(record *models.FileRecord) string {
	if record.Mime != nil {
		return *record.Mime
	}
	return "image/png"
}

func framejetQuery(input map[string]any, extra []string) url.Values {
	query := url.Values{}
	query.Set("url", providers.ProviderOptionalString(input, "url"))
	for _, name := range append(append([]string{}, framejetCaptureParams...), extra...) {
		value := input[name]
		if items, ok := value.([]any); ok {
			parts := make([]string, 0, len(items))
			for _, item := range items {
				parts = append(parts, providers.ProviderStringValue(item))
			}
			value = strings.Join(parts, "|")
		}
		if value == nil || value == "" {
			continue
		}
		query.Set(name, providers.ProviderStringValue(value))
	}
	return query
}

func framejetErrorMessage(raw []byte) string {
	var record map[string]any
	if err := json.Unmarshal(raw, &record); err == nil {
		if message, ok := record["error"].(string); ok && message != "" {
			if code, ok := record["code"].(string); ok && code != "" {
				return message + " (" + code + ")"
			}
			return message
		}
	}
	text := strings.TrimSpace(string(raw))
	if text != "" {
		return text
	}
	return "Framejet request failed."
}

func framejetStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	}
	if status == http.StatusPaymentRequired {
		return &contract.RuntimeError{Code: "insufficient_credit", Status: http.StatusPaymentRequired, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(http.StatusBadGateway, message)
}
