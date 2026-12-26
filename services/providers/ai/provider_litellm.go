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

type litellmExecutor struct {
	client              *http.Client
	AllowPrivateNetwork bool
}

func NewLitellmExecutor() *litellmExecutor {
	return &litellmExecutor{client: http.DefaultClient, AllowPrivateNetwork: providers.AllowPrivateNetwork()}
}

func (e *litellmExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "litellm.create_chat_completion", "litellm.create_message", "litellm.create_embedding",
		"litellm.list_models", "litellm.get_model_info", "litellm.get_key_info":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	key, err := providers.ParseAPIKeyCredential(req.Credentials, "LiteLLM")
	if err != nil {
		return nil, err
	}
	var credential struct {
		BaseURL string `json:"baseUrl"`
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The LiteLLM Connection credential must include a baseUrl.")
	}
	baseURL, err := litellmNormalizeBaseURL(credential.BaseURL, e.AllowPrivateNetwork)
	if err != nil {
		return nil, err
	}

	path := ""
	method := http.MethodGet
	var body any
	switch req.ActionID {
	case "litellm.create_chat_completion", "litellm.create_message", "litellm.create_embedding":
		if req.Input["stream"] == true {
			return nil, contract.Errorf(contract.ErrInvalidInput, "stream must be false.")
		}
		method = http.MethodPost
		switch req.ActionID {
		case "litellm.create_chat_completion":
			path = "/v1/chat/completions"
		case "litellm.create_message":
			path = "/v1/messages"
		case "litellm.create_embedding":
			path = "/v1/embeddings"
		}
		body = req.Input
	case "litellm.list_models":
		path = "/v1/models"
	case "litellm.get_model_info":
		path = "/model/info"
	case "litellm.get_key_info":
		path = "/key/info"
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: baseURL + path,
		Headers: map[string]string{"authorization": "Bearer " + key}, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, key)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if parseErr != nil {
		if status < 200 || status >= 300 {
			payload = strings.TrimSpace(string(raw))
		} else {
			return nil, contract.Errorf(contract.ErrProviderRequest, "LiteLLM response was not valid JSON.")
		}
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderRedactKey(litellmErrorMessage(payload, status), key)
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), key)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "LiteLLM response must be a JSON object.")
	}
	switch req.ActionID {
	case "litellm.get_model_info":
		model := providers.ProviderOptionalString(req.Input, "model")
		data, _ := record["data"].([]any)
		out := make([]any, 0, len(data))
		for _, item := range data {
			entry, ok := item.(map[string]any)
			if !ok {
				continue
			}
			name := providers.ProviderOptionalString(entry, "model_name")
			if name == "" || (model != "" && name != model) {
				continue
			}
			info, _ := entry["model_info"].(map[string]any)
			out = append(out, map[string]any{
				"modelName":               name,
				"modelId":                 providers.ProviderNullableString(info["id"]),
				"provider":                providers.ProviderNullableString(info["litellm_provider"]),
				"mode":                    providers.ProviderNullableString(info["mode"]),
				"maxInputTokens":          providers.ProviderNullableNumber(info["max_input_tokens"]),
				"maxOutputTokens":         providers.ProviderNullableNumber(info["max_output_tokens"]),
				"inputCostPerToken":       providers.ProviderNullableNumber(info["input_cost_per_token"]),
				"outputCostPerToken":      providers.ProviderNullableNumber(info["output_cost_per_token"]),
				"supportsFunctionCalling": providers.ProviderNullableBool(info["supports_function_calling"]),
				"supportsVision":          providers.ProviderNullableBool(info["supports_vision"]),
				"supportsReasoning":       providers.ProviderNullableBool(info["supports_reasoning"]),
				"supportsResponseSchema":  providers.ProviderNullableBool(info["supports_response_schema"]),
			})
		}
		return map[string]any{"models": out}, nil
	case "litellm.get_key_info":
		info, ok := record["info"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "LiteLLM key info response is missing info.")
		}
		spend, _ := info["spend"].(float64)
		budget, hasBudget := info["max_budget"].(float64)
		remaining := any(nil)
		if hasBudget {
			remaining = max(0, budget-spend)
		}
		models, _ := info["models"].([]any)
		if models == nil {
			models = []any{}
		}
		return map[string]any{
			"keyAlias":        providers.ProviderNullableString(info["key_alias"]),
			"keyName":         providers.ProviderNullableString(info["key_name"]),
			"status":          providers.ProviderNullableString(info["status"]),
			"spend":           spend,
			"maxBudget":       providers.ProviderNullableNumber(info["max_budget"]),
			"remainingBudget": remaining,
			"budgetDuration":  providers.ProviderNullableString(info["budget_duration"]),
			"budgetResetAt":   providers.ProviderNullableString(info["budget_reset_at"]),
			"models":          models,
			"tpmLimit":        providers.ProviderNullableNumber(info["tpm_limit"]),
			"rpmLimit":        providers.ProviderNullableNumber(info["rpm_limit"]),
			"teamId":          providers.ProviderNullableString(info["team_id"]),
			"userId":          providers.ProviderNullableString(info["user_id"]),
			"expires":         providers.ProviderNullableString(info["expires"]),
			"blocked":         providers.ProviderNullableBool(info["blocked"]),
		}, nil
	default:
		return record, nil
	}
}

func litellmNormalizeBaseURL(value string, allowPrivate bool) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The LiteLLM Connection credential needs a baseUrl.")
	}
	parsed, err := url.Parse(value)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") ||
		parsed.User != nil {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The LiteLLM Connection baseUrl must be a clean HTTP(S) URL.")
	}
	if !allowPrivate {
		if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
			return "", contract.Errorf(contract.ErrCredentialInvalid, "The LiteLLM Connection baseUrl must not target a private address.")
		}
	}
	parsed.Fragment = ""
	parsed.RawQuery = ""
	parsed.Path = strings.TrimSuffix(strings.TrimRight(parsed.Path, "/"), "/v1")
	return strings.TrimRight(parsed.String(), "/"), nil
}

func litellmErrorMessage(payload any, status int) string {
	if record, ok := payload.(map[string]any); ok {
		if nested, ok := record["error"].(map[string]any); ok {
			if message := providers.ProviderOptionalString(nested, "message"); message != "" {
				return message
			}
		}
		for _, key := range []string{"message", "detail", "error"} {
			if value := providers.ProviderOptionalString(record, key); value != "" {
				return value
			}
		}
	}
	if text, ok := payload.(string); ok {
		return text
	}
	return ""
}
