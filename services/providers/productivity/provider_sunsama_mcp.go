package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const sunsamamcpAPIBaseURL = "https://api.sunsama.com"

type SunsamaMCPRoute struct {
	Method        string
	Path          string
	PathKeys      []string
	PathMap       map[string]string
	Query         []string
	QueryMap      map[string]string
	FixedQuery    map[string]string
	Body          []string
	BodyMap       map[string]string
	FixedBody     map[string]any
	BodyObject    string
	ExtraRequired []string
	OutputKey     string
	QueryJSON     []string
	QueryCSV      []string
	BodyCSV       []string
}

var sunsamamcpRequiredFields = map[string][]string{
	"sunsama_mcp.accept_meeting_invite":                          []string{"eventId"},
	"sunsama_mcp.add_subtasks_to_task":                           []string{"taskId", "subtasks"},
	"sunsama_mcp.add_task_to_channel":                            []string{"taskId", "channel"},
	"sunsama_mcp.align_task_with_objective":                      []string{"taskId", "objectiveId"},
	"sunsama_mcp.append_task_notes":                              []string{"taskId", "notes"},
	"sunsama_mcp.call_tool":                                      []string{"toolName"},
	"sunsama_mcp.change_backlog_folder":                          []string{"taskIds"},
	"sunsama_mcp.create_calendar_event":                          []string{"title", "startDate"},
	"sunsama_mcp.create_channel":                                 []string{"channelName"},
	"sunsama_mcp.create_task":                                    nil,
	"sunsama_mcp.create_weekly_objective":                        []string{"title", "weekStartDay"},
	"sunsama_mcp.decline_meeting_invite":                         []string{"eventId"},
	"sunsama_mcp.delete_all_incomplete_recurring_task_instances": []string{"taskId"},
	"sunsama_mcp.delete_calendar_event":                          []string{"eventId"},
	"sunsama_mcp.delete_channel":                                 []string{"channelId"},
	"sunsama_mcp.delete_task":                                    []string{"taskId"},
	"sunsama_mcp.edit_subtask_title":                             []string{"taskId", "subtaskId", "newTitle"},
	"sunsama_mcp.edit_task_due_date":                             []string{"taskId"},
	"sunsama_mcp.edit_task_notes":                                []string{"taskId", "notes"},
	"sunsama_mcp.edit_task_recurrence_rule":                      []string{"taskId", "recurrenceRule"},
	"sunsama_mcp.edit_task_time_estimate":                        []string{"taskId", "timeEstimate"},
	"sunsama_mcp.edit_task_title":                                []string{"taskId", "title"},
	"sunsama_mcp.get_archived_tasks":                             nil,
	"sunsama_mcp.get_backlog_tasks":                              nil,
	"sunsama_mcp.get_daily_highlights":                           nil,
	"sunsama_mcp.get_help_article":                               []string{"articleId"},
	"sunsama_mcp.get_task_by_id":                                 []string{"taskId"},
	"sunsama_mcp.get_task_time_estimate":                         []string{"title"},
	"sunsama_mcp.import_task_from_calendar_event":                []string{"eventId"},
	"sunsama_mcp.list_help_articles":                             nil,
	"sunsama_mcp.list_resources":                                 nil,
	"sunsama_mcp.list_tools":                                     nil,
	"sunsama_mcp.mark_subtask_as_completed":                      []string{"taskId", "subtaskId"},
	"sunsama_mcp.mark_subtask_as_incomplete":                     []string{"taskId", "subtaskId"},
	"sunsama_mcp.mark_task_as_completed":                         []string{"taskId", "finishedDay"},
	"sunsama_mcp.mark_task_as_incomplete":                        []string{"taskId"},
	"sunsama_mcp.move_calendar_event":                            []string{"eventId", "startDate", "isAllDay"},
	"sunsama_mcp.move_task_from_backlog":                         []string{"taskId", "calendarDay"},
	"sunsama_mcp.move_task_to_backlog":                           []string{"taskId"},
	"sunsama_mcp.move_task_to_day":                               []string{"taskId", "calendarDay"},
	"sunsama_mcp.read_resource":                                  []string{"uri"},
	"sunsama_mcp.rename_channel":                                 []string{"channelId", "newName"},
	"sunsama_mcp.reorder_tasks":                                  []string{"taskIds", "calendarDay"},
	"sunsama_mcp.reposition_task_in_backlog":                     []string{"taskId", "timeBucket"},
	"sunsama_mcp.restore_task":                                   []string{"taskId"},
	"sunsama_mcp.search_channels":                                []string{"searchText"},
	"sunsama_mcp.search_tasks":                                   []string{"searchTerm"},
	"sunsama_mcp.set_backlog_priority":                           []string{"taskId", "backlogPriority"},
	"sunsama_mcp.set_calendar_event_allow_task_projections":      []string{"eventId", "allowTasksProjectedAtSameTime"},
	"sunsama_mcp.set_daily_priority":                             []string{"taskId", "dailyPriority"},
	"sunsama_mcp.set_shutdown_time":                              []string{"calendarDay", "hour", "minute"},
	"sunsama_mcp.start_task_timer":                               []string{"taskId"},
	"sunsama_mcp.stop_task_timer":                                []string{"taskId"},
	"sunsama_mcp.timebox_a_task_to_calendar":                     []string{"taskId", "startDate", "startTime"},
	"sunsama_mcp.toggle_auto_import_events":                      []string{"enabled"},
	"sunsama_mcp.unarchive_task":                                 []string{"taskId", "calendarDay"},
	"sunsama_mcp.update_all_incomplete_recurring_task_instances": []string{"taskId"},
	"sunsama_mcp.update_calendar_preferences":                    []string{"calendarId"},
	"sunsama_mcp.update_import_event_filters":                    []string{"excludedEventFilters"},
}

