package devtools

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const statuspageAPIBaseURL = "https://api.statuspage.io/v1"

type statuspageExecutor struct {
	client  *http.Client
	baseURL string
}

func NewStatuspageExecutor() *statuspageExecutor {
	return &statuspageExecutor{client: http.DefaultClient, baseURL: statuspageAPIBaseURL}
}

func (e *statuspageExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	apiKey, err := providers.ProviderAPIKey(req.Credentials, "Statuspage", true)
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	method, path := http.MethodGet, ""
	query := url.Values{}
	var body any
	key, mode := "", ""
	switch req.ActionID {
	case "statuspage.list_pages":
		path, key, mode = "/pages", "pages", "list"
	case "statuspage.get_page":
		pageID, err := providers.ProviderInputString(input, "pageId")
		if err != nil {
			return nil, err
		}
		path, key, mode = "/pages/"+url.PathEscape(pageID), "page", "single"
	case "statuspage.list_components":
		pageID, err := providers.ProviderInputString(input, "pageId")
		if err != nil {
			return nil, err
		}
		path, key, mode = "/pages/"+url.PathEscape(pageID)+"/components", "components", "list"
	case "statuspage.create_component":
		pageID, err := providers.ProviderInputString(input, "pageId")
		if err != nil {
			return nil, err
		}
		component, ok, err := providers.ProviderOptionalObject(input, "component")
		if err != nil || !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "component object is required.")
		}
		method, path, key, mode = http.MethodPost, "/pages/"+url.PathEscape(pageID)+"/components", "component", "single"
		body = map[string]any{"component": statuspageComponentBody(component)}
	case "statuspage.update_component":
		pageID, componentID, err := statuspageTwoIDs(input, "pageId", "componentId")
		if err != nil {
			return nil, err
		}
		component, ok, err := providers.ProviderOptionalObject(input, "component")
		if err != nil || !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "component object is required.")
		}
		method, path, key, mode = http.MethodPatch, "/pages/"+url.PathEscape(pageID)+"/components/"+url.PathEscape(componentID), "component", "single"
		body = map[string]any{"component": statuspageComponentBody(component)}
	case "statuspage.delete_component":
		pageID, componentID, err := statuspageTwoIDs(input, "pageId", "componentId")
		if err != nil {
			return nil, err
		}
		method, path, mode = http.MethodDelete, "/pages/"+url.PathEscape(pageID)+"/components/"+url.PathEscape(componentID), "delete"
	case "statuspage.list_incidents":
		pageID, err := providers.ProviderInputString(input, "pageId")
		if err != nil {
			return nil, err
		}
		path, key, mode = "/pages/"+url.PathEscape(pageID)+"/incidents", "incidents", "list"
		statuspageListQuery(query, input)
	case "statuspage.get_incident":
		pageID, incidentID, err := statuspageTwoIDs(input, "pageId", "incidentId")
		if err != nil {
			return nil, err
		}
		path, key, mode = "/pages/"+url.PathEscape(pageID)+"/incidents/"+url.PathEscape(incidentID), "incident", "single"
	case "statuspage.create_incident":
		pageID, err := providers.ProviderInputString(input, "pageId")
		if err != nil {
			return nil, err
		}
		incident, ok, err := providers.ProviderOptionalObject(input, "incident")
		if err != nil || !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "incident object is required.")
		}
		payload, err := statuspageIncidentBody(incident)
		if err != nil {
			return nil, err
		}
		method, path, key, mode = http.MethodPost, "/pages/"+url.PathEscape(pageID)+"/incidents", "incident", "single"
		body = map[string]any{"incident": payload}
	case "statuspage.update_incident":
		pageID, incidentID, err := statuspageTwoIDs(input, "pageId", "incidentId")
		if err != nil {
			return nil, err
		}
		incident, ok, err := providers.ProviderOptionalObject(input, "incident")
		if err != nil || !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "incident object is required.")
		}
		payload, err := statuspageIncidentBody(incident)
		if err != nil {
			return nil, err
		}
		method, path, key, mode = http.MethodPatch, "/pages/"+url.PathEscape(pageID)+"/incidents/"+url.PathEscape(incidentID), "incident", "single"
		body = map[string]any{"incident": payload}
	case "statuspage.delete_incident":
		pageID, incidentID, err := statuspageTwoIDs(input, "pageId", "incidentId")
		if err != nil {
			return nil, err
		}
		method, path, mode = http.MethodDelete, "/pages/"+url.PathEscape(pageID)+"/incidents/"+url.PathEscape(incidentID), "delete"
	case "statuspage.list_events":
		pageID, err := providers.ProviderInputString(input, "pageId")
		if err != nil {
			return nil, err
		}
		path, key, mode = "/pages/"+url.PathEscape(pageID)+"/page_access_events", "events", "list"
		statuspageListQuery(query, input)
	case "statuspage.get_automation_email":
		pageID, err := providers.ProviderInputString(input, "pageId")
		if err != nil {
			return nil, err
		}
		path, key, mode = "/pages/"+url.PathEscape(pageID)+"/automation_email", "automationEmail", "email"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	endpoint := e.baseURL + path
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}
	headers := map[string]string{"authorization": "OAuth " + apiKey, "accept": "application/json"}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: endpoint, Body: body, Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	if status < 200 || status >= 300 {
		message := statuspageErrorMessage(raw)
		if message == "" {
			message = "Statuspage request failed with " + strconv.Itoa(status) + "."
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), apiKey)
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, err
	}
	switch mode {
	case "list":
		items, ok := value.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Statuspage list response must be an array.")
		}
		rawItems := statuspageRecords(items)
		normalized := make([]any, 0, len(rawItems))
		for _, item := range rawItems {
			normalized = append(normalized, statuspageNormalize(key, item))
		}
		return map[string]any{key: normalized, "raw": rawItems}, nil
	case "single":
		item, ok := value.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Statuspage response must be an object.")
		}
		return map[string]any{key: statuspageNormalize(key, item), "raw": item}, nil
	case "delete":
		item, _ := value.(map[string]any)
		if item == nil {
			item = map[string]any{}
		}
		return map[string]any{"deleted": true, "raw": item}, nil
	default:
		item, _ := value.(map[string]any)
		if item == nil {
			item = map[string]any{}
		}
		email, _ := item["automation_email"].(string)
		if email == "" {
			email, _ = item["automationEmail"].(string)
		}
		if email == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Statuspage automation email response is missing automation_email.")
		}
		return map[string]any{"automationEmail": email, "raw": item}, nil
	}
}

