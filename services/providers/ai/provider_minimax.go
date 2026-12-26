package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	minimaxGlobalAPIBaseURL = "https://api.minimax.io"
	minimaxChinaAPIBaseURL  = "https://api.minimaxi.com"
	minimaxDefaultModel     = "MiniMax-M3.1-Flash"
)

type minimaxExecutor struct {
	client  *http.Client
	baseURL string
}

func NewMinimaxExecutor() *minimaxExecutor {
	return &minimaxExecutor{client: http.DefaultClient, baseURL: minimaxGlobalAPIBaseURL}
}

func (e *minimaxExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "MiniMax", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	baseURL := e.baseURL
	if baseURL == "" || baseURL == minimaxGlobalAPIBaseURL {
		region, err := minimaxRegion(req.Credentials)
		if err != nil {
			return nil, err
		}
		if region == "china" {
			baseURL = minimaxChinaAPIBaseURL
		}
	}

	method, path, body, err := minimaxBuildRequest(req.ActionID, req.Input)
	if err != nil {
		return nil, err
	}

	call := providers.ProviderCall{
		Method:  method,
		URL:     baseURL + path,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue, "Accept": "application/json"},
	}
	if body != nil {
		call.Body = body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if err := minimaxResponseError(status, payload); err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	return payload, nil
}

func minimaxRegion(credentials string) (string, error) {
	var fields map[string]any
	if err := json.Unmarshal([]byte(credentials), &fields); err != nil {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "MiniMax credential must be a JSON object.")
	}
	region, _ := fields["region"].(string)
	switch strings.ToLower(strings.TrimSpace(region)) {
	case "", "global":
		return "global", nil
	case "china":
		return "china", nil
	default:
		return "", contract.Errorf(contract.ErrCredentialInvalid, "MiniMax region must be global or china.")
	}
}

func minimaxBuildRequest(action string, input map[string]any) (string, string, any, error) {
	switch action {
	case "minimax.list_models":
		return http.MethodGet, "/v1/models", nil, nil
	case "minimax.retrieve_model":
		id, err := providers.ProviderInputString(input, "modelId")
		if err != nil {
			return "", "", nil, err
		}
		return http.MethodGet, "/v1/models/" + providers.JSEncode(id), nil, nil
	case "minimax.create_response":
		if err := minimaxRejectStream(input); err != nil {
			return "", "", nil, err
		}
		body, err := minimaxNormalizeResponseInput(input)
		if err != nil {
			return "", "", nil, err
		}
		return http.MethodPost, "/v1/responses", body, nil
	case "minimax.estimate_input_tokens":
		body, err := minimaxNormalizeResponseInput(input)
		if err != nil {
			return "", "", nil, err
		}
		return http.MethodPost, "/v1/responses/input_tokens", body, nil
	case "minimax.create_video_generation_v2":
		body := minimaxCompactInput(input, []string{"model", "resolution", "ratio", "callback_url"})
		return http.MethodPost, "/v2/video_generation", body, nil
	case "minimax.text_to_video", "minimax.image_to_video":
		body := minimaxCompactInput(input, []string{"model", "prompt", "first_frame_image", "resolution", "callback_url"})
		return http.MethodPost, "/v1/video_generation", body, nil
	case "minimax.query_video_generation":
		id, err := providers.ProviderInputString(input, "task_id")
		if err != nil {
			return "", "", nil, err
		}
		return http.MethodGet, "/v1/query/video_generation?task_id=" + providers.JSEncode(id), nil, nil
	case "minimax.query_video_generation_v2":
		id, err := providers.ProviderInputString(input, "task_id")
		if err != nil {
			return "", "", nil, err
		}
		return http.MethodGet, "/v2/query/video_generation/" + providers.JSEncode(id), nil, nil
	case "minimax.list_video_generation_v2":
		return http.MethodGet, "/v2/query/video_generation" + minimaxVideoListQuery(input), nil, nil
	case "minimax.delete_video_generation_v2":
		id, err := providers.ProviderInputString(input, "task_id")
		if err != nil {
			return "", "", nil, err
		}
		return http.MethodDelete, "/v2/video_generation/" + providers.JSEncode(id), nil, nil
	case "minimax.download_video":
		id, err := providers.ProviderInputString(input, "file_id")
		if err != nil {
			return "", "", nil, err
		}
		return http.MethodGet, "/v1/files/retrieve?file_id=" + providers.JSEncode(id), nil, nil
	case "minimax.text_to_audio":
		if err := minimaxRejectStream(input); err != nil {
			return "", "", nil, err
		}
		body := minimaxCompactInput(input, []string{"model", "text", "language_boost", "output_format"})
		return http.MethodPost, "/v1/t2a_v2", body, nil
	default:
		return "", "", nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", action)
	}
}

