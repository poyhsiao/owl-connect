package productivity

import (
	"context"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const timecampBaseURL = "https://app.timecamp.com/third_party/api"

type timecampExecutor struct {
	client  *http.Client
	baseURL string
}

func NewTimecampExecutor() *timecampExecutor {
	return &timecampExecutor{client: http.DefaultClient, baseURL: timecampBaseURL}
}

func (e *timecampExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	spec := providers.RESTSpec{
		Label:   "TimeCamp",
		BaseURL: e.baseURL,
		Auth:    providers.APIKeyHeader("Authorization", "Bearer "),
		Message: func(payload any, _ int) string { return providers.ProviderRESTPayloadMessage(payload) },
		Validate: func(action string, input map[string]any) error {
			switch action {
			case "timecamp.list_time_entries":
				if !(input["from"] != nil && input["to"] != nil) && !(input["modifyFrom"] != nil && input["modifyTo"] != nil) {
					return contract.Errorf(contract.ErrInvalidInput, "Either from and to, or modifyFrom and modifyTo, are required.")
				}
			case "timecamp.create_time_entry":
				if input["duration"] == nil && !(input["startTime"] != nil && input["endTime"] != nil) {
					return contract.Errorf(contract.ErrInvalidInput, "Either duration or both startTime and endTime are required.")
				}
			case "timecamp.update_time_entry":
				found := false
				for _, key := range []string{"startTime", "endTime", "duration", "date", "note", "description", "invoiceId", "taskId", "billable"} {
					if input[key] != nil {
						found = true
						break
					}
				}
				if !found {
					return contract.Errorf(contract.ErrInvalidInput, "At least one time entry field is required.")
				}
			}
			return nil
		},
		Prepare: func(action string, input map[string]any) (map[string]any, error) {
			switch action {
			case "timecamp.create_time_entry":
				body := map[string]any{}
				for from, to := range map[string]string{
					"date": "date", "startTime": "start_time", "endTime": "end_time", "duration": "duration",
					"userId": "user_id", "taskId": "task_id", "tags": "tags", "note": "note",
					"description": "description", "billable": "billable",
				} {
					if value, ok := input[from]; ok {
						body[to] = value
					}
				}
				return body, nil
			case "timecamp.update_time_entry":
				body := map[string]any{"id": input["entryId"]}
				for from, to := range map[string]string{
					"startTime": "start_time", "endTime": "end_time", "duration": "duration", "date": "date",
					"note": "note", "description": "description", "invoiceId": "invoiceId", "taskId": "task_id",
					"billable": "billable",
				} {
					if value, ok := input[from]; ok {
						body[to] = value
					}
				}
				return body, nil
			case "timecamp.get_timer_status":
				return map[string]any{"action": "status"}, nil
			case "timecamp.start_timer":
				body := map[string]any{"action": "start"}
				for from, to := range map[string]string{"taskId": "task_id", "startedAt": "started_at"} {
					if value, ok := input[from]; ok {
						body[to] = value
					}
				}
				return body, nil
			case "timecamp.stop_timer":
				body := map[string]any{"action": "stop"}
				if value, ok := input["stoppedAt"]; ok {
					body["stopped_at"] = value
				}
				return body, nil
			}
			return input, nil
		},
		ExtraQuery: func(action string, input map[string]any) map[string]string {
			query := map[string]string{}
			setBool := func(param, field string) {
				if value, ok, err := providers.ProviderOptionalBool(input, field); err == nil && ok {
					if value {
						query[param] = "true"
					} else {
						query[param] = "false"
					}
				}
			}
			setString := func(param, field string) {
				if value := strings.TrimSpace(providers.ProviderOptionalString(input, field)); value != "" {
					query[param] = value
				}
			}
			switch action {
			case "timecamp.list_users":
				setBool("active_only", "activeOnly")
			case "timecamp.list_tasks":
				if ids, ok, err := providers.ProviderOptionalStrings(input, "taskIds"); err == nil && ok {
					query["task_id"] = strings.Join(ids, ",")
				}
				setString("external_task_id", "externalTaskId")
				setString("perms", "permissions")
				setString("status", "status")
				if minimal, ok, err := providers.ProviderOptionalBool(input, "minimal"); err == nil && ok {
					if minimal {
						query["minimal"] = "1"
					} else {
						query["minimal"] = "0"
					}
				}
				setBool("ignoreAdminRights", "ignoreAdminRights")
			case "timecamp.list_time_entries":
				setString("from", "from")
				setString("to", "to")
				setBool("billable", "billable")
				setString("modify_from", "modifyFrom")
				setString("modify_to", "modifyTo")
				if tags, ok, err := providers.ProviderOptionalStrings(input, "tagIds"); err == nil && ok {
					query["tags_filter[items][][tag]"] = strings.Join(tags, ",")
				}
				setBool("approvalMode", "approvalMode")
				setString("opt_fields", "optionalFields")
				setBool("include_project", "includeProject")
				setBool("include_rates", "includeRates")
				setBool("with_subtasks", "withSubtasks")
				setBool("ignoreInvoiced", "ignoreInvoiced")
				setBool("round_duration", "roundDuration")
				setBool("active_only", "activeOnly")
				if userIds, ok, err := providers.ProviderOptionalStrings(input, "userIds"); err == nil && ok {
					query["user_ids"] = strings.Join(userIds, ",")
				}
			}
			return query
		},
		Transform: func(action string, payload any, _ http.Header, _ map[string]any) (any, error) {
			if action == "timecamp.create_time_entry" {
				record, _ := payload.(map[string]any)
				if record == nil {
					record = map[string]any{}
				}
				return map[string]any{"entryId": record["entry_id"], "raw": record}, nil
			}
			if action == "timecamp.get_timer_status" || action == "timecamp.start_timer" || action == "timecamp.stop_timer" {
				return map[string]any{"timer": payload}, nil
			}
			if action == "timecamp.get_current_user" {
				return map[string]any{"user": payload}, nil
			}
			if action == "timecamp.update_time_entry" {
				return map[string]any{"timeEntry": payload}, nil
			}
			record, _ := payload.(map[string]any)
			switch action {
			case "timecamp.list_users":
				items, _ := payload.([]any)
				if items == nil {
					if list, ok := record["users"].([]any); ok {
						items = list
					} else {
						items = []any{}
					}
				}
				return map[string]any{"users": items}, nil
			case "timecamp.list_tasks":
				items, _ := record["tasks"].([]any)
				if items == nil {
					items = []any{}
				}
				return map[string]any{"tasks": items, "raw": payload}, nil
			case "timecamp.list_time_entries":
				items, _ := record["time_entries"].([]any)
				if items == nil {
					items = []any{}
				}
				return map[string]any{"timeEntries": items, "raw": payload}, nil
			}
			return payload, nil
		},
		Routes: map[string]providers.RESTRoute{
			"timecamp.get_current_user":  {Path: "/me"},
			"timecamp.list_users":        {Path: "/users"},
			"timecamp.list_tasks":        {Path: "/tasks"},
			"timecamp.list_time_entries": {Path: "/entries"},
			"timecamp.create_time_entry": {Method: http.MethodPost, Path: "/entries", ForwardInput: true},
			"timecamp.update_time_entry": {Method: http.MethodPut, Path: "/entries", ForwardInput: true},
			"timecamp.get_timer_status":  {Method: http.MethodPost, Path: "/timer", ForwardInput: true},
			"timecamp.start_timer":       {Method: http.MethodPost, Path: "/timer", ForwardInput: true},
			"timecamp.stop_timer":        {Method: http.MethodPost, Path: "/timer", ForwardInput: true},
		},
	}

	return providers.ExecuteREST(ctx, e.client, spec, req)
}