func statuspageTwoIDs(input map[string]any, first, second string) (string, string, error) {
	a, err := providers.ProviderInputString(input, first)
	if err != nil {
		return "", "", err
	}
	b, err := providers.ProviderInputString(input, second)
	if err != nil {
		return "", "", err
	}
	return a, b, nil
}

func statuspageListQuery(query url.Values, input map[string]any) {
	if value := providers.ProviderOptionalString(input, "q"); value != "" {
		query.Set("q", value)
	}
	for _, field := range []string{"limit", "page"} {
		if value, ok, err := providers.ProviderOptionalInt(input, field); err == nil && ok {
			query.Set(field, strconv.Itoa(value))
		}
	}
}

func statuspageComponentBody(input map[string]any) map[string]any {
	fields := map[string]string{
		"name": "name", "status": "status", "description": "description",
		"groupId": "group_id", "onlyShowIfDegraded": "only_show_if_degraded",
		"showcase": "showcase", "startDate": "start_date",
	}
	return statuspagePick(input, fields, nil)
}

func statuspageIncidentBody(input map[string]any) (map[string]any, error) {
	fields := map[string]string{
		"name": "name", "status": "status", "body": "body", "impactOverride": "impact_override",
		"deliverNotifications":                    "deliver_notifications",
		"autoTransitionToMaintenanceState":        "auto_transition_to_maintenance_state",
		"autoTransitionToOperationalState":        "auto_transition_to_operational_state",
		"autoTransitionDeliverNotificationsAtEnd": "auto_transition_deliver_notifications_at_end",
		"autoTweetAtBeginning":                    "auto_tweet_at_beginning", "autoTweetOnCompletion": "auto_tweet_on_completion",
		"autoTweetOnCreation": "auto_tweet_on_creation", "autoTweetOneHourBefore": "auto_tweet_one_hour_before",
		"backfillDate": "backfill_date", "backfilled": "backfilled", "scheduledFor": "scheduled_for",
		"scheduledUntil": "scheduled_until", "scheduledRemindPrior": "scheduled_remind_prior",
		"scheduledAutoInProgress": "scheduled_auto_in_progress", "scheduledAutoCompleted": "scheduled_auto_completed",
		"metadata": "metadata",
	}
	out := statuspagePick(input, fields, nil)
	if items, ok, err := providers.ProviderOptionalList(input, "components"); err != nil {
		return nil, err
	} else if ok {
		ids, components := []any{}, map[string]any{}
		for _, item := range items {
			record, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "components entries must be objects.")
			}
			id, err := providers.ProviderInputString(record, "componentId")
			if err != nil {
				return nil, err
			}
			ids = append(ids, id)
			components[id] = record["status"]
		}
		out["component_ids"], out["components"] = ids, components
	}
	return out, nil
}

