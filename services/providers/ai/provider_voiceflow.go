package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	voiceflowGeneralBaseURL  = "https://general-runtime.voiceflow.com"
	voiceflowRealtimeBaseURL = "https://realtime-api.voiceflow.com"
	voiceflowDefaultEnvAlias = "main"
)

type voiceflowExecutor struct {
	client      *http.Client
	baseURL     string
	realtimeURL string
	override    bool
}

func NewVoiceflowExecutor() *voiceflowExecutor {
	return &voiceflowExecutor{
		client: http.DefaultClient, baseURL: voiceflowGeneralBaseURL, realtimeURL: voiceflowRealtimeBaseURL,
	}
}

func (e *voiceflowExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	apiKey, projectID, alias, secret, err := voiceflowCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	if req.ActionID == "voiceflow.interact" {
		return e.interact(ctx, input, secret)
	}

	var baseURL, path, method string
	var body any
	switch req.ActionID {
	case "voiceflow.start_session":
		userID, err := providers.ProviderInputString(input, "userId")
		if err != nil {
			return nil, providers.ProviderRedactError(err, secret)
		}
		baseURL = e.baseURL
		method = http.MethodPost
		path = "/v4/project/" + providers.JSEncode(projectID) + "/environment/" + providers.JSEncode(voiceflowEnvironmentAlias(input, alias)) + "/session"
		body = map[string]any{"userID": userID}
	case "voiceflow.list_environments":
		baseURL = e.realtimeURL
		method = http.MethodGet
		path = "/v1alpha1/project/" + providers.JSEncode(projectID) + "/environments"
	case "voiceflow.query_knowledge_base":
		question, err := providers.ProviderInputString(input, "question")
		if err != nil {
			return nil, providers.ProviderRedactError(err, secret)
		}
		baseURL = e.baseURL
		method = http.MethodPost
		path = "/knowledge-base/query"
		payload := providers.ProviderPickMap(input,
			"instruction", "chunkLimit", "synthesis", "settings", "filters", "versionVariant")
		payload["projectID"] = projectID
		payload["question"] = question
		payload["projectEnvironmentIDOrAlias"] = voiceflowEnvironmentAlias(input, alias)
		body = providers.ProviderCompactMap(payload)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if e.override {
		baseURL = e.baseURL
	}
	payload, err := providers.ProviderCallJSON(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     strings.TrimRight(baseURL, "/") + path,
		Body:    body,
		Headers: map[string]string{"authorization": apiKey},
	}, "Voiceflow", secret)
	if err != nil {
		return nil, err
	}
	return voiceflowTransform(req.ActionID, payload)
}

func (e *voiceflowExecutor) interact(ctx context.Context, input map[string]any, secret string) (any, error) {
	sessionKey, err := providers.ProviderInputString(input, "sessionKey")
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	action, ok, err := providers.ProviderObject(input, "action")
	if err != nil || !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "action must be an object.")
	}
	body := providers.ProviderCompactMap(map[string]any{
		"action":    action,
		"variables": providers.ProviderNullableObject(input["variables"]),
		"state":     input["state"],
		"config":    providers.ProviderNullableObject(input["config"]),
	})
	payload, err := providers.ProviderCallJSON(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     strings.TrimRight(e.baseURL, "/") + "/v4/interact",
		Body:    body,
		Headers: map[string]string{"authorization": sessionKey},
	}, "Voiceflow", sessionKey)
	if err != nil {
		return nil, err
	}
	object, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Voiceflow returned an invalid payload.")
	}
	traces, _ := object["traces"].([]any)
	if traces == nil {
		traces = []any{}
	}
	return map[string]any{"traces": traces}, nil
}

func voiceflowCredential(credentials string) (apiKey, projectID, alias, secret string, err error) {
	apiKey, err = providers.ProviderAPIKey(credentials, "Voiceflow", true)
	if err != nil {
		return "", "", "", "", err
	}
	var credential struct {
		ProjectID        string `json:"projectId"`
		EnvironmentAlias string `json:"environmentAlias"`
		DefaultEnvAlias  string `json:"defaultEnvironmentAlias"`
	}
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return "", "", "", "", contract.Errorf(contract.ErrCredentialInvalid, "The Voiceflow Connection credential must be JSON with an apiKey.")
	}
	projectID = strings.TrimSpace(credential.ProjectID)
	if projectID == "" {
		return "", "", "", "", contract.Errorf(contract.ErrCredentialInvalid, "Voiceflow requires projectId in the Connection credential.")
	}
	alias = strings.TrimSpace(credential.EnvironmentAlias)
	if alias == "" {
		alias = strings.TrimSpace(credential.DefaultEnvAlias)
	}
	return apiKey, projectID, alias, apiKey, nil
}

func voiceflowEnvironmentAlias(input map[string]any, fallback string) string {
	if value := providers.ProviderOptionalString(input, "environmentAlias"); value != "" {
		return value
	}
	if fallback != "" {
		return fallback
	}
	return voiceflowDefaultEnvAlias
}

func voiceflowTransform(action string, payload any) (any, error) {
	object, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Voiceflow returned an invalid payload.")
	}
	switch action {
	case "voiceflow.start_session":
		key, _ := object["sessionKey"].(string)
		if key == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Voiceflow session response is missing sessionKey.")
		}
		return map[string]any{"sessionKey": key}, nil
	case "voiceflow.query_knowledge_base":
		duration, _ := object["duration"].(float64)
		tokens, _ := object["tokens"].(float64)
		chunks, _ := object["chunks"].([]any)
		if chunks == nil {
			chunks = []any{}
		}
		kind, _ := object["type"].(string)
		if kind == "" {
			kind = "completion"
		}
		model, _ := object["model"].(string)
		return map[string]any{
			"type": kind, "model": model, "output": providers.ProviderNullableString(object["output"]),
			"duration": duration, "tokens": tokens, "chunks": chunks, "raw": object,
		}, nil
	}
	data, ok := object["data"].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Voiceflow environments response is missing data.")
	}
	environments := make([]any, 0, len(data))
	for _, item := range data {
		environment, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Voiceflow environment item must be an object.")
		}
		traffic, _ := environment["trafficPercentage"].(float64)
		isMain, _ := environment["isMain"].(bool)
		environments = append(environments, map[string]any{
			"id":                 providers.ProviderNullableString(environment["id"]),
			"name":               providers.ProviderNullableString(environment["name"]),
			"alias":              providers.ProviderNullableString(environment["alias"]),
			"isMain":             isMain,
			"createdAt":          providers.ProviderNullableString(environment["createdAt"]),
			"draftVersionID":     providers.ProviderNullableString(environment["draftVersionID"]),
			"publishedVersionID": providers.ProviderNullableString(environment["publishedVersionID"]),
			"trafficPercentage":  traffic,
			"raw":                environment,
		})
	}
	return map[string]any{"environments": environments}, nil
}
