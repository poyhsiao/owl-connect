package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const acculynxBaseURL = "https://api.acculynx.com"

const acculynxAPIRoot = "/api/v2"

// acculynxExecutor implements the AccuLynx company, contact, job and calendar actions.
type acculynxExecutor struct {
	client  *http.Client
	baseURL string
}

func NewAccuLynxExecutor() *acculynxExecutor {
	return &acculynxExecutor{client: http.DefaultClient, baseURL: acculynxBaseURL}
}

func (e *acculynxExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "AccuLynx", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	call := func(method, path string, query url.Values, body map[string]any) (any, error) {
		return e.request(ctx, method, path, query, body, auth, secret)
	}

	switch req.ActionID {
	case "acculynx.get_company_settings":
		payload, err := call(http.MethodGet, "/company-settings", nil, nil)
		if err != nil {
			return nil, err
		}
		return acculynxCompanySettings(payload)
	case "acculynx.list_contact_types":
		query, err := acculynxPagination(req.Input, "pageStartIndex", "pageStartIndex")
		if err != nil {
			return nil, err
		}
		payload, err := call(http.MethodGet, "/contacts/contact-types", query, nil)
		if err != nil {
			return nil, err
		}
		return acculynxPagedCollection(payload, func(item any) (any, error) {
			record, err := acculynxRecord(item, "contact type")
			if err != nil {
				return nil, err
			}
			id, err := acculynxResponseString(record["id"], "id")
			if err != nil {
				return nil, err
			}
			name, err := acculynxResponseString(record["name"], "name")
			if err != nil {
				return nil, err
			}
			return map[string]any{"id": id, "name": name, "isDefault": acculynxRequiredBoolean(record["isDefault"], "isDefault")}, nil
		})
	case "acculynx.list_lead_sources":
		query, err := acculynxPagination(req.Input, "recordStartIndex", "recordStartIndex")
		if err != nil {
			return nil, err
		}
		payload, err := call(http.MethodGet, "/company-settings/leads/lead-sources", query, nil)
		if err != nil {
			return nil, err
		}
		return acculynxPagedCollection(payload, acculynxLeadSource)
	case "acculynx.list_job_categories":
		query, err := acculynxPagination(req.Input, "pageStartIndex", "recordStartIndex")
		if err != nil {
			return nil, err
		}
		payload, err := call(http.MethodGet, "/company-settings/job-file-settings/job-categories", query, nil)
		if err != nil {
			return nil, err
		}
		return acculynxPagedCollection(payload, func(item any) (any, error) {
			record, err := acculynxRecord(item, "job category")
			if err != nil {
				return nil, err
			}
			id, err := acculynxResponseInt(record["id"], "id")
			if err != nil {
				return nil, err
			}
			name, err := acculynxResponseString(record["name"], "name")
			if err != nil {
				return nil, err
			}
			return map[string]any{"id": id, "name": name}, nil
		})
	case "acculynx.list_trade_types":
		query, err := acculynxPagination(req.Input, "pageStartIndex", "recordStartIndex")
		if err != nil {
			return nil, err
		}
		payload, err := call(http.MethodGet, "/company-settings/job-file-settings/trade-types", query, nil)
		if err != nil {
			return nil, err
		}
		return acculynxPagedCollection(payload, func(item any) (any, error) {
			record, err := acculynxRecord(item, "trade type")
			if err != nil {
				return nil, err
			}
			id, err := acculynxResponseString(record["tradeId"], "tradeId")
			if err != nil {
				return nil, err
			}
			name, err := acculynxResponseString(record["name"], "name")
			if err != nil {
				return nil, err
			}
			return map[string]any{"id": id, "name": name}, nil
		})
	case "acculynx.list_work_types":
		query, err := acculynxPagination(req.Input, "pageStartIndex", "recordStartIndex")
		if err != nil {
			return nil, err
		}
		payload, err := call(http.MethodGet, "/company-settings/job-file-settings/work-types", query, nil)
		if err != nil {
			return nil, err
		}
		return acculynxPagedCollection(payload, func(item any) (any, error) {
			record, err := acculynxRecord(item, "work type")
			if err != nil {
				return nil, err
			}
			id, err := acculynxResponseInt(record["id"], "id")
			if err != nil {
				return nil, err
			}
			name, err := acculynxResponseString(record["name"], "name")
			if err != nil {
				return nil, err
			}
			link, err := acculynxResponseString(record["_link"], "_link")
			if err != nil {
				return nil, err
			}
			return map[string]any{"id": id, "name": name, "systemDefault": acculynxRequiredBoolean(record["systemDefault"], "systemDefault"), "link": link}, nil
		})
	case "acculynx.create_contact", "acculynx.create_job":
		path, resource := "/contacts", "contact"
		if req.ActionID == "acculynx.create_job" {
			path, resource = "/jobs", "job"
		}
		payload, err := call(http.MethodPost, path, nil, req.Input)
		if err != nil {
			return nil, err
		}
		link, err := acculynxLinkResource(payload, resource)
		if err != nil {
			return nil, err
		}
		return map[string]any{resource: link}, nil
	case "acculynx.list_calendars":
		query, err := acculynxPagination(req.Input, "recordStartIndex", "recordStartIndex")
		if err != nil {
			return nil, err
		}
		payload, err := call(http.MethodGet, "/calendars", query, nil)
		if err != nil {
			return nil, err
		}
		return acculynxPagedCollection(payload, func(item any) (any, error) {
			record, err := acculynxRecord(item, "calendar")
			if err != nil {
				return nil, err
			}
			id, err := acculynxResponseString(record["id"], "id")
			if err != nil {
				return nil, err
			}
			name, err := acculynxResponseString(record["name"], "name")
			if err != nil {
				return nil, err
			}
			return map[string]any{"id": id, "name": name}, nil
		})
	case "acculynx.list_calendar_appointments":
		calendarID, err := acculynxInputString(req.Input, "calendarId")
		if err != nil {
			return nil, err
		}
		startDate, err := acculynxInputString(req.Input, "startDate")
		if err != nil {
			return nil, err
		}
		endDate, err := acculynxInputString(req.Input, "endDate")
		if err != nil {
			return nil, err
		}
		query, err := acculynxPagination(req.Input, "pageStartIndex", "pageStartIndex")
		if err != nil {
			return nil, err
		}
		query.Set("startDate", startDate)
		query.Set("endDate", endDate)
		payload, err := call(http.MethodGet, "/calendars/"+url.PathEscape(calendarID)+"/appointments", query, nil)
		if err != nil {
			return nil, err
		}
		return acculynxPagedCollection(payload, acculynxCalendarAppointment)
	case "acculynx.get_initial_appointment":
		jobID, err := acculynxInputString(req.Input, "jobId")
		if err != nil {
			return nil, err
		}
		payload, err := call(http.MethodGet, "/jobs/"+url.PathEscape(jobID)+"/initial-appointment", nil, nil)
		if err != nil {
			return nil, err
		}
		appointment, err := acculynxInitialAppointment(payload)
		if err != nil {
			return nil, err
		}
		return map[string]any{"initialAppointment": appointment}, nil
	case "acculynx.upsert_initial_appointment":
		jobID, err := acculynxInputString(req.Input, "jobId")
		if err != nil {
			return nil, err
		}
		if _, err := acculynxInputString(req.Input, "startDate"); err != nil {
			return nil, err
		}
		body := map[string]any{}
		for _, field := range []string{"startDate", "endDate", "notes"} {
			if value := providers.ProviderOptionalString(req.Input, field); value != "" {
				body[field] = value
			}
		}
		if _, err := call(http.MethodPut, "/jobs/"+url.PathEscape(jobID)+"/initial-appointment", nil, body); err != nil {
			return nil, err
		}
		appointment := map[string]any{
			"link":      e.baseURL + acculynxAPIRoot + "/jobs/" + url.PathEscape(jobID) + "/initial-appointment",
			"startDate": nil,
			"endDate":   nil,
			"notes":     nil,
		}
		for field := range appointment {
			if value, ok := body[field]; ok {
				appointment[field] = value
			}
		}
		return map[string]any{"initialAppointment": appointment}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *acculynxExecutor) request(ctx context.Context, method, path string, query url.Values, body map[string]any, auth providers.APIKeyAuth, secret string) (any, error) {
	requestURL := e.baseURL + acculynxAPIRoot + path
	if len(query) > 0 {
		requestURL += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     requestURL,
		Body:    body,
		Headers: map[string]string{"Authorization": auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	var payload any
	if strings.TrimSpace(string(raw)) != "" {
		if err := json.Unmarshal(raw, &payload); err != nil {
			payload = string(raw)
		}
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, acculynxErrorMessage(payload))
	}

	return payload, nil
}

func acculynxPagination(input map[string]any, startParam, startKey string) (url.Values, error) {
	query := url.Values{}
	for _, pair := range [][2]string{{"pageSize", "pageSize"}, {startParam, startKey}} {
		value, ok, err := providers.ProviderOptionalInt(input, pair[1])
		if err != nil {
			return nil, err
		}
		if ok {
			query.Set(pair[0], strconv.Itoa(value))
		}
	}

	return query, nil
}

func acculynxInputString(input map[string]any, field string) (string, error) {
	value, ok := input[field].(string)
	if !ok || strings.TrimSpace(value) == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s is required.", field)
	}

	return value, nil
}

func acculynxErrorMessage(payload any) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return text
	}
	record, _ := payload.(map[string]any)
	for _, key := range []string{"detail", "title", "message", "error"} {
		if text, ok := record[key].(string); ok && text != "" {
			return text
		}
	}

	return ""
}

