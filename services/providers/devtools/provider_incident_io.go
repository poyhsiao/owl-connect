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

const incidentIOBaseURL = "https://api.incident.io"

// incidentIOExecutor implements incident.io incident, action, severity and status actions.
type incidentIOExecutor struct {
	client  *http.Client
	baseURL string
}

func NewIncidentIOExecutor() *incidentIOExecutor {
	return &incidentIOExecutor{client: http.DefaultClient, baseURL: incidentIOBaseURL}
}

func (e *incidentIOExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var path string
	query := url.Values{}
	input := req.Input
	switch req.ActionID {
	case "incident_io.list_incidents":
		path = "/v2/incidents"
		if err := incidentIOListQuery(input, query); err != nil {
			return nil, err
		}
	case "incident_io.get_incident":
		id, err := providers.ProviderInputString(input, "id")
		if err != nil {
			return nil, err
		}
		path = "/v2/incidents/" + providers.JSEncode(id)
	case "incident_io.list_actions":
		path = "/v2/actions"
		if incidentID := providers.ProviderOptionalString(input, "incidentId"); incidentID != "" {
			query.Set("incident_id", incidentID)
		}
		if mode := providers.ProviderOptionalString(input, "incidentMode"); mode != "" {
			switch mode {
			case "standard", "retrospective", "test", "tutorial", "stream":
			default:
				return nil, contract.Errorf(contract.ErrInvalidInput, "incidentMode is not valid.")
			}
			query.Set("incident_mode", mode)
		}
	case "incident_io.get_action":
		id, err := providers.ProviderInputString(input, "id")
		if err != nil {
			return nil, err
		}
		path = "/v2/actions/" + providers.JSEncode(id)
	case "incident_io.list_severities":
		path = "/v1/severities"
	case "incident_io.list_incident_statuses":
		path = "/v1/incident_statuses"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "incident.io", providers.APIKeyHeader("authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"authorization": auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload := incidentIOPayload(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, incidentIOMessage(payload, status)), secret)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "incident.io returned an invalid JSON response.")
	}
	switch req.ActionID {
	case "incident_io.list_incidents":
		items, err := incidentIOArray(record, "incidents")
		if err != nil {
			return nil, err
		}
		out := make([]any, 0, len(items))
		for _, item := range items {
			normalized, err := incidentIONormalizeIncident(item)
			if err != nil {
				return nil, err
			}
			out = append(out, normalized)
		}
		meta, _ := record["pagination_meta"].(map[string]any)
		if meta == nil {
			meta = map[string]any{}
		}
		pagination := map[string]any{"after": incidentIONullString(meta["after"]), "raw": meta}
		if size, ok := meta["page_size"].(float64); ok {
			pagination["pageSize"] = size
		} else {
			pagination["pageSize"] = nil
		}
		if count, ok := meta["total_record_count"].(float64); ok {
			pagination["totalRecordCount"] = count
		} else {
			pagination["totalRecordCount"] = nil
		}
		return map[string]any{"incidents": out, "paginationMeta": pagination}, nil
	case "incident_io.get_incident":
		object, err := incidentIOObject(record, "incident")
		if err != nil {
			return nil, err
		}
		normalized, err := incidentIONormalizeIncident(object)
		if err != nil {
			return nil, err
		}
		return map[string]any{"incident": normalized}, nil
	case "incident_io.list_actions":
		items, err := incidentIOArray(record, "actions")
		if err != nil {
			return nil, err
		}
		out := make([]any, 0, len(items))
		for _, item := range items {
			normalized, err := incidentIONormalizeAction(item)
			if err != nil {
				return nil, err
			}
			out = append(out, normalized)
		}
		return map[string]any{"actions": out}, nil
	case "incident_io.get_action":
		object, err := incidentIOObject(record, "action")
		if err != nil {
			return nil, err
		}
		normalized, err := incidentIONormalizeAction(object)
		if err != nil {
			return nil, err
		}
		return map[string]any{"action": normalized}, nil
	case "incident_io.list_severities":
		items, err := incidentIOArray(record, "severities")
		if err != nil {
			return nil, err
		}
		out := make([]any, 0, len(items))
		for _, item := range items {
			object, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "incident.io response did not include severity object.")
			}
			id, name, description, rank, err := incidentIORequiredFields(object, "severity")
			if err != nil {
				return nil, err
			}
			out = append(out, map[string]any{
				"id": id, "name": name, "description": description, "rank": rank,
				"createdAt": incidentIONullString(object["created_at"]),
				"updatedAt": incidentIONullString(object["updated_at"]), "raw": object,
			})
		}
		return map[string]any{"severities": out}, nil
	default:
		items, err := incidentIOArray(record, "incident_statuses")
		if err != nil {
			return nil, err
		}
		out := make([]any, 0, len(items))
		for _, item := range items {
			object, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "incident.io response did not include incident status object.")
			}
			id, name, description, rank, err := incidentIORequiredFields(object, "incident status")
			if err != nil {
				return nil, err
			}
			category, ok := object["category"].(string)
			if !ok || strings.TrimSpace(category) == "" {
				return nil, contract.Errorf(contract.ErrProviderRequest, "incident.io response did not include incident status category.")
			}
			out = append(out, map[string]any{
				"id": id, "name": name, "description": description, "category": category, "rank": rank,
				"createdAt": incidentIONullString(object["created_at"]),
				"updatedAt": incidentIONullString(object["updated_at"]), "raw": object,
			})
		}
		return map[string]any{"incidentStatuses": out}, nil
	}
}

