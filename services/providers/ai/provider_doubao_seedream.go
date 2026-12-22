package ai

import (
	"context"
	"math"
	"net/http"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	doubaoSeedreamBaseURL       = "https://ark.cn-beijing.volces.com/api/v3"
	doubaoSeedreamImagesPath    = "/images/generations"
	doubaoSeedreamDefaultModel  = "doubao-seedream-5-0-260128"
	doubaoSeedreamNoSequential  = "doubao-seedream-5-0-pro-260628"
	doubaoSeedreamMinPixels     = 3686400
	doubaoSeedreamMaxImageCount = 15
)

// DoubaoSeedreamExecutor implements the synchronous image generation action.
type DoubaoSeedreamExecutor struct {
	Client  *http.Client
	BaseURL string
}

func NewDoubaoSeedreamExecutor() *DoubaoSeedreamExecutor {
	return &DoubaoSeedreamExecutor{}
}

func (e *DoubaoSeedreamExecutor) baseURL() string {
	if e.BaseURL != "" {
		return e.BaseURL
	}

	return doubaoSeedreamBaseURL
}

func (e *DoubaoSeedreamExecutor) client() *http.Client {
	if e.Client != nil {
		return e.Client
	}

	return http.DefaultClient
}

func (e *DoubaoSeedreamExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if req.ActionID != "doubao_seedream.generate_image" {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "Doubao Seedream", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	body, err := doubaoSeedreamRequestBody(req.Input)
	if err != nil {
		return nil, err
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client(), providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     e.baseURL() + doubaoSeedreamImagesPath,
		Body:    body,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, err
	}

	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, doubaoSeedreamStatusError(status, doubaoSeedreamErrorMessage(payload))
	}
	if parseErr != nil {
		return nil, parseErr
	}

	return doubaoSeedreamNormalize(payload)
}

func doubaoSeedreamRequestBody(input map[string]any) (map[string]any, error) {
	prompt, err := providers.ProviderInputString(input, "prompt")
	if err != nil {
		return nil, err
	}

	model := doubaoSeedreamDefaultModel
	if value, ok := input["model"].(string); ok && strings.TrimSpace(value) != "" {
		model = value
	}

	var images []any
	if value, ok := input["images"]; ok && value != nil {
		list, ok := value.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "images must be an array of strings.")
		}
		if len(list) > 10 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "images accepts at most 10 items.")
		}
		images = make([]any, 0, len(list))
		for _, item := range list {
			text, ok := item.(string)
			if !ok || strings.TrimSpace(text) == "" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "images must contain non-empty strings.")
			}
			images = append(images, text)
		}
	}

	maxImages := 1
	if value, present, err := providers.ProviderOptionalInt(input, "maxImages"); err != nil {
		return nil, err
	} else if present {
		maxImages = value
	}
	if maxImages < 1 || maxImages > doubaoSeedreamMaxImageCount {
		return nil, contract.Errorf(contract.ErrInvalidInput, "maxImages must be between 1 and 15.")
	}
	if remaining := doubaoSeedreamMaxImageCount - len(images); maxImages > remaining {
		maxImages = remaining
	}
	supportsSequential := model != doubaoSeedreamNoSequential
	if !supportsSequential && maxImages > 1 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "The selected model does not support multiple image generation.")
	}

	size, err := doubaoSeedreamSize(input["size"])
	if err != nil {
		return nil, err
	}

	watermark := true
	if value, ok := input["watermark"].(bool); ok {
		watermark = value
	}

	body := map[string]any{
		"model":           model,
		"prompt":          prompt,
		"size":            size,
		"response_format": "url",
		"watermark":       watermark,
	}
	if len(images) > 0 {
		body["image"] = images
	}
	if supportsSequential {
		if maxImages > 1 {
			body["sequential_image_generation"] = "auto"
			body["sequential_image_generation_options"] = map[string]any{"max_images": maxImages}
		} else {
			body["sequential_image_generation"] = "disabled"
		}
		body["stream"] = false
	}

	return body, nil
}

