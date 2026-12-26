package devtools

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const triggerDevBaseURL = "https://api.trigger.dev"

type triggerDevExecutor struct {
	client  *http.Client
	baseURL string
}

func NewTriggerDevExecutor() *triggerDevExecutor {
	return &triggerDevExecutor{client: http.DefaultClient, baseURL: triggerDevBaseURL}
}

func (e *triggerDevExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	spec := providers.RESTSpec{
		Label:   "Trigger.dev",
		BaseURL: e.baseURL,
		Auth:    providers.APIKeyHeader("Authorization", "Bearer "),
		Headers: map[string]string{"accept": "application/json", "content-type": "application/json"},
		Message: func(payload any, status int) string {
			record, ok := payload.(map[string]any)
			if ok {
				switch err := record["error"].(type) {
				case string:
					if err != "" {
						return err
					}
				case map[string]any:
					for _, key := range []string{"message", "code"} {
						if text, ok := err[key].(string); ok && text != "" {
							return text
						}
					}
				}
				if message, ok := record["message"].(string); ok && message != "" {
					return message
				}
			}
			return "Trigger.dev request failed with HTTP " + strconv.Itoa(status)
		},
		StatusError: func(status int, message string) error {
			if status == http.StatusTooManyRequests {
				return providers.ProviderStatusError(http.StatusTooManyRequests, message)
			}
			if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict {
				return contract.Errorf(contract.ErrInvalidInput, "%s", message)
			}
			return providers.ProviderStatusError(http.StatusBadGateway, message)
		},
		Validate: func(action string, input map[string]any) error {
			switch action {
			case "trigger_dev.get_run", "trigger_dev.cancel_run", "trigger_dev.replay_run", "trigger_dev.get_run_result":
				if _, err := providers.ProviderInputString(input, "runId"); err != nil {
					return err
				}
			case "trigger_dev.trigger_task":
				if _, err := providers.ProviderInputString(input, "taskIdentifier"); err != nil {
					return err
				}
			}
			return nil
		},
		ExtraQuery: func(action string, input map[string]any) map[string]string {
			if action != "trigger_dev.list_runs" {
				return nil
			}
			query := map[string]string{}
			if value, ok, err := providers.ProviderOptionalInt(input, "pageSize"); err == nil && ok {
				query["page[size]"] = strconv.Itoa(value)
			}
			for inputKey, queryKey := range map[string]string{
				"pageAfter": "page[after]", "pageBefore": "page[before]",
				"createdFrom": "filter[createdAt][from]", "createdTo": "filter[createdAt][to]",
				"createdPeriod": "filter[createdAt][period]", "bulkAction": "filter[bulkAction]",
				"schedule": "filter[schedule]",
			} {
				if value := providers.ProviderOptionalString(input, inputKey); value != "" {
					query[queryKey] = value
				}
			}
			for inputKey, queryKey := range map[string]string{
				"statuses": "filter[status]", "taskIdentifiers": "filter[taskIdentifier]", "versions": "filter[version]",
			} {
				if items, ok := input[inputKey].([]any); ok && len(items) > 0 {
					parts := make([]string, 0, len(items))
					for _, item := range items {
						parts = append(parts, providers.ProviderQueryString(item))
					}
					query[queryKey] = strings.Join(parts, ",")
				}
			}
			if value, ok := input["isTest"].(bool); ok {
				query["filter[isTest]"] = strconv.FormatBool(value)
			}
			return query
		},
		Transform: func(action string, payload any, _ http.Header, _ map[string]any) (any, error) {
			record, ok := payload.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Trigger.dev response must be an object.")
			}
			if action == "trigger_dev.list_runs" {
				runs, _ := record["data"].([]any)
				if runs == nil {
					runs = []any{}
				}
				pagination, _ := record["pagination"].(map[string]any)
				if pagination == nil {
					pagination = map[string]any{}
				}
				return map[string]any{"runs": runs, "pagination": pagination}, nil
			}
			return record, nil
		},
		Routes: map[string]providers.RESTRoute{
			"trigger_dev.list_runs":      {Path: "/api/v1/runs"},
			"trigger_dev.get_run":        {Path: "/api/v3/runs/{runId}", PathParams: map[string]string{"runId": "runId"}},
			"trigger_dev.get_run_result": {Path: "/api/v1/runs/{runId}/result", PathParams: map[string]string{"runId": "runId"}},
			"trigger_dev.trigger_task": {
				Method: http.MethodPost, Path: "/api/v1/tasks/{taskIdentifier}/trigger",
				PathParams: map[string]string{"taskIdentifier": "taskIdentifier"},
				Body:       []string{"payload", "context", "options"},
			},
			"trigger_dev.cancel_run": {Method: http.MethodPost, Path: "/api/v2/runs/{runId}/cancel", PathParams: map[string]string{"runId": "runId"}},
			"trigger_dev.replay_run": {Method: http.MethodPost, Path: "/api/v1/runs/{runId}/replay", PathParams: map[string]string{"runId": "runId"}},
		},
	}
	return providers.ExecuteREST(ctx, e.client, spec, req)
}