var sunsamamcpRoutes = map[string]SunsamaMCPRoute{
	"sunsama_mcp.accept_meeting_invite": {
		Method: "POST",
		Path:   "/accept-meeting-invite",
		Body:   []string{"eventId"},
	},
	"sunsama_mcp.add_subtasks_to_task": {
		Method: "POST",
		Path:   "/add-subtasks-to-task",
		Body:   []string{"taskId", "subtasks"},
	},
	"sunsama_mcp.add_task_to_channel": {
		Method: "POST",
		Path:   "/add-task-to-channel",
		Body:   []string{"taskId", "channel"},
	},
	"sunsama_mcp.align_task_with_objective": {
		Method: "POST",
		Path:   "/align-task-with-objective",
		Body:   []string{"taskId", "objectiveId"},
	},
	"sunsama_mcp.append_task_notes": {
		Method: "POST",
		Path:   "/append-task-notes",
		Body:   []string{"taskId", "notes"},
	},
	"sunsama_mcp.call_tool": {
		Method: "POST",
		Path:   "/call-tool",
		Body:   []string{"toolName", "arguments"},
	},
	"sunsama_mcp.change_backlog_folder": {
		Method: "POST",
		Path:   "/change-backlog-folder",
		Body:   []string{"taskIds", "folderId"},
	},
	"sunsama_mcp.create_calendar_event": {
		Method: "POST",
		Path:   "/create-calendar-event",
		Body:   []string{"title", "startDate", "startTime", "duration", "isAllDay", "description", "calendarId"},
	},
	"sunsama_mcp.create_channel": {
		Method: "POST",
		Path:   "/create-channel",
		Body:   []string{"channelName", "categoryName", "isPersonal"},
	},
	"sunsama_mcp.create_task": {
		Method: "POST",
		Path:   "/create-task",
		Body:   []string{"title", "notes", "timeEstimate", "objectiveId", "day", "backlog", "channel", "position", "subtasks", "recurrenceRule", "recurringTaskStartTime", "isRecurringTaskStartTimeOnlyAnEstimate", "backlogPriority", "dailyPriority", "integration", "integrationUrl"},
	},
	"sunsama_mcp.create_weekly_objective": {
		Method: "POST",
		Path:   "/create-weekly-objective",
		Body:   []string{"title", "weekStartDay", "timeEstimate", "channel"},
	},
	"sunsama_mcp.decline_meeting_invite": {
		Method: "POST",
		Path:   "/decline-meeting-invite",
		Body:   []string{"eventId"},
	},
	"sunsama_mcp.delete_all_incomplete_recurring_task_instances": {
		Method: "DELETE",
		Path:   "/delete-all-incomplete-recurring-task-instances",
		Body:   []string{"taskId", "afterDate"},
	},
	"sunsama_mcp.delete_calendar_event": {
		Method: "DELETE",
		Path:   "/delete-calendar-event",
		Body:   []string{"eventId"},
	},
	"sunsama_mcp.delete_channel": {
		Method: "DELETE",
		Path:   "/delete-channel",
		Body:   []string{"channelId"},
	},
	"sunsama_mcp.delete_task": {
		Method: "DELETE",
		Path:   "/delete-task",
		Body:   []string{"taskId"},
	},
	"sunsama_mcp.edit_subtask_title": {
		Method: "PATCH",
		Path:   "/edit-subtask-title",
		Body:   []string{"taskId", "subtaskId", "newTitle"},
	},
	"sunsama_mcp.edit_task_due_date": {
		Method: "PATCH",
		Path:   "/edit-task-due-date",
		Body:   []string{"taskId", "dueDate"},
	},
	"sunsama_mcp.edit_task_notes": {
		Method: "PATCH",
		Path:   "/edit-task-notes",
		Body:   []string{"taskId", "notes"},
	},
	"sunsama_mcp.edit_task_recurrence_rule": {
		Method: "PATCH",
		Path:   "/edit-task-recurrence-rule",
		Body:   []string{"taskId", "recurrenceRule", "firstOccurrenceOnOrAfter", "deleteOldInstancesAfter", "startTime", "isStartTimeOnlyAnEstimate"},
	},
	"sunsama_mcp.edit_task_time_estimate": {
		Method: "PATCH",
		Path:   "/edit-task-time-estimate",
		Body:   []string{"taskId", "timeEstimate", "subtaskId"},
	},
	"sunsama_mcp.edit_task_title": {
		Method: "PATCH",
		Path:   "/edit-task-title",
		Body:   []string{"taskId", "title"},
	},
	"sunsama_mcp.get_archived_tasks": {
		Method: "GET",
		Path:   "/get-archived-tasks",
		Query:  []string{"offset"},
	},
	"sunsama_mcp.get_backlog_tasks": {
		Method: "GET",
		Path:   "/get-backlog-tasks",
		Query:  []string{"page"},
	},
	"sunsama_mcp.get_daily_highlights": {
		Method: "GET",
		Path:   "/get-daily-highlights",
	},
	"sunsama_mcp.get_help_article": {
		Method: "GET",
		Path:   "/get-help-article",
		Query:  []string{"articleId"},
	},
	"sunsama_mcp.get_task_by_id": {
		Method: "GET",
		Path:   "/get-task-by-id",
		Query:  []string{"taskId"},
	},
	"sunsama_mcp.get_task_time_estimate": {
		Method: "GET",
		Path:   "/get-task-time-estimate",
		Query:  []string{"title"},
	},
	"sunsama_mcp.import_task_from_calendar_event": {
		Method: "POST",
		Path:   "/import-task-from-calendar-event",
		Body:   []string{"eventId"},
	},
	"sunsama_mcp.list_help_articles": {
		Method: "GET",
		Path:   "/list-help-articles",
	},
	"sunsama_mcp.list_resources": {
		Method: "GET",
		Path:   "/list-resources",
	},
	"sunsama_mcp.list_tools": {
		Method: "GET",
		Path:   "/list-tools",
	},
	"sunsama_mcp.mark_subtask_as_completed": {
		Method: "POST",
		Path:   "/mark-subtask-as-completed",
		Body:   []string{"taskId", "subtaskId"},
	},
	"sunsama_mcp.mark_subtask_as_incomplete": {
		Method: "POST",
		Path:   "/mark-subtask-as-incomplete",
		Body:   []string{"taskId", "subtaskId"},
	},
	"sunsama_mcp.mark_task_as_completed": {
		Method: "POST",
		Path:   "/mark-task-as-completed",
		Body:   []string{"taskId", "finishedDay"},
	},
	"sunsama_mcp.mark_task_as_incomplete": {
		Method: "POST",
		Path:   "/mark-task-as-incomplete",
		Body:   []string{"taskId"},
	},
	"sunsama_mcp.move_calendar_event": {
		Method: "POST",
		Path:   "/move-calendar-event",
		Body:   []string{"eventId", "startDate", "isAllDay", "startTime", "duration"},
	},
	"sunsama_mcp.move_task_from_backlog": {
		Method: "POST",
		Path:   "/move-task-from-backlog",
		Body:   []string{"taskId", "calendarDay", "sortOrder"},
	},
	"sunsama_mcp.move_task_to_backlog": {
		Method: "POST",
		Path:   "/move-task-to-backlog",
		Body:   []string{"taskId"},
	},
	"sunsama_mcp.move_task_to_day": {
		Method: "POST",
		Path:   "/move-task-to-day",
		Body:   []string{"taskId", "calendarDay", "sortOrder"},
	},
	"sunsama_mcp.read_resource": {
		Method: "GET",
		Path:   "/read-resource",
		Query:  []string{"uri"},
	},
	"sunsama_mcp.rename_channel": {
		Method: "POST",
		Path:   "/rename-channel",
		Body:   []string{"channelId", "newName"},
	},
	"sunsama_mcp.reorder_tasks": {
		Method: "POST",
		Path:   "/reorder-tasks",
		Body:   []string{"taskIds", "calendarDay"},
	},
	"sunsama_mcp.reposition_task_in_backlog": {
		Method: "POST",
		Path:   "/reposition-task-in-backlog",
		Body:   []string{"taskId", "timeBucket", "position"},
	},
	"sunsama_mcp.restore_task": {
		Method: "POST",
		Path:   "/restore-task",
		Body:   []string{"taskId"},
	},
	"sunsama_mcp.search_channels": {
		Method: "GET",
		Path:   "/search-channels",
		Query:  []string{"searchText"},
	},
	"sunsama_mcp.search_tasks": {
		Method: "GET",
		Path:   "/search-tasks",
		Query:  []string{"searchTerm"},
	},
	"sunsama_mcp.set_backlog_priority": {
		Method: "PATCH",
		Path:   "/set-backlog-priority",
		Body:   []string{"taskId", "backlogPriority"},
	},
	"sunsama_mcp.set_calendar_event_allow_task_projections": {
		Method: "PATCH",
		Path:   "/set-calendar-event-allow-task-projections",
		Body:   []string{"eventId", "allowTasksProjectedAtSameTime"},
	},
	"sunsama_mcp.set_daily_priority": {
		Method: "PATCH",
		Path:   "/set-daily-priority",
		Body:   []string{"taskId", "dailyPriority"},
	},
	"sunsama_mcp.set_shutdown_time": {
		Method: "PATCH",
		Path:   "/set-shutdown-time",
		Body:   []string{"calendarDay", "hour", "minute", "addToTheCalendar"},
	},
	"sunsama_mcp.start_task_timer": {
		Method: "POST",
		Path:   "/start-task-timer",
		Body:   []string{"taskId", "subtaskId"},
	},
	"sunsama_mcp.stop_task_timer": {
		Method: "POST",
		Path:   "/stop-task-timer",
		Body:   []string{"taskId", "subtaskId"},
	},
	"sunsama_mcp.timebox_a_task_to_calendar": {
		Method: "POST",
		Path:   "/timebox-a-task-to-calendar",
		Body:   []string{"taskId", "startDate", "startTime", "duration"},
	},
	"sunsama_mcp.toggle_auto_import_events": {
		Method: "POST",
		Path:   "/toggle-auto-import-events",
		Body:   []string{"enabled"},
	},
	"sunsama_mcp.unarchive_task": {
		Method: "POST",
		Path:   "/unarchive-task",
		Body:   []string{"taskId", "calendarDay", "sortOrder"},
	},
	"sunsama_mcp.update_all_incomplete_recurring_task_instances": {
		Method: "PATCH",
		Path:   "/update-all-incomplete-recurring-task-instances",
		Body:   []string{"taskId", "updateType"},
	},
	"sunsama_mcp.update_calendar_preferences": {
		Method: "PATCH",
		Path:   "/update-calendar-preferences",
		Body:   []string{"calendarId", "isDefaultForTasks", "isDefaultForEvents", "includedInAutoImportingOfEvents"},
	},
	"sunsama_mcp.update_import_event_filters": {
		Method: "PATCH",
		Path:   "/update-import-event-filters",
		Body:   []string{"excludedEventFilters"},
	},
}

