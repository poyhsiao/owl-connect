package ai

import (
	"context"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const ringgAIBaseURL = "https://prod-api.ringg.ai/ca/api/v0"

type ringgAIExecutor struct {
	client  *http.Client
	baseURL string
}

func NewRinggAIExecutor() *ringgAIExecutor {
	return &ringgAIExecutor{client: http.DefaultClient, baseURL: ringgAIBaseURL}
}

func (e *ringgAIExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	spec := providers.RESTSpec{
		Label:   "Ringg AI",
		BaseURL: e.baseURL,
		Auth:    providers.APIKeyHeader("X-API-KEY", ""),
		Headers: map[string]string{"content-type": "application/json"},
		Message: func(payload any, _ int) string { return providers.ProviderRESTPayloadMessage(payload) },
		Validate: func(action string, input map[string]any) error {
			if action == "ringg_ai.get_assistant" {
				_, err := providers.ProviderInputString(input, "id")
				return err
			}
			if action == "ringg_ai.initiate_call" {
				for _, key := range []string{"name", "mobile_number", "agent_id"} {
					if _, err := providers.ProviderInputString(input, key); err != nil {
						return err
					}
				}
			}
			if action == "ringg_ai.get_call" {
				_, err := providers.ProviderInputString(input, "id")
				return err
			}

			return nil
		},
		ResolvePath: func(action, path string, input map[string]any) (string, error) {
			if !strings.Contains(path, "__ID__") {
				return path, nil
			}
			id, err := providers.ProviderInputString(input, "id")
			if err != nil {
				return "", err
			}

			return strings.ReplaceAll(path, "__ID__", providers.JSEncode(id)), nil
		},
		Routes: map[string]providers.RESTRoute{
			"ringg_ai.get_workspace":          {Path: "/workspace", ForwardQuery: true},
			"ringg_ai.list_assistants":        {Path: "/agent/all", ForwardQuery: true},
			"ringg_ai.get_assistant":          {Path: "/agent/__ID__"},
			"ringg_ai.list_voices":            {Path: "/agent/voices", ForwardQuery: true},
			"ringg_ai.list_workspace_numbers": {Path: "/workspace/numbers", ForwardQuery: true},
			"ringg_ai.initiate_call":          {Method: http.MethodPost, Path: "/calling/outbound/individual", ForwardInput: true},
			"ringg_ai.list_calls":             {Path: "/calling/history", ForwardQuery: true},
			"ringg_ai.get_call":               {Path: "/calling/call-details", ForwardQuery: true},
		},
	}

	return providers.ExecuteREST(ctx, e.client, spec, req)
}
