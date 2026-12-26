package productivity

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const exhibitdayBaseURL = "https://api.exhibitday.com/v1"

type exhibitdayExecutor struct {
	client  *http.Client
	baseURL string
}

func NewExhibitdayExecutor() *exhibitdayExecutor {
	return &exhibitdayExecutor{client: http.DefaultClient, baseURL: exhibitdayBaseURL}
}

var exhibitdayActions = map[string]bool{
	"exhibitday.list_events":  true,
	"exhibitday.get_event":    true,
	"exhibitday.create_event": true,
	"exhibitday.update_event": true,
	"exhibitday.delete_event": true,
	"exhibitday.list_tasks":   true,
	"exhibitday.get_task":     true,
	"exhibitday.create_task":  true,
	"exhibitday.update_task":  true,
	"exhibitday.delete_task":  true,
}

func (e *exhibitdayExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !exhibitdayActions[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "ExhibitDay", providers.APIKeyHeader("api_key", ""))
	if err != nil {
		return nil, err
	}

	action := strings.TrimPrefix(req.ActionID, "exhibitday.")
	method := http.MethodGet
	path := ""
	var parameters map[string]any

	switch action {
	case "list_events":
		path = "/events/"
		parameters = exhibitdayCompact(map[string]any{
			"filter_by_event_name_contains_text":            req.Input["nameContains"],
			"filter_by_start_date_greater_than_or_equal_to": req.Input["startDateFrom"],
			"filter_by_start_date_smaller_than_or_equal_to": req.Input["startDateTo"],
			"filter_by_end_date_greater_than_or_equal_to":   req.Input["endDateFrom"],
			"filter_by_end_date_smaller_than_or_equal_to":   req.Input["endDateTo"],
			"filter_by_event_participation_type_id":         req.Input["participationTypeId"],
			"filter_by_event_format_id":                     req.Input["formatId"],
			"filter_by_event_star_rating":                   req.Input["starRating"],
			"filter_by_event_tag":                           req.Input["tag"],
			"filter_by_integration_metadata_field_1":        req.Input["integrationMetadata1"],
			"hydrate_tasks":                                 req.Input["includeTasks"],
			"hydrate_task_sections_list":                    req.Input["includeTaskSections"],
			"hydrate_custom_fields":                         req.Input["includeCustomFields"],
		})
	case "get_event":
		id, err := exhibitdayID(req.Input, "eventId")
		if err != nil {
			return nil, err
		}
		path, parameters = "/events/info", map[string]any{"id": id}
	case "create_event":
		if _, err := providers.ProviderInputString(req.Input, "name"); err != nil {
			return nil, err
		}
		if _, err := providers.ProviderInputString(req.Input, "startDate"); err != nil {
			return nil, err
		}
		if _, err := providers.ProviderInputString(req.Input, "endDate"); err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/events/"
		parameters = exhibitdayEventFields(req.Input)
	case "update_event":
		if _, err := exhibitdayID(req.Input, "eventId"); err != nil {
			return nil, err
		}
		fields := exhibitdayCompact(exhibitdayMerge(exhibitdayEventFields(req.Input), exhibitdayExtendedEventFields(req.Input)))
		if len(fields) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "update_event requires at least one field to update.")
		}
		fields["id"] = req.Input["eventId"]
		method, path, parameters = http.MethodPatch, "/events/", fields
	case "delete_event":
		id, err := exhibitdayID(req.Input, "eventId")
		if err != nil {
			return nil, err
		}
		method, path, parameters = http.MethodDelete, "/events/", map[string]any{"id": id}
	case "list_tasks":
		path = "/tasks/"
		parameters = exhibitdayCompact(map[string]any{
			"filter_by_event_id":                          req.Input["eventId"],
			"filter_by_general_tasks_only":                req.Input["generalOnly"],
			"filter_by_incomplete_only":                   req.Input["incompleteOnly"],
			"filter_by_completed_only":                    req.Input["completedOnly"],
			"filter_by_no_due_date":                       req.Input["noDueDate"],
			"filter_by_due_date_greater_than_or_equal_to": req.Input["dueDateFrom"],
			"filter_by_due_date_smaller_than_or_equal_to": req.Input["dueDateTo"],
			"filter_by_has_assignee":                      req.Input["hasAssignee"],
			"filter_by_assignee_user_id":                  req.Input["assigneeUserId"],
			"filter_by_task_name_contains_text":           req.Input["nameContains"],
			"filter_by_integration_metadata_field_1":      req.Input["integrationMetadata1"],
			"hydrate_task_comments":                       req.Input["includeComments"],
		})
	case "get_task":
		id, err := exhibitdayID(req.Input, "taskId")
		if err != nil {
			return nil, err
		}
		path, parameters = "/tasks/info", map[string]any{"id": id}
	case "create_task":
		if _, err := providers.ProviderInputString(req.Input, "name"); err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/tasks/"
		parameters = exhibitdayTaskFields(req.Input)
	case "update_task":
		if _, err := exhibitdayID(req.Input, "taskId"); err != nil {
			return nil, err
		}
		fields := exhibitdayCompact(exhibitdayTaskFields(req.Input))
		delete(fields, "event_id")
		if len(fields) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "update_task requires at least one field to update.")
		}
		fields["id"] = req.Input["taskId"]
		method, path, parameters = http.MethodPatch, "/tasks/", fields
	case "delete_task":
		id, err := exhibitdayID(req.Input, "taskId")
		if err != nil {
			return nil, err
		}
		method, path, parameters = http.MethodDelete, "/tasks/", map[string]any{"id": id}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	call := providers.ProviderCall{
		Method:  method,
		URL:     target,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	}
	if method == http.MethodGet || method == http.MethodDelete {
		query := url.Values{}
		for key, value := range parameters {
			query.Set(key, providers.ProviderStringValue(value))
		}
		if len(query) > 0 {
			call.URL += "?" + query.Encode()
		}
	} else {
		call.Body = parameters
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, exhibitdayErrorMessage(raw)), secret)
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "ExhibitDay returned invalid JSON."), secret)
	}
	return map[string]any{"data": value}, nil
}