func minimaxRejectStream(input map[string]any) error {
	if stream, ok := input["stream"].(bool); ok && stream {
		return contract.Errorf(contract.ErrInvalidInput, "streaming is not supported.")
	}
	return nil
}

func minimaxNormalizeResponseInput(input map[string]any) (map[string]any, error) {
	body := minimaxCompactInput(input, []string{"instructions", "prompt_cache_key"})
	model := minimaxDefaultModel
	if value, exists := input["model"]; exists && value != nil {
		text, err := providers.ProviderInputString(input, "model")
		if err != nil {
			return nil, err
		}
		model = text
	}
	body["model"] = model
	if model == minimaxDefaultModel {
		if _, exists := input["service_tier"]; exists {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s does not support service_tier.", model)
		}
		reasoning := map[string]any{"effort": "max"}
		if existing, ok := input["reasoning"].(map[string]any); ok {
			for key, value := range existing {
				reasoning[key] = value
			}
			if effort, ok := existing["effort"].(string); ok {
				switch effort {
				case "low", "medium", "high", "xhigh", "max":
					reasoning["effort"] = effort
				default:
					return nil, contract.Errorf(contract.ErrInvalidInput, "reasoning.effort must be low, medium, high, xhigh, or max.")
				}
			}
		}
		body["reasoning"] = reasoning
	}
	return body, nil
}

func minimaxCompactInput(input map[string]any, trimStringKeys []string) map[string]any {
	body := make(map[string]any, len(input))
	for key, value := range input {
		if value == nil {
			continue
		}
		body[key] = value
	}
	for _, key := range trimStringKeys {
		if value, ok := body[key].(string); ok {
			body[key] = strings.TrimSpace(value)
		}
	}
	if value, ok := body["input"].(string); ok {
		body["input"] = strings.TrimSpace(value)
	}
	return body
}

func minimaxVideoListQuery(input map[string]any) string {
	query := url.Values{}
	add := func(key string, value any) {
		text := strings.TrimSpace(providers.ProviderStringValue(value))
		if text != "" {
			query.Add(key, text)
		}
	}
	add("page_num", input["page_num"])
	add("page_size", input["page_size"])
	if filter, ok := input["filter"].(map[string]any); ok {
		for _, key := range []string{"status", "model", "task_type"} {
			add("filter."+key, filter[key])
		}
		if ids, ok := filter["task_ids"].([]any); ok {
			for _, id := range ids {
				add("filter.task_ids", id)
			}
		}
	}
	if len(query) == 0 {
		return ""
	}
	return "?" + query.Encode()
}

func minimaxResponseError(status int, payload any) error {
	if status >= 200 && status < 300 {
		if record, ok := payload.(map[string]any); ok {
			if baseResp, ok := record["base_resp"].(map[string]any); ok {
				code := providers.ProviderStringValue(baseResp["status_code"])
				message := providers.ProviderOptionalString(baseResp, "status_msg")
				switch code {
				case "1004", "2049":
					return contract.Errorf(contract.ErrCredentialInvalid, "%s", minimaxErrorText(message, status))
				case "1002", "1008", "1039":
					return contract.Errorf(&contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests}, "%s", minimaxErrorText(message, status))
				case "0", "":
				default:
					return contract.Errorf(contract.ErrInvalidInput, "%s", minimaxErrorText(message, status))
				}
			}
		}
		return nil
	}
	message := ""
	if record, ok := payload.(map[string]any); ok {
		if baseResp, ok := record["base_resp"].(map[string]any); ok {
			message = providers.ProviderOptionalString(baseResp, "status_msg")
		}
		if message == "" {
			for _, key := range []string{"message", "detail", "error"} {
				message = providers.ProviderOptionalString(record, key)
				if message != "" {
					break
				}
			}
		}
	}
	if status == 401 || status == 403 {
		return contract.Errorf(contract.ErrCredentialInvalid, "%s", minimaxErrorText(message, status))
	}
	if status == 429 {
		return contract.Errorf(&contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests}, "%s", minimaxErrorText(message, status))
	}
	return contract.Errorf(contract.ErrProviderRequest, "%s", minimaxErrorText(message, status))
}

func minimaxErrorText(message string, status int) string {
	if message != "" {
		return message
	}
	return "MiniMax request failed with status " + strconv.Itoa(status)
}
