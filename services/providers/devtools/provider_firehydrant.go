package devtools

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const firehydrantBaseURL = "https://api.firehydrant.io/v1"

type firehydrantExecutor struct {
	client  *http.Client
	baseURL string
}

func NewFirehydrantExecutor() *firehydrantExecutor {
	return &firehydrantExecutor{client: http.DefaultClient, baseURL: firehydrantBaseURL}
}

func (e *firehydrantExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "FireHydrant", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	var method, path, outputKey string
	var body any
	query := url.Values{}
	switch req.ActionID {
	case "firehydrant.list_incidents":
		path, outputKey = "/incidents", "incidents"
		firehydrantListQuery(query, req.Input)
	case "firehydrant.get_incident":
		id, err := providers.ProviderInputString(req.Input, "incidentId")
		if err != nil {
			return nil, err
		}
		path, outputKey = "/incidents/"+providers.JSEncode(id), "incident"
	case "firehydrant.create_incident":
		name, err := providers.ProviderInputString(req.Input, "name")
		if err != nil {
			return nil, err
		}
		method, path, outputKey = http.MethodPost, "/incidents", "incident"
		body = firehydrantCreateIncidentBody(req.Input, name)
	case "firehydrant.list_services":
		path, outputKey = "/services", "services"
		firehydrantListQuery(query, req.Input)
	case "firehydrant.get_service":
		id, err := providers.ProviderInputString(req.Input, "serviceId")
		if err != nil {
			return nil, err
		}
		path, outputKey = "/services/"+providers.JSEncode(id), "service"
	case "firehydrant.list_environments":
		path, outputKey = "/environments", "environments"
		firehydrantListQuery(query, req.Input)
	case "firehydrant.get_environment":
		id, err := providers.ProviderInputString(req.Input, "environmentId")
		if err != nil {
			return nil, err
		}
		path, outputKey = "/environments/"+providers.JSEncode(id), "environment"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if method == "" {
		method = http.MethodGet
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Headers: map[string]string{"Authorization": auth.HeaderValue},
		Body:    body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, decodeErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := firehydrantErrorMessage(payload)
		if message == "" {
			message = "FireHydrant request failed with status " + strconv.Itoa(status)
		}
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(message, secret))
	}
	if decodeErr != nil {
		return nil, providers.ProviderRedactError(decodeErr, secret)
	}
	object, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "FireHydrant %s response must be an object.", outputKey)
	}

	switch outputKey {
	case "incidents", "services", "environments":
		data, _ := object["data"].([]any)
		items := make([]any, 0, len(data))
		for _, entry := range data {
			record, ok := entry.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "FireHydrant %s list item must be an object.", outputKey)
			}
			if outputKey == "incidents" {
				items = append(items, firehydrantNormalizeIncident(record))
			} else {
				items = append(items, firehydrantNormalizeCatalogEntry(record))
			}
		}
		return map[string]any{outputKey: items, "pagination": firehydrantNormalizePagination(object["pagination"]), "raw": object}, nil
	case "incident":
		return map[string]any{"incident": firehydrantNormalizeIncident(object), "raw": object}, nil
	default:
		return map[string]any{outputKey: firehydrantNormalizeCatalogEntry(object), "raw": object}, nil
	}
}

func firehydrantListQuery(query url.Values, input map[string]any) {
	fields := map[string]string{
		"page": "page", "perPage": "per_page", "query": "query", "name": "name",
		"status": "status", "services": "services", "environments": "environments",
		"tags": "tags", "tagMatchStrategy": "tag_match_strategy", "archived": "archived",
		"createdAtOrAfter": "created_at_or_after", "createdAtOrBefore": "created_at_or_before",
		"updatedAfter": "updated_after", "updatedBefore": "updated_before",
	}
	for key, target := range fields {
		if value := input[key]; value != nil {
			query.Set(target, fmt.Sprint(value))
		}
	}
}