type SunsamaMCPExecutor struct {
	client   *http.Client
	baseURL  string
	tokenURL string
}

func NewSunsamaMCPExecutor() *SunsamaMCPExecutor {
	return &SunsamaMCPExecutor{client: http.DefaultClient, baseURL: sunsamamcpAPIBaseURL, tokenURL: "https://api.sunsama.com/oauth/token"}
}

func (e *SunsamaMCPExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := sunsamamcpRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	credential, err := providers.ReadOAuth2Credential(req.Credentials, "Sunsama MCP")
	if err != nil {
		return nil, err
	}
	secrets := credential.Secrets()
	tokenEndpoint := "https://api.sunsama.com/oauth/token"
	if credential.TokenURL != "" {
		tokenEndpoint = credential.TokenURL
	}
	token, err := providers.OAuth2AccessToken(ctx, e.client, "Sunsama MCP", providers.OAuth2TokenExchange{
		URL: tokenEndpoint,
	}, credential)
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range sunsamamcpRequiredFields[req.ActionID] {
		if err := sunsamamcpRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := sunsamamcpRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := sunsamamcpPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := sunsamamcpPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+segment+"}", value)
	}
	query := url.Values{}
	for key, value := range route.FixedQuery {
		query.Set(key, value)
	}
	for _, key := range route.Query {
		if value, ok := input[key]; ok && value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	for key, field := range route.QueryMap {
		if value, ok := input[field]; ok && value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	for _, key := range route.QueryJSON {
		if value, ok := input[key]; ok && value != nil {
			encoded, err := json.Marshal(value)
			if err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be JSON-serializable.", key)
			}
			query.Set(key, string(encoded))
		}
	}

	for _, key := range route.QueryCSV {
		if value, ok := input[key]; ok && value != nil {
			if items, ok := value.([]any); ok {
				parts := make([]string, 0, len(items))
				for _, item := range items {
					parts = append(parts, providers.ProviderStringValue(item))
				}
				query.Set(key, strings.Join(parts, ","))
			} else {
				query.Set(key, providers.ProviderStringValue(value))
			}
		}
	}
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	method := route.Method
	if method == "" {
		method = http.MethodGet
	}
	headers := map[string]string{"accept": "application/json", "authorization": "Bearer " + token}

	body, err := sunsamamcpBuildBody(input, route)
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secrets...)
	}

	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secrets...)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactAll(providers.ProviderUpstreamError(raw, status, "", "Sunsama MCP"), secrets...)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "Sunsama MCP"+" returned invalid JSON."), secrets...)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactAll(providers.ProviderStatusError(http.StatusBadGateway, "Sunsama MCP"+" returned invalid JSON."), secrets...)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func sunsamamcpBuildBody(input map[string]any, route SunsamaMCPRoute) (any, error) {
	var payload map[string]any
	if route.BodyObject != "" {
		value, ok := input[route.BodyObject].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an object.", route.BodyObject)
		}
		payload = map[string]any{}
		for k, v := range value {
			payload[k] = v
		}
	} else {
		payload = map[string]any{}
	}
	for key, value := range route.FixedBody {
		payload[key] = value
	}
	for _, key := range route.Body {
		if value, ok := input[key]; ok && value != nil {
			payload[key] = value
		}
	}
	for key, field := range route.BodyMap {
		if value, ok := input[field]; ok && value != nil {
			payload[key] = value
		}
	}
	for _, key := range route.BodyCSV {
		if value, ok := payload[key].([]any); ok {
			parts := make([]string, 0, len(value))
			for _, item := range value {
				parts = append(parts, providers.ProviderStringValue(item))
			}
			payload[key] = strings.Join(parts, ",")
		}
	}
	if len(payload) == 0 {
		return nil, nil
	}
	return payload, nil
}

func sunsamamcpRequireField(input map[string]any, name string) error {
	value, ok := input[name]
	if !ok || value == nil {
		return contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
	}
	switch typed := value.(type) {
	case string:
		if strings.TrimSpace(typed) == "" {
			return contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
		}
	case []any:
		if len(typed) == 0 {
			return contract.Errorf(contract.ErrInvalidInput, "%s must not be empty.", name)
		}
	case map[string]any:
		if len(typed) == 0 {
			return contract.Errorf(contract.ErrInvalidInput, "%s must not be empty.", name)
		}
	}
	return nil
}

func sunsamamcpPathValue(input map[string]any, name string) (string, error) {
	if err := sunsamamcpRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}