func incidentIOListQuery(input map[string]any, query url.Values) error {
	if pageSize, ok, err := providers.ProviderOptionalInt(input, "pageSize"); err != nil {
		return err
	} else if ok {
		if pageSize < 1 || pageSize > 250 {
			return contract.Errorf(contract.ErrInvalidInput, "pageSize must be from 1 to 250.")
		}
		query.Set("page_size", strconv.Itoa(pageSize))
	}
	simple := []struct{ field, key string }{
		{"after", "after"}, {"sortBy", "sort_by"}, {"filterMode", "filter_mode"},
		{"statusCategoryOneOf", "status_category[one_of]"}, {"statusCategoryNotIn", "status_category[not_in]"},
		{"severityOneOf", "severity[one_of]"}, {"severityGte", "severity[gte]"},
		{"severityLte", "severity[lte]"}, {"incidentTypeOneOf", "incident_type[one_of]"},
	}
	for _, item := range simple {
		text := providers.ProviderOptionalString(input, item.field)
		if text == "" {
			continue
		}
		switch item.field {
		case "sortBy":
			if text != "created_at_oldest_first" && text != "created_at_newest_first" {
				return contract.Errorf(contract.ErrInvalidInput, "sortBy is not valid.")
			}
		case "filterMode":
			if text != "all" && text != "any" {
				return contract.Errorf(contract.ErrInvalidInput, "filterMode must be all or any.")
			}
		case "statusCategoryOneOf", "statusCategoryNotIn":
			switch text {
			case "triage", "declined", "merged", "canceled", "live", "learning", "closed", "paused":
			default:
				return contract.Errorf(contract.ErrInvalidInput, "%s is not a valid status category.", item.field)
			}
		}
		query.Set(item.key, text)
	}
	if raw, ok := input["modeOneOf"]; ok && raw != nil {
		items, ok := raw.([]any)
		if !ok || len(items) == 0 {
			return contract.Errorf(contract.ErrInvalidInput, "modeOneOf must be a non-empty array of strings.")
		}
		for _, item := range items {
			text, ok := item.(string)
			if !ok || strings.TrimSpace(text) == "" {
				return contract.Errorf(contract.ErrInvalidInput, "modeOneOf must contain non-empty strings.")
			}
			query.Add("mode[one_of]", text)
		}
	}
	return nil
}

func incidentIOArray(record map[string]any, field string) ([]any, error) {
	items, ok := record[field].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "incident.io response did not include %s array.", field)
	}
	return items, nil
}