func firehydrantCreateIncidentBody(input map[string]any, name string) map[string]any {
	body := map[string]any{"name": name}
	fields := map[string]string{
		"summary": "summary", "customerImpactSummary": "customer_impact_summary", "description": "description",
		"priority": "priority", "severity": "severity", "severityConditionId": "severity_condition_id",
		"severityImpactId": "severity_impact_id", "labels": "labels", "tagList": "tag_list",
		"teamIds": "team_ids", "restricted": "restricted", "incidentTypeId": "incident_type_id",
		"skipIncidentTypeValues": "skip_incident_type_values",
	}
	for key, target := range fields {
		if value := input[key]; value != nil {
			body[target] = value
		}
	}
	if list, ok := input["impacts"].([]any); ok {
		impacts := make([]any, 0, len(list))
		for _, entry := range list {
			object, ok := entry.(map[string]any)
			if !ok {
				continue
			}
			impact := map[string]any{}
			for key, target := range map[string]string{"type": "type", "id": "id", "conditionId": "condition_id"} {
				if value := object[key]; value != nil {
					impact[target] = value
				}
			}
			impacts = append(impacts, impact)
		}
		body["impacts"] = impacts
	}

	return body
}

func firehydrantNormalizeIncident(object map[string]any) map[string]any {
	str := func(key string) any { return firehydrantNullableString(object[key]) }
	num := func(key string) any { return firehydrantNullableInt(object[key]) }
	flag := func(key string) any {
		if value, ok := object[key].(bool); ok {
			return value
		}
		return nil
	}
	refs := func(key string) []any {
		list, _ := object[key].([]any)
		out := make([]any, 0, len(list))
		for _, item := range list {
			if record, ok := item.(map[string]any); ok {
				out = append(out, firehydrantNormalizeEntityRef(record))
			}
		}
		return out
	}
	tags := make([]any, 0)
	if list, ok := object["tag_list"].([]any); ok {
		tags = append(tags, list...)
	}
	return map[string]any{
		"id": str("id"), "name": str("name"), "number": num("number"), "summary": str("summary"),
		"description": str("description"), "customerImpactSummary": str("customer_impact_summary"),
		"currentMilestone": str("current_milestone"), "severity": str("severity"), "priority": str("priority"),
		"createdAt": str("created_at"), "startedAt": str("started_at"), "updatedAt": str("updated_at"),
		"incidentUrl": str("incident_url"), "active": flag("active"), "restricted": flag("restricted"),
		"services": refs("services"), "environments": refs("environments"), "tags": tags,
		"labels": firehydrantNullableObject(object["labels"]), "raw": object,
	}
}

func firehydrantNormalizeCatalogEntry(object map[string]any) map[string]any {
	str := func(key string) any { return firehydrantNullableString(object[key]) }
	active := make([]any, 0)
	if list, ok := object["active_incidents"].([]any); ok {
		active = append(active, list...)
	}
	var owner any
	if record, ok := object["owner"].(map[string]any); ok {
		owner = firehydrantNormalizeEntityRef(record)
	}
	return map[string]any{
		"id": str("id"), "name": str("name"), "slug": str("slug"), "description": str("description"),
		"serviceTier": firehydrantNullableInt(object["service_tier"]),
		"createdAt":   str("created_at"), "updatedAt": str("updated_at"),
		"activeIncidents": active, "labels": firehydrantNullableObject(object["labels"]),
		"owner": owner, "raw": object,
	}
}

func firehydrantNormalizeEntityRef(object map[string]any) map[string]any {
	return map[string]any{
		"id": firehydrantNullableString(object["id"]), "name": firehydrantNullableString(object["name"]),
		"slug": firehydrantNullableString(object["slug"]), "raw": object,
	}
}

func firehydrantNormalizePagination(value any) map[string]any {
	object, ok := value.(map[string]any)
	if !ok {
		return nil
	}
	out := map[string]any{"raw": object}
	for key, target := range map[string]string{"count": "count", "page": "page", "items": "items", "pages": "pages", "last": "last", "prev": "prev", "next": "next"} {
		out[target] = firehydrantNullableInt(object[key])
	}

	return out
}

func firehydrantNullableString(value any) any {
	if text, ok := value.(string); ok {
		return text
	}

	return nil
}

func firehydrantNullableInt(value any) any {
	if number, ok := value.(float64); ok {
		return int(number)
	}

	return nil
}

func firehydrantNullableObject(value any) any {
	if object, ok := value.(map[string]any); ok {
		return object
	}

	return nil
}

func firehydrantErrorMessage(payload any) string {
	object, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"error", "message"} {
		if value, ok := object[key].(string); ok && value != "" {
			return value
		}
	}
	if list, ok := object["errors"].([]any); ok && len(list) > 0 {
		parts := make([]string, 0, len(list))
		for _, item := range list {
			parts = append(parts, fmt.Sprint(item))
		}
		return strings.Join(parts, ", ")
	}

	return ""
}