func doubaoSeedreamSize(value any) (string, error) {
	if value == nil {
		return "2K", nil
	}
	if preset, ok := value.(string); ok && strings.TrimSpace(preset) != "" {
		return preset, nil
	}

	dimensions, ok := value.(map[string]any)
	if !ok {
		return "", contract.Errorf(contract.ErrInvalidInput, "size must be a preset or dimensions object.")
	}
	width, _, err := providers.ProviderOptionalInt(dimensions, "width")
	if err != nil {
		return "", err
	}
	height, _, err := providers.ProviderOptionalInt(dimensions, "height")
	if err != nil {
		return "", err
	}
	if width <= 0 || height <= 0 {
		return "", contract.Errorf(contract.ErrInvalidInput, "size width and height must be positive integers.")
	}
	if width*height < doubaoSeedreamMinPixels {
		return "", contract.Errorf(contract.ErrInvalidInput, "Custom image dimensions must contain at least %d pixels.", doubaoSeedreamMinPixels)
	}

	return strconv.Itoa(width) + "x" + strconv.Itoa(height), nil
}

func doubaoSeedreamStatusError(status int, message string) error {
	if strings.TrimSpace(message) == "" {
		message = "Doubao Seedream request failed"
	}

	switch status {
	case http.StatusTooManyRequests:
		return providers.ProviderStatusError(status, message)
	case http.StatusBadRequest, http.StatusUnprocessableEntity:
		return providers.ProviderStatusError(http.StatusBadRequest, message)
	case http.StatusNotFound:
		return providers.ProviderStatusError(http.StatusNotFound, message)
	default:
		return providers.ProviderStatusError(status, message)
	}
}

func doubaoSeedreamErrorMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	nested, _ := record["error"].(map[string]any)
	for _, source := range []map[string]any{record, nested} {
		for _, field := range []string{"message", "error"} {
			if text, ok := source[field].(string); ok && strings.TrimSpace(text) != "" {
				return text
			}
		}
	}

	return ""
}

func doubaoSeedreamNormalize(payload any) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Doubao Seedream returned an invalid JSON response.")
	}
	usage, ok := record["usage"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Doubao Seedream response usage must be an object.")
	}

	model, ok := record["model"].(string)
	if !ok || strings.TrimSpace(model) == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Doubao Seedream model must be a string.")
	}
	created, ok := doubaoSeedreamInteger(record["created"])
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Doubao Seedream created must be an integer.")
	}
	data, ok := record["data"].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Doubao Seedream data must be an array.")
	}
	images := make([]any, 0, len(data))
	for _, item := range data {
		image, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Doubao Seedream data must contain objects.")
		}
		url, _ := image["url"].(string)
		size, _ := image["size"].(string)
		if strings.TrimSpace(url) == "" || strings.TrimSpace(size) == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Doubao Seedream data.url and data.size must be strings.")
		}
		images = append(images, map[string]any{"url": url, "size": size})
	}
	generated, ok := doubaoSeedreamInteger(usage["generated_images"])
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Doubao Seedream usage.generated_images must be an integer.")
	}
	outputTokens, ok := doubaoSeedreamInteger(usage["output_tokens"])
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Doubao Seedream usage.output_tokens must be an integer.")
	}
	totalTokens, ok := doubaoSeedreamInteger(usage["total_tokens"])
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Doubao Seedream usage.total_tokens must be an integer.")
	}

	return map[string]any{
		"model":     model,
		"createdAt": created,
		"images":    images,
		"usage": map[string]any{
			"generatedImages": generated,
			"outputTokens":    outputTokens,
			"totalTokens":     totalTokens,
		},
	}, nil
}

func doubaoSeedreamInteger(value any) (int, bool) {
	switch number := value.(type) {
	case int:
		return number, true
	case float64:
		if math.IsNaN(number) || math.IsInf(number, 0) || number != math.Trunc(number) {
			return 0, false
		}

		return int(number), true
	default:
		return 0, false
	}
}
