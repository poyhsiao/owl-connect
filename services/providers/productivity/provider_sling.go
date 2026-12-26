package productivity

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const slingAPIBaseURL = "https://api.getsling.com/v1"

type slingExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSlingExecutor() *slingExecutor {
	return &slingExecutor{client: http.DefaultClient, baseURL: slingAPIBaseURL}
}

type slingRoute struct {
	key  string
	path string
}

var slingRoutes = map[string]slingRoute{
	"sling.get_current_session":  {"session", "/account/session"},
	"sling.list_users":           {"users", "/users"},
	"sling.get_user":             {"user", "/users/{userId}"},
	"sling.list_groups":          {"groups", "/groups"},
	"sling.get_group":            {"group", "/groups/{groupId}"},
	"sling.list_calendar_events": {"events", "/calendar/{orgId}/users/{userId}"},
	"sling.get_shift":            {"shift", "/shifts/{shiftId}"},
	"sling.get_detailed_shift":   {"shift", "/shifts/{shiftId}/detailed"},
	"sling.list_shift_coworkers": {"coworkers", "/shifts/{shiftId}/coworkers"},
	"sling.get_current_shift":    {"shift", "/shifts/current"},
	"sling.get_next_shift":       {"shift", "/shifts/next"},
	"sling.list_working_users":   {"users", "/calendar/working"},
	"sling.list_tasks":           {"tasks", "/tasks"},
	"sling.get_task":             {"task", "/tasks/{taskId}"},
}

func (e *slingExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := slingRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, err := providers.ParseAPIKeyCredential(req.Credentials, "Sling")
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	path := route.path
	for placeholder, key := range map[string]string{"userId": "userId", "groupId": "groupId", "orgId": "orgId", "shiftId": "shiftId", "taskId": "taskId"} {
		if !strings.Contains(path, "{"+placeholder+"}") {
			continue
		}
		value, err := providers.ProviderInputString(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+placeholder+"}", providers.JSEncode(strings.TrimSpace(value)))
	}
	query := slingQuery(req.ActionID, input)
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet, URL: target,
		Headers: map[string]string{"Authorization": secret, "Accept": "application/json", "user-agent": providers.ProviderUserAgent},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status >= 400 {
		return nil, providers.ProviderUpstreamError(raw, status, secret, "Sling")
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if payload == nil {
		payload = map[string]any{}
	}
	return map[string]any{route.key: payload}, nil
}

func slingQuery(action string, input map[string]any) url.Values {
	query := url.Values{}
	setString := func(name string) {
		if value := providers.ProviderOptionalString(input, name); value != "" {
			query.Set(name, value)
		}
	}
	setBool := func(name string) {
		if value, ok, err := providers.OptionalBool(input, name); err == nil && ok {
			query.Set(name, strconv.FormatBool(value))
		}
	}
	setNumber := func(name, target string) {
		if value, ok, err := providers.ProviderOptionalNumber(input, name); err == nil && ok {
			query.Set(target, strconv.FormatFloat(value, 'f', -1, 64))
		}
	}
	setIntList := func(name string) {
		items, ok := input[name].([]any)
		if !ok {
			return
		}
		parts := make([]string, 0, len(items))
		for _, item := range items {
			if number, ok := item.(float64); ok && number == float64(int(number)) {
				parts = append(parts, strconv.Itoa(int(number)))
			}
		}
		if len(parts) > 0 {
			query.Set(name, strings.Join(parts, ","))
		}
	}
	setStringList := func(name string) {
		items, ok := input[name].([]any)
		if !ok {
			return
		}
		parts := make([]string, 0, len(items))
		for _, item := range items {
			if text, ok := item.(string); ok && text != "" {
				parts = append(parts, text)
			}
		}
		if len(parts) > 0 {
			query.Set(name, strings.Join(parts, ","))
		}
	}

	switch action {
	case "sling.list_users":
		setString("query")
		setIntList("ids")
		setBool("includeDeleted")
	case "sling.list_groups":
		setIntList("ids")
		setString("type")
	case "sling.list_calendar_events":
		setString("dates")
		for _, key := range []string{"locationIds", "positionIds", "tagIds", "excludeTagIds", "userIds", "groupIds", "excludeGroupIds", "dayPartIds", "excludeDayPartIds"} {
			setIntList(key)
		}
		setStringList("eventTypes")
		setString("groupBy")
		setNumber("pageSize", "pageSize")
		setNumber("page", "page")
		setBool("skipUnscheduled")
		setBool("showPlanningEvents")
	case "sling.get_shift":
		setString("includeTimesheets")
	case "sling.get_next_shift":
		setString("referenceDate")
	case "sling.list_working_users":
		setString("date")
	case "sling.list_tasks":
		setString("filter")
		setNumber("since", "since")
		setNumber("before", "before")
		setNumber("pageSize", "pagesize")
	}
	return query
}