func acculynxRecord(value any, label string) (map[string]any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "AccuLynx %s response is missing or invalid.", label)
	}

	return record, nil
}

func acculynxCompanySettings(payload any) (map[string]any, error) {
	record, err := acculynxRecord(payload, "company settings")
	if err != nil {
		return nil, err
	}
	id, err := acculynxResponseString(record["id"], "id")
	if err != nil {
		return nil, err
	}
	name, err := acculynxResponseString(record["name"], "name")
	if err != nil {
		return nil, err
	}
	out := map[string]any{"id": id, "name": name}
	if value, ok := record["hasInsurance"].(bool); ok {
		out["hasInsurance"] = value
	}
	if timeZone, ok := record["timeZoneInfo"].(map[string]any); ok {
		info := map[string]any{}
		for _, field := range []string{"name", "daylightName", "baseUtcOffset", "adjustedUtcOffset"} {
			if value, ok := timeZone[field].(string); ok {
				info[field] = value
			}
		}
		if value, ok := timeZone["supportsDaylightSavingTime"].(bool); ok {
			info["supportsDaylightSavingTime"] = value
		}
		if len(info) > 0 {
			out["timeZoneInfo"] = info
		}
	}

	return out, nil
}

func acculynxPagedCollection(payload any, mapItem func(any) (any, error)) (map[string]any, error) {
	record, err := acculynxRecord(payload, "paged collection")
	if err != nil {
		return nil, err
	}
	items := []any{}
	if rawItems, ok := record["items"].([]any); ok {
		for _, item := range rawItems {
			normalized, err := mapItem(item)
			if err != nil {
				return nil, err
			}
			items = append(items, normalized)
		}
	}
	count, err := acculynxResponseInt(record["count"], "count")
	if err != nil {
		return nil, err
	}
	pageSize, err := acculynxResponseInt(record["pageSize"], "pageSize")
	if err != nil {
		return nil, err
	}
	pageStartIndex, err := acculynxResponseInt(record["pageStartIndex"], "pageStartIndex")
	if err != nil {
		return nil, err
	}

	return map[string]any{"count": count, "pageSize": pageSize, "pageStartIndex": pageStartIndex, "items": items}, nil
}