func incidentIOObject(record map[string]any, field string) (map[string]any, error) {
	object, ok := record[field].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "incident.io response did not include %s object.", field)
	}
	return object, nil
}

func incidentIORequiredString(record map[string]any, field string) (string, error) {
	text, ok := record[field].(string)
	if !ok || strings.TrimSpace(text) == "" {
		return "", contract.Errorf(contract.ErrProviderRequest, "incident.io response did not include %s.", field)
	}
	return text, nil
}

func incidentIORequiredFields(record map[string]any, label string) (id, name, description string, rank float64, err error) {
	if id, err = incidentIORequiredString(record, "id"); err != nil {
		return
	}
	if name, err = incidentIORequiredString(record, "name"); err != nil {
		return
	}
	if description, err = incidentIORequiredString(record, "description"); err != nil {
		return
	}
	rank, ok := record["rank"].(float64)
	if !ok || rank != float64(int(rank)) {
		err = contract.Errorf(contract.ErrProviderRequest, "incident.io response did not include %s rank.", label)
	}
	return
}

func incidentIONullString(value any) any {
	if text, ok := value.(string); ok && strings.TrimSpace(text) != "" {
		return text
	}
	return nil
}

func incidentIONormalizeIncident(value any) (map[string]any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "incident.io response did not include incident object.")
	}
	id, err := incidentIORequiredString(record, "id")
	if err != nil {
		return nil, err
	}
	status, _ := record["incident_status"].(map[string]any)
	severity, _ := record["severity"].(map[string]any)
	return map[string]any{
		"id": id, "reference": incidentIONullString(record["reference"]), "name": incidentIONullString(record["name"]),
		"summary": incidentIONullString(record["summary"]), "permalink": incidentIONullString(record["permalink"]),
		"statusCategory": incidentIONullString(status["category"]), "statusName": incidentIONullString(status["name"]),
		"severityName": incidentIONullString(severity["name"]), "mode": incidentIONullString(record["mode"]),
		"visibility": incidentIONullString(record["visibility"]),
		"createdAt":  incidentIONullString(record["created_at"]), "updatedAt": incidentIONullString(record["updated_at"]),
		"raw": record,
	}, nil
}

func incidentIONormalizeAction(value any) (map[string]any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "incident.io response did not include action object.")
	}
	id, err := incidentIORequiredString(record, "id")
	if err != nil {
		return nil, err
	}
	incidentID, err := incidentIORequiredString(record, "incident_id")
	if err != nil {
		return nil, err
	}
	description, err := incidentIORequiredString(record, "description")
	if err != nil {
		return nil, err
	}
	status, err := incidentIORequiredString(record, "status")
	if err != nil {
		return nil, err
	}
	assignee, _ := record["assignee"].(map[string]any)
	return map[string]any{
		"id": id, "incidentId": incidentID, "description": description, "status": status,
		"assigneeName": incidentIONullString(assignee["name"]), "assigneeEmail": incidentIONullString(assignee["email"]),
		"createdAt": incidentIONullString(record["created_at"]), "updatedAt": incidentIONullString(record["updated_at"]),
		"completedAt": incidentIONullString(record["completed_at"]), "raw": record,
	}, nil
}

func incidentIOPayload(raw []byte) any {
	if strings.TrimSpace(string(raw)) == "" {
		return map[string]any{}
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return strings.TrimSpace(string(raw))
	}
	return payload
}

func incidentIOMessage(payload any, status int) string {
	record, ok := payload.(map[string]any)
	if ok {
		if errors, ok := record["errors"].([]any); ok && len(errors) > 0 {
			if first, ok := errors[0].(map[string]any); ok {
				if text, ok := first["message"].(string); ok && strings.TrimSpace(text) != "" {
					return text
				}
			}
		}
		for _, key := range []string{"message", "error", "type"} {
			if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
				return text
			}
		}
	}
	return "incident.io request failed with status " + strconv.Itoa(status)
}
