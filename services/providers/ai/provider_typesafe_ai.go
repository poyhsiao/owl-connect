package ai

import (
	"context"
	"math"
	"net/http"

	"app/services/contract"
	"app/services/providers"
)

const (
	typesafeAIAPIBaseURL   = "https://api.typesafe.ai"
	typesafeAIDefaultModel = "jev-latest"
)

// typesafeAIExecutor implements the TypeSafe AI model listing and evaluation actions.
type typesafeAIExecutor struct {
	client  *http.Client
	baseURL string
}

func NewTypesafeAIExecutor() *typesafeAIExecutor {
	return &typesafeAIExecutor{client: http.DefaultClient, baseURL: typesafeAIAPIBaseURL}
}

func (e *typesafeAIExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, err := providers.ResolveAPIKey(req.Credentials, "TypeSafe AI", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	call := providers.ProviderCall{Method: http.MethodGet, URL: e.baseURL + "/v1/models", Headers: map[string]string{auth.HeaderName: auth.HeaderValue}}
	var questions map[string]any
	switch req.ActionID {
	case "typesafe_ai.list_models":
	case "typesafe_ai.evaluate":
		value, ok := req.Input["questions"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "questions must be an object.")
		}
		questions = value
		model := providers.ProviderOptionalString(req.Input, "model")
		if model == "" {
			model = typesafeAIDefaultModel
		}
		body := map[string]any{"model": model, "questions": questions}
		if state, exists := req.Input["state"]; exists && state != nil {
			body["state"] = state
		}
		call.Method, call.URL, call.Body = http.MethodPost, e.baseURL+"/v1/systemone", body
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, err
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		if status < 200 || status >= 300 {
			payload = string(raw)
		} else {
			return nil, contract.Errorf(contract.ErrProviderRequest, "TypeSafe AI returned invalid JSON.")
		}
	}
	if status < 200 || status >= 300 {
		message := typesafeAIErrorMessage(payload)
		if message == "" {
			message = "TypeSafe AI request failed."
		}
		if status == http.StatusTooManyRequests || status == 529 {
			return nil, providers.ProviderStatusError(http.StatusTooManyRequests, message)
		}
		if status == http.StatusBadRequest || status == http.StatusUnprocessableEntity {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s", message)
		}

		return nil, providers.ProviderStatusError(status, message)
	}

	if req.ActionID == "typesafe_ai.list_models" {
		models, err := typesafeAIModels(payload)
		if err != nil {
			return nil, err
		}

		return map[string]any{"models": models}, nil
	}

	return typesafeAIEvaluation(payload, questions)
}

func typesafeAIModels(payload any) ([]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "TypeSafe AI models response must be an object.")
	}
	items, ok := record["models"].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "TypeSafe AI models response must include a models array.")
	}
	models := make([]any, 0, len(items))
	for index, item := range items {
		model, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "TypeSafe AI model at index %d is malformed.", index)
		}
		name, ok := model["name"].(string)
		if !ok || name == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "TypeSafe AI model at index %d is malformed.", index)
		}
		description, ok := model["description"].(string)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "TypeSafe AI model at index %d is malformed.", index)
		}
		releaseDate, ok := model["release_date"].(string)
		if !ok || releaseDate == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "TypeSafe AI model at index %d is malformed.", index)
		}
		models = append(models, map[string]any{"name": name, "description": description, "releaseDate": releaseDate})
	}

	return models, nil
}

func typesafeAIEvaluation(payload any, questions map[string]any) (any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "TypeSafe AI evaluation response must be an object.")
	}
	model, ok := record["model"].(string)
	if !ok || model == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "TypeSafe AI evaluation response is missing model, answers, or usage.")
	}
	answers, ok := record["answers"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "TypeSafe AI evaluation response is missing model, answers, or usage.")
	}
	usage, ok := record["usage"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "TypeSafe AI evaluation response is missing model, answers, or usage.")
	}
	inputTokens, err := typesafeAITokenCount(usage["input_tokens"], "usage.input_tokens")
	if err != nil {
		return nil, err
	}
	outputTokens, err := typesafeAITokenCount(usage["output_tokens"], "usage.output_tokens")
	if err != nil {
		return nil, err
	}
	for questionID, questionValue := range questions {
		question, ok := questionValue.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "TypeSafe question %s must be an object.", questionID)
		}
		answer, ok := answers[questionID].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "TypeSafe AI answer for question %s must be an object.", questionID)
		}
		if err := typesafeAIAnswerShape(answer, question, questionID); err != nil {
			return nil, err
		}
	}

	return map[string]any{
		"model":   model,
		"answers": answers,
		"usage":   map[string]any{"input_tokens": inputTokens, "output_tokens": outputTokens},
	}, nil
}