func acculynxLeadSource(item any) (any, error) {
	record, err := acculynxRecord(item, "lead source")
	if err != nil {
		return nil, err
	}
	id, err := acculynxResponseString(record["id"], "id")
	if err != nil {
		return nil, err
	}
	name, err := acculynxResponseString(record["name"], "name")
	if err != nil {
		return nil, err
	}
	link, err := acculynxResponseString(record["_link"], "_link")
	if err != nil {
		return nil, err
	}
	out := map[string]any{"id": id, "name": name, "link": link}
	if rawChildren, ok := record["children"].([]any); ok {
		children := make([]any, 0, len(rawChildren))
		for _, item := range rawChildren {
			child, err := acculynxRecord(item, "lead source child")
			if err != nil {
				return nil, err
			}
			childID, err := acculynxResponseString(child["id"], "id")
			if err != nil {
				return nil, err
			}
			parentID, err := acculynxResponseString(child["parentId"], "parentId")
			if err != nil {
				return nil, err
			}
			childName, err := acculynxResponseString(child["name"], "name")
			if err != nil {
				return nil, err
			}
			childLink, err := acculynxResponseString(child["_link"], "_link")
			if err != nil {
				return nil, err
			}
			children = append(children, map[string]any{"id": childID, "parentId": parentID, "name": childName, "link": childLink})
		}
		out["children"] = children
	}

	return out, nil
}