func statuspagePick(input map[string]any, fields map[string]string, extra map[string]any) map[string]any {
	out := map[string]any{}
	for inputKey, apiKey := range fields {
		if value := input[inputKey]; value != nil {
			out[apiKey] = value
		}
	}
	for key, value := range extra {
		if value != nil {
			out[key] = value
		}
	}
	return out
}

func statuspageRecords(items []any) []map[string]any {
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		if record, ok := item.(map[string]any); ok {
			out = append(out, record)
		}
	}
	return out
}

func statuspageNormalize(key string, input map[string]any) map[string]any {
	switch key {
	case "pages":
		subdomain, urlValue := input["subdomain"], input["url"]
		if subdomain == nil {
			subdomain = ""
		}
		if urlValue == nil {
			urlValue = ""
		}
		return map[string]any{"id": providers.ProviderStringValue(input["id"]), "name": providers.ProviderStringValue(input["name"]), "subdomain": subdomain, "url": urlValue, "raw": input}
	case "components":
		groupID := input["group_id"]
		if groupID == nil {
			groupID = input["groupId"]
		}
		if groupID == nil {
			groupID = ""
		}
		return map[string]any{"id": providers.ProviderStringValue(input["id"]), "name": providers.ProviderStringValue(input["name"]), "status": providers.ProviderStringValue(input["status"]), "groupId": groupID, "raw": input}
	case "incidents":
		impact, shortlink := input["impact"], input["shortlink"]
		if impact == nil {
			impact = ""
		}
		if shortlink == nil {
			shortlink = ""
		}
		return map[string]any{"id": providers.ProviderStringValue(input["id"]), "name": providers.ProviderStringValue(input["name"]), "status": providers.ProviderStringValue(input["status"]), "impact": impact, "shortlink": shortlink, "raw": input}
	default:
		eventType := input["type"]
		if eventType == nil {
			eventType = input["event_type"]
		}
		if eventType == nil {
			eventType = ""
		}
		createdAt := input["created_at"]
		if createdAt == nil {
			createdAt = input["createdAt"]
		}
		if createdAt == nil {
			createdAt = ""
		}
		id := input["id"]
		if id == nil {
			id = ""
		}
		return map[string]any{"id": id, "type": eventType, "createdAt": createdAt, "raw": input}
	}
}

func statuspageErrorMessage(raw []byte) string {
	if message := providers.ProviderJSONErrorMessage(raw, "error", "message"); message != "" {
		return message
	}
	record, err := providers.ProviderJSONObject(raw, "Statuspage error")
	if err != nil {
		return ""
	}
	switch errors := record["errors"].(type) {
	case []any:
		parts := make([]string, 0, len(errors))
		for _, item := range errors {
			parts = append(parts, providers.ProviderStringValue(item))
		}
		if len(parts) > 0 {
			return strings.Join(parts, ", ")
		}
	case map[string]any:
		parts := make([]string, 0, len(errors))
		for key, value := range errors {
			if items, ok := value.([]any); ok {
				values := make([]string, 0, len(items))
				for _, item := range items {
					values = append(values, providers.ProviderStringValue(item))
				}
				parts = append(parts, key+": "+strings.Join(values, ", "))
			} else {
				parts = append(parts, key+": "+providers.ProviderStringValue(value))
			}
		}
		if len(parts) > 0 {
			return strings.Join(parts, "; ")
		}
	}
	return ""
}