func exhibitdayEventFields(input map[string]any) map[string]any {
	return exhibitdayCompact(map[string]any{
		"name": input["name"], "start_date": input["startDate"], "end_date": input["endDate"],
		"format_id": input["formatId"], "participation_type_id": input["participationTypeId"],
		"integration_metadata_field_1": input["integrationMetadata1"],
		"integration_metadata_field_2": input["integrationMetadata2"],
	})
}

func exhibitdayExtendedEventFields(input map[string]any) map[string]any {
	tags, _ := input["tags"].([]any)
	var joined string
	if len(tags) > 0 {
		items := make([]string, 0, len(tags))
		for _, tag := range tags {
			if text, ok := tag.(string); ok && strings.TrimSpace(text) != "" {
				items = append(items, strings.TrimSpace(text))
			}
		}
		joined = strings.Join(items, ",")
	}
	fields := exhibitdayCompact(map[string]any{
		"star_rating": input["starRating"], "website_url": input["websiteUrl"],
		"venue_name": input["venueName"], "venue_address": input["venueAddress"], "event_notes": input["eventNotes"],
	})
	if joined != "" {
		fields["event_tags"] = joined
	}
	return fields
}

func exhibitdayID(input map[string]any, field string) (string, error) {
	value := providers.ProviderStringValue(input[field])
	if value == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s is required.", field)
	}
	return value, nil
}

func exhibitdayTaskFields(input map[string]any) map[string]any {
	return exhibitdayCompact(map[string]any{
		"name": input["name"], "event_id": input["eventId"], "task_section_id": input["taskSectionId"],
		"is_completed": input["completed"], "due_date": input["dueDate"],
		"assignee_user_id": input["assigneeUserId"], "details": input["details"],
		"integration_metadata_field_1": input["integrationMetadata1"],
		"integration_metadata_field_2": input["integrationMetadata2"],
	})
}

func exhibitdayMerge(left, right map[string]any) map[string]any {
	out := make(map[string]any, len(left)+len(right))
	for key, value := range left {
		out[key] = value
	}
	for key, value := range right {
		out[key] = value
	}
	return out
}

func exhibitdayCompact(input map[string]any) map[string]any {
	out := make(map[string]any, len(input))
	for key, value := range input {
		if value != nil {
			out[key] = value
		}
	}
	return out
}

func exhibitdayErrorMessage(raw []byte) string {
	object, err := providers.ProviderJSONObject(raw, "")
	if err != nil {
		return ""
	}
	for _, key := range []string{"message", "error", "detail"} {
		if message := providers.ProviderOptionalString(object, key); message != "" {
			return message
		}
	}
	return ""
}