func typesafeAITokenCount(value any, field string) (int, error) {
	number, ok := typesafeAINumber(value)
	if !ok || number != math.Trunc(number) || number < 0 {
		return 0, contract.Errorf(contract.ErrProviderRequest, "TypeSafe AI %s must be a non-negative integer.", field)
	}

	return int(number), nil
}

func typesafeAIAnswerShape(answer, question map[string]any, questionID string) error {
	label := "TypeSafe AI answer for question " + questionID
	expectedType, ok := question["type"].(string)
	if !ok || expectedType == "" {
		return contract.Errorf(contract.ErrProviderRequest, "TypeSafe question %s.type is required.", questionID)
	}
	answerType, ok := answer["type"].(string)
	if !ok || answerType == "" {
		return contract.Errorf(contract.ErrProviderRequest, "%s.type is required.", label)
	}
	if answerType != expectedType {
		return contract.Errorf(contract.ErrProviderRequest, "%s.type must match the %s question type.", label, expectedType)
	}
	switch answerType {
	case "noul":
		if _, ok := typesafeAINumber(answer["noul"]); !ok {
			return contract.Errorf(contract.ErrProviderRequest, "%s.noul must be a number.", label)
		}
	case "choice":
		if choice, ok := answer["choice"].(string); !ok || choice == "" {
			return contract.Errorf(contract.ErrProviderRequest, "%s.choice is required.", label)
		}
		if _, ok := typesafeAINumber(answer["confidence"]); !ok {
			return contract.Errorf(contract.ErrProviderRequest, "%s.confidence must be a number.", label)
		}
		if _, ok := answer["probabilities"].(map[string]any); !ok {
			return contract.Errorf(contract.ErrProviderRequest, "%s.probabilities must be an object.", label)
		}
	case "score":
		if _, ok := typesafeAINumber(answer["score"]); !ok {
			return contract.Errorf(contract.ErrProviderRequest, "%s.score must be a number.", label)
		}
		if _, ok := typesafeAINumber(answer["confidence"]); !ok {
			return contract.Errorf(contract.ErrProviderRequest, "%s.confidence must be a number.", label)
		}
		if _, ok := answer["legend"].(map[string]any); !ok {
			return contract.Errorf(contract.ErrProviderRequest, "%s.legend must be an object.", label)
		}
		if _, ok := answer["probabilities"].(map[string]any); !ok {
			return contract.Errorf(contract.ErrProviderRequest, "%s.probabilities must be an object.", label)
		}
	default:
		return contract.Errorf(contract.ErrProviderRequest, "%s.type is unsupported: %s.", label, answerType)
	}

	return nil
}

func typesafeAINumber(value any) (float64, bool) {
	switch typed := value.(type) {
	case float64:
		if !math.IsNaN(typed) && !math.IsInf(typed, 0) {
			return typed, true
		}
	case int:
		return float64(typed), true
	}

	return 0, false
}

func typesafeAIErrorMessage(payload any) string {
	if text, ok := payload.(string); ok {
		return text
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	if text, ok := record["error"].(string); ok && text != "" {
		return text
	}
	if nested, ok := record["error"].(map[string]any); ok {
		if message, ok := nested["message"].(string); ok && message != "" {
			return message
		}
	}
	for _, field := range []string{"message", "detail"} {
		if message, ok := record[field].(string); ok && message != "" {
			return message
		}
	}
	if nested, ok := record["detail"].(map[string]any); ok {
		if message, ok := nested["message"].(string); ok && message != "" {
			return message
		}
	}
	if details, ok := record["detail"].([]any); ok {
		messages := []string{}
		for _, item := range details {
			if detail, ok := item.(map[string]any); ok {
				if message, ok := detail["msg"].(string); ok && message != "" {
					messages = append(messages, message)
				}
			}
		}
		return joinMessages(messages)
	}

	return ""
}