func acculynxCalendarAppointment(item any) (any, error) {
	record, err := acculynxRecord(item, "calendar appointment")
	if err != nil {
		return nil, err
	}
	out := map[string]any{"allDay": acculynxRequiredBoolean(record["allDay"], "allDay")}
	for output, field := range map[string]string{"id": "id", "title": "title", "start": "start", "end": "end", "link": "_link"} {
		value, err := acculynxResponseString(record[field], field)
		if err != nil {
			return nil, err
		}
		out[output] = value
	}
	for output, field := range map[string]string{"jobId": "jobId", "jobName": "jobName", "location": "location", "notes": "notes", "eventType": "eventType"} {
		if value, ok := record[field].(string); ok {
			out[output] = value
		}
	}

	return out, nil
}

func acculynxInitialAppointment(payload any) (map[string]any, error) {
	record, err := acculynxRecord(payload, "initial appointment")
	if err != nil {
		return nil, err
	}
	link, err := acculynxResponseString(record["_link"], "_link")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"link":      link,
		"startDate": acculynxOptionalString(record["startDate"]),
		"endDate":   acculynxOptionalString(record["endDate"]),
		"notes":     acculynxOptionalString(record["notes"]),
	}, nil
}

func acculynxLinkResource(payload any, resource string) (map[string]any, error) {
	record, err := acculynxRecord(payload, resource)
	if err != nil {
		return nil, err
	}
	id, err := acculynxResponseString(record["id"], "id")
	if err != nil {
		return nil, err
	}
	link, err := acculynxResponseString(record["_link"], resource+"._link")
	if err != nil {
		return nil, err
	}

	return map[string]any{"id": id, "link": link}, nil
}

func acculynxResponseString(value any, field string) (string, error) {
	text, ok := value.(string)
	if !ok || text == "" {
		return "", contract.Errorf(contract.ErrProviderRequest, "AccuLynx response field %s is missing.", field)
	}

	return text, nil
}

func acculynxResponseInt(value any, field string) (int, error) {
	number, ok := value.(float64)
	if !ok || number != float64(int(number)) {
		return 0, contract.Errorf(contract.ErrProviderRequest, "AccuLynx response field %s must be an integer.", field)
	}

	return int(number), nil
}

func acculynxRequiredBoolean(value any, field string) bool {
	boolean, _ := value.(bool)

	return boolean
}

func acculynxOptionalString(value any) any {
	if text, ok := value.(string); ok {
		return text
	}

	return nil
}
