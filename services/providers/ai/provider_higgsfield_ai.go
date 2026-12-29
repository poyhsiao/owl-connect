package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	higgsfieldAIDefaultBaseURL      = "https://platform.higgsfield.ai"
	higgsfieldAIDefaultImageModelID = "higgsfield-ai/soul/standard"
	higgsfieldAIDefaultVideoModelID = "higgsfield-ai/dop/standard"
)

type higgsfieldAIExecutor struct {
	client  *http.Client
	baseURL string
}

func NewHiggsfieldAIExecutor() *higgsfieldAIExecutor {
	return &higgsfieldAIExecutor{client: http.DefaultClient, baseURL: higgsfieldAIDefaultBaseURL}
}

func (e *higgsfieldAIExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var credential struct {
		APIKey    string `json:"apiKey"`
		APISecret string `json:"apiSecret"`
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil ||
		strings.TrimSpace(credential.APIKey) == "" || strings.TrimSpace(credential.APISecret) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Higgsfield AI Connection credential needs apiKey and apiSecret.")
	}
	apiKey, apiSecret := strings.TrimSpace(credential.APIKey), strings.TrimSpace(credential.APISecret)
	authorization := "Key " + apiKey + ":" + apiSecret
	redact := func(err error) error {
		return providers.ProviderRedactError(providers.ProviderRedactError(err, apiSecret), apiKey)
	}

	action := strings.TrimPrefix(req.ActionID, "higgsfield_ai.")
	var method, path string
	var body any
	query := url.Values{}
	switch action {
	case "submit_image_generation", "submit_video_generation":
		method, path = http.MethodPost, higgsfieldAIDefaultImageModelID
		bodyMap := map[string]any{}
		if action == "submit_video_generation" {
			path = higgsfieldAIDefaultVideoModelID
			imageURL, err := providers.ProviderInputString(req.Input, "imageUrl")
			if err != nil {
				return nil, err
			}
			prompt, err := providers.ProviderInputString(req.Input, "prompt")
			if err != nil {
				return nil, err
			}
			bodyMap["image_url"] = imageURL
			bodyMap["prompt"] = prompt
			if duration, ok := req.Input["duration"]; ok && duration != nil {
				bodyMap["duration"] = duration
			}
		} else {
			prompt, err := providers.ProviderInputString(req.Input, "prompt")
			if err != nil {
				return nil, err
			}
			bodyMap["prompt"] = prompt
			for _, key := range []string{"aspectRatio", "resolution"} {
				if value := providers.ProviderOptionalString(req.Input, key); value != "" {
					target := map[string]string{"aspectRatio": "aspect_ratio", "resolution": "resolution"}[key]
					bodyMap[target] = value
				}
			}
			if value, ok, err := providers.OptionalBool(req.Input, "cameraFixed"); err != nil {
				return nil, err
			} else if ok {
				bodyMap["camera_fixed"] = value
			}
		}
		if object, ok := req.Input["arguments"].(map[string]any); ok {
			for key, value := range object {
				bodyMap[key] = value
			}
		} else if value, exists := req.Input["arguments"]; exists && value != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "arguments must be an object.")
		}
		modelID := providers.ProviderOptionalString(req.Input, "modelId")
		if modelID != "" {
			if strings.HasPrefix(modelID, "/") || strings.Contains(modelID, "://") || strings.Contains(modelID, "\\") {
				return nil, contract.Errorf(contract.ErrInvalidInput, "modelId must be a Higgsfield model path.")
			}
			path = strings.TrimPrefix(modelID, "/")
		}
		providers.SetQueryString(query, "hf_webhook", providers.ProviderOptionalString(req.Input, "webhookUrl"))
		body = bodyMap
	case "get_request_status":
		requestID, err := providers.ProviderInputString(req.Input, "requestId")
		if err != nil {
			return nil, err
		}
		path = "/requests/" + providers.JSEncode(requestID) + "/status"
	case "cancel_request":
		requestID, err := providers.ProviderInputString(req.Input, "requestId")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/requests/"+providers.JSEncode(requestID)+"/cancel"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(e.baseURL, "/") + "/" + strings.TrimPrefix(path, "/")
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	if method == "" {
		method = http.MethodGet
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Body: body,
		Headers: map[string]string{"Authorization": authorization},
	})
	if err != nil {
		return nil, redact(err)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, redact(err)
	}
	if status < 200 || status >= 300 {
		return nil, redact(providers.ProviderStatusError(status, providers.APIKeyErrorMessage(raw, status)))
	}
	if action == "cancel_request" {
		requestID, _ := providers.ProviderInputString(req.Input, "requestId")
		return map[string]any{"requestId": requestID, "accepted": true}, nil
	}

	return higgsfieldAINormalize(payload)
}

func higgsfieldAINormalize(payload any) (any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Higgsfield AI returned an invalid response.")
	}
	status, ok := record["status"].(string)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Higgsfield AI response missing status.")
	}
	switch status {
	case "queued", "in_progress", "nsfw", "failed", "completed":
	default:
		return nil, contract.Errorf(contract.ErrProviderRequest, "Unknown Higgsfield AI status: %s.", status)
	}
	requestID, ok := record["request_id"].(string)
	if !ok || requestID == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Higgsfield AI response missing request_id.")
	}
	images := []any{}
	if items, ok := record["images"].([]any); ok {
		for _, item := range items {
			if object, ok := item.(map[string]any); ok {
				if _, ok := object["url"].(string); ok {
					images = append(images, map[string]any{"url": object["url"]})
				}
			}
		}
	}
	var video any
	if object, ok := record["video"].(map[string]any); ok {
		video = map[string]any{"url": object["url"]}
	}

	var errMessage any
	if text := providers.APIKeyErrorText(record["error"]); text != "" {
		errMessage = text
	} else if text := providers.APIKeyErrorText(record["message"]); text != "" {
		errMessage = text
	}

	return map[string]any{
		"status": status, "requestId": requestID,
		"statusUrl": record["status_url"], "cancelUrl": record["cancel_url"],
		"images": images, "video": video,
		"error": errMessage, "raw": record,
	}, nil
}
