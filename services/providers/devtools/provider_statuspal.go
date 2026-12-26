package devtools

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	"app/services/contract"
	"app/services/providers"
)

const statuspalAPIBaseURL = "https://statuspal.io/api/v2"

type statuspalExecutor struct {
	client  *http.Client
	baseURL string
}

func NewStatuspalExecutor() *statuspalExecutor {
	return &statuspalExecutor{client: http.DefaultClient, baseURL: statuspalAPIBaseURL}
}

func (e *statuspalExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	apiKey, err := providers.ProviderAPIKey(req.Credentials, "StatusPal", true)
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	path, query := "", url.Values{}
	key, mode, authenticated := "", "", true
	switch req.ActionID {
	case "statuspal.get_status_page_status":
		subdomain, err := providers.ProviderInputString(input, "subdomain")
		if err != nil {
			return nil, err
		}
		path, key, mode, authenticated = "/status_pages/"+url.PathEscape(subdomain)+"/status", "statusPage", "status", false
	case "statuspal.get_status_page_summary":
		subdomain, err := providers.ProviderInputString(input, "subdomain")
		if err != nil {
			return nil, err
		}
		path, mode, authenticated = "/status_pages/"+url.PathEscape(subdomain)+"/summary", "summary", false
	case "statuspal.list_services":
		subdomain, err := providers.ProviderInputString(input, "subdomain")
		if err != nil {
			return nil, err
		}
		path, key, mode = "/status_pages/"+url.PathEscape(subdomain)+"/services", "services", "list"
	case "statuspal.get_service":
		subdomain, err := providers.ProviderInputString(input, "subdomain")
		if err != nil {
			return nil, err
		}
		serviceID, err := providers.ProviderRequiredInt(input, "serviceId")
		if err != nil {
			return nil, err
		}
		path, key, mode = "/status_pages/"+url.PathEscape(subdomain)+"/services/"+strconv.Itoa(serviceID), "service", "single"
	case "statuspal.list_incidents":
		subdomain, err := providers.ProviderInputString(input, "subdomain")
		if err != nil {
			return nil, err
		}
		path, key, mode, authenticated = "/status_pages/"+url.PathEscape(subdomain)+"/incidents", "incidents", "list", false
		for _, field := range []string{"before", "after", "limit", "type"} {
			if value := providers.ProviderStringValue(input[field]); value != "" {
				query.Set(field, value)
			}
		}
	case "statuspal.get_incident":
		subdomain, err := providers.ProviderInputString(input, "subdomain")
		if err != nil {
			return nil, err
		}
		incidentID, err := providers.ProviderRequiredInt(input, "incidentId")
		if err != nil {
			return nil, err
		}
		path, key, mode, authenticated = "/status_pages/"+url.PathEscape(subdomain)+"/incidents/"+strconv.Itoa(incidentID), "incident", "single", false
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	endpoint := e.baseURL + path
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}
	headers := map[string]string{"accept": "application/json"}
	if authenticated {
		headers["authorization"] = apiKey
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet, URL: endpoint, Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderJSONErrorMessage(raw, "error", "message", "detail")
		if message == "" {
			message = "StatusPal request failed with " + strconv.Itoa(status) + "."
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), apiKey)
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, err
	}
	switch mode {
	case "status":
		record, ok := value.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "StatusPal status response must be an object.")
		}
		page := statuspalStatusPage(record)
		return map[string]any{"statusPage": page, "raw": record}, nil
	case "summary":
		record, ok := value.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "StatusPal summary response must be an object.")
		}
		out := map[string]any{
			"statusPage":           statuspalStatusPage(record),
			"services":             statuspalNormalizeList(statuspalRecords(record["services"]), statuspalService),
			"incidents":            statuspalNormalizeList(statuspalRecords(record["incidents"]), statuspalIncident),
			"maintenances":         statuspalNormalizeList(statuspalRecords(record["maintenances"]), statuspalIncident),
			"upcomingMaintenances": statuspalNormalizeList(statuspalRecords(record["upcoming_maintenances"]), statuspalIncident),
			"infoNotices":          statuspalRecords(record["info_notices"]),
			"currentStatusType":    record["current_status_type"],
			"raw":                  record,
		}
		if out["currentStatusType"] == nil {
			out["currentStatusType"] = record["currentStatusType"]
		}
		return out, nil
	case "list":
		var rawItems []map[string]any
		switch typed := value.(type) {
		case []any:
			rawItems = statuspalRecords(typed)
		case map[string]any:
			items, _ := typed[key].([]any)
			rawItems = statuspalRecords(items)
		}
		normalize := statuspalService
		if key == "incidents" {
			normalize = statuspalIncident
		}
		return map[string]any{key: statuspalNormalizeList(rawItems, normalize), "raw": rawItems}, nil
	default:
		record, ok := value.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "StatusPal response must be an object.")
		}
		normalize := statuspalService
		if key == "incident" {
			normalize = statuspalIncident
		}
		return map[string]any{key: normalize(record), "raw": record}, nil
	}
}

func statuspalRecords(value any) []map[string]any {
	items, _ := value.([]any)
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		if record, ok := item.(map[string]any); ok {
			out = append(out, record)
		}
	}
	return out
}

func statuspalNormalizeList(items []map[string]any, normalize func(map[string]any) map[string]any) []any {
	out := make([]any, 0, len(items))
	for _, item := range items {
		out = append(out, normalize(item))
	}
	return out
}

func statuspalStatusPage(record map[string]any) map[string]any {
	page, ok := record["status_page"].(map[string]any)
	if !ok {
		page, ok = record["statusPage"].(map[string]any)
		if !ok {
			page = record
		}
	}
	out := map[string]any{}
	for key, value := range page {
		out[key] = value
	}
	if out["current_incident_type"] == nil {
		out["current_incident_type"] = ""
	}
	return out
}

func statuspalService(raw map[string]any) map[string]any {
	out := map[string]any{}
	for key, value := range raw {
		out[key] = value
	}
	if out["current_incident_type"] == nil {
		out["current_incident_type"] = ""
	}
	if children, ok := raw["children"].([]any); ok {
		out["children"] = children
	} else {
		out["children"] = []any{}
	}
	return out
}

func statuspalIncident(raw map[string]any) map[string]any {
	out := map[string]any{}
	for key, value := range raw {
		out[key] = value
	}
	if out["ends_at"] == nil {
		out["ends_at"] = ""
	}
	if ids, ok := raw["service_ids"].([]any); ok {
		out["service_ids"] = ids
	} else {
		out["service_ids"] = []any{}
	}
	return out
}
