package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const metatextaiAPIBaseURL = "https://guard-api.metatext.ai"

type metatextaiExecutor struct {
	client  *http.Client
	baseURL string
}

func NewMetatextaiExecutor() *metatextaiExecutor {
	return &metatextaiExecutor{client: http.DefaultClient, baseURL: metatextaiAPIBaseURL}
}

func (e *metatextaiExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "metatextai.list_policies", "metatextai.create_policy", "metatextai.evaluate", "metatextai.run_test_scan":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "MetatextAI", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	var credential struct {
		ApplicationID string `json:"applicationId"`
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil || strings.TrimSpace(credential.ApplicationID) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The MetatextAI Connection credential needs an applicationId.")
	}
	applicationID := strings.TrimSpace(credential.ApplicationID)

	var method, path string
	var body map[string]any
	switch req.ActionID {
	case "metatextai.list_policies":
		method, path = http.MethodGet, "/v1/applications/"+providers.JSEncode(applicationID)+"/policies"
	case "metatextai.create_policy":
		method, path = http.MethodPost, "/v1/applications/"+providers.JSEncode(applicationID)+"/policies"
		body = map[string]any{}
		if name := providers.ProviderOptionalString(req.Input, "name"); name != "" {
			body["name"] = name
		}
		if policyType := providers.ProviderOptionalString(req.Input, "type"); policyType != "" {
			body["type"] = policyType
		}
		if target, ok := req.Input["target"].([]any); ok {
			body["target"] = target
		}
		if rule, ok := req.Input["rule"].(map[string]any); ok {
			body["rule"] = rule
		}
	case "metatextai.evaluate":
		method, path = http.MethodPost, "/v1/evaluate"
		body = map[string]any{"application": applicationID}
		if messages, ok := req.Input["messages"].([]any); ok {
			body["messages"] = messages
		}
		if policyIDs, ok := req.Input["policyIds"].([]any); ok {
			body["policy_ids"] = policyIDs
		}
		for inputName, field := range map[string]string{"failFast": "fail_fast", "correctionEnabled": "correction_enabled", "overrideResponse": "override_response"} {
			if value, ok := req.Input[inputName]; ok && value != nil {
				body[field] = value
			}
		}
	default:
		method, path = http.MethodPost, "/v1/tests/run-scan"
		body = map[string]any{"application": applicationID}
		if probes, ok := req.Input["probes"].([]any); ok {
			body["probes"] = probes
		}
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     strings.TrimRight(e.baseURL, "/") + path,
		Body:    body,
		Headers: map[string]string{"Authorization": auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, err.Error()), secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(
			providers.ProviderStatusError(status, metatextaiErrorMessage(payload)), secret)
	}
	if req.ActionID == "metatextai.list_policies" {
		if _, ok := payload.([]any); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "MetatextAI policies response was not an array.")
		}
		return map[string]any{"policies": payload}, nil
	}
	key := "result"
	if req.ActionID == "metatextai.create_policy" {
		key = "policy"
	}
	return map[string]any{key: payload}, nil
}

func metatextaiErrorMessage(payload any) string {
	object, ok := payload.(map[string]any)
	if !ok {
		return "MetatextAI request failed."
	}
	for _, key := range []string{"message", "error", "detail"} {
		if text, ok := object[key].(string); ok && strings.TrimSpace(text) != "" {
			return text
		}
	}
	return "MetatextAI request failed."
}
