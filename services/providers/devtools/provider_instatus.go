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

const instatusDefaultBaseURL = "https://api.instatus.com"

var (
	instatusComponentFields        = []string{"name", "description", "status", "order", "showUptime", "grouped", "group", "archived", "translations"}
	instatusComponentUpdateFields  = []string{"name", "description", "status", "order", "showUptime", "grouped", "archived", "translations"}
	instatusIncidentFields         = []string{"name", "message", "components", "started", "status", "notify", "shouldPublish", "statuses", "translations"}
	instatusIncidentEditFields     = []string{"name", "components", "started", "status", "notify", "statuses", "translations"}
	instatusIncidentUpdateFields   = []string{"message", "components", "started", "status", "notify", "statuses", "translations"}
)

type instatusExecutor struct {
	client  *http.Client
	baseURL string
}

func NewInstatusExecutor() *instatusExecutor {
	return &instatusExecutor{client: http.DefaultClient, baseURL: instatusDefaultBaseURL}
}

func (e *instatusExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, apiKey, err := providers.ResolveAPIKeySecret(req.Credentials, "Instatus", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	action := strings.TrimPrefix(req.ActionID, "instatus.")
	path, method, outputKey, fieldList := "", http.MethodGet, "", []string(nil)
	query := url.Values{}
	deletedFallback := ""

	switch action {
	case "list_status_pages":
		path, outputKey = "/v2/pages", "statusPages"
		instatusPagination(req.Input, query)
	case "list_components":
		pageID, err := providers.ProviderInputString(req.Input, "pageId")
		if err != nil {
			return nil, err
		}
		path, outputKey = "/v2/pages/"+providers.JSEncode(pageID)+"/components", "components"
		instatusPagination(req.Input, query)
	case "get_component":
		pageID, componentID, err := instatusTwoIDs(req.Input, "pageId", "componentId")
		if err != nil {
			return nil, err
		}
		path, outputKey = "/v2/pages/"+providers.JSEncode(pageID)+"/components/"+providers.JSEncode(componentID), "component"
	case "create_component":
		if _, err := providers.ProviderInputString(req.Input, "pageId"); err != nil {
			return nil, err
		}
		if _, err := providers.ProviderInputString(req.Input, "name"); err != nil {
			return nil, err
		}
		pageID, _ := providers.ProviderInputString(req.Input, "pageId")
		path, method, outputKey, fieldList = "/v1/"+providers.JSEncode(pageID)+"/components", http.MethodPost, "component", instatusComponentFields
	case "update_component":
		pageID, componentID, err := instatusTwoIDs(req.Input, "pageId", "componentId")
		if err != nil {
			return nil, err
		}
		path, method, outputKey, fieldList = "/v2/pages/"+providers.JSEncode(pageID)+"/components/"+providers.JSEncode(componentID), http.MethodPut, "component", instatusComponentUpdateFields
	case "delete_component":
		pageID, componentID, err := instatusTwoIDs(req.Input, "pageId", "componentId")
		if err != nil {
			return nil, err
		}
		path, method, deletedFallback = "/v1/"+providers.JSEncode(pageID)+"/components/"+providers.JSEncode(componentID), http.MethodDelete, componentID
	case "list_incidents":
		pageID, err := providers.ProviderInputString(req.Input, "pageId")
		if err != nil {
			return nil, err
		}
		path, outputKey = "/v1/"+providers.JSEncode(pageID)+"/incidents", "incidents"
		instatusPagination(req.Input, query)
		instatusStatusQuery(query, "status", req.Input["statuses"])
		instatusStatusQuery(query, "!status", req.Input["excludedStatuses"])
	case "get_incident":
		pageID, incidentID, err := instatusTwoIDs(req.Input, "pageId", "incidentId")
		if err != nil {
			return nil, err
		}
		path, outputKey = "/v1/"+providers.JSEncode(pageID)+"/incidents/"+providers.JSEncode(incidentID), "incident"
	case "create_incident":
		if _, err := providers.ProviderInputString(req.Input, "pageId"); err != nil {
			return nil, err
		}
		if _, err := providers.ProviderInputString(req.Input, "name"); err != nil {
			return nil, err
		}
		if _, err := providers.ProviderInputString(req.Input, "status"); err != nil {
			return nil, err
		}
		pageID, _ := providers.ProviderInputString(req.Input, "pageId")
		path, method, outputKey, fieldList = "/v1/"+providers.JSEncode(pageID)+"/incidents", http.MethodPost, "incident", instatusIncidentFields
	case "update_incident":
		pageID, incidentID, err := instatusTwoIDs(req.Input, "pageId", "incidentId")
		if err != nil {
			return nil, err
		}
		path, method, outputKey, fieldList = "/v1/"+providers.JSEncode(pageID)+"/incidents/"+providers.JSEncode(incidentID), http.MethodPut, "incident", instatusIncidentEditFields
	case "delete_incident":
		pageID, incidentID, err := instatusTwoIDs(req.Input, "pageId", "incidentId")
		if err != nil {
			return nil, err
		}
		path, method, deletedFallback = "/v1/"+providers.JSEncode(pageID)+"/incidents/"+providers.JSEncode(incidentID), http.MethodDelete, incidentID
	case "get_incident_update":
		path, outputKey, err = instatusIncidentUpdatePath(req.Input)
		if err != nil {
			return nil, err
		}
	case "create_incident_update":
		pageID, incidentID, err := instatusTwoIDs(req.Input, "pageId", "incidentId")
		if err != nil {
			return nil, err
		}
		path = "/v1/" + providers.JSEncode(pageID) + "/incidents/" + providers.JSEncode(incidentID) + "/incident-updates"
		method, outputKey, fieldList = http.MethodPost, "incidentUpdate", instatusIncidentUpdateFields
	case "update_incident_update":
		path, outputKey, err = instatusIncidentUpdatePath(req.Input)
		if err != nil {
			return nil, err
		}
		method, fieldList = http.MethodPut, instatusIncidentUpdateFields
	case "delete_incident_update":
		path, _, err = instatusIncidentUpdatePath(req.Input)
		if err != nil {
			return nil, err
		}
		method, deletedFallback = http.MethodDelete, providers.ProviderOptionalString(req.Input, "incidentUpdateId")
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	headers := map[string]string{"authorization": auth.HeaderValue}
	var body any
	if len(fieldList) > 0 {
		body = instatusCompactFields(req.Input, fieldList)
	}
	requestURL := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		requestURL += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: requestURL, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(instatusStatusError(status, payload), apiKey)
	}
	if deletedFallback != "" {
		id := deletedFallback
		if object, ok := payload.(map[string]any); ok {
			if value, ok := object["id"].(string); ok && value != "" {
				id = value
			}
		}
		return map[string]any{"deleted": true, "id": id}, nil
	}
	if outputKey == "statusPages" {
		if list, ok := payload.([]any); ok {
			mapped := make([]any, 0, len(list))
			for _, item := range list {
				if object, ok := item.(map[string]any); ok {
					clean := make(map[string]any, len(object))
					for k, v := range object {
						if k != "secureLink" {
							clean[k] = v
						}
					}
					mapped = append(mapped, clean)
					continue
				}
				mapped = append(mapped, item)
			}
			return map[string]any{outputKey: mapped}, nil
		}
		return map[string]any{outputKey: []any{}}, nil
	}
	if outputKey != "" {
		if list, ok := payload.([]any); ok {
			return map[string]any{outputKey: list}, nil
		}
		return map[string]any{outputKey: payload}, nil
	}

	return payload, nil
}

func instatusPagination(input map[string]any, query url.Values) {
	if page, ok, err := providers.ProviderOptionalInt(input, "page"); err == nil && ok {
		query.Set("page", instatusIntString(page))
	}
	if perPage, ok, err := providers.ProviderOptionalInt(input, "perPage"); err == nil && ok {
		query.Set("per_page", instatusIntString(perPage))
	}
}

func instatusIntString(value int) string {
	return strconv.Itoa(value)
}

func instatusStatusQuery(query url.Values, name string, value any) {
	list, ok := value.([]any)
	if !ok || len(list) == 0 {
		return
	}
	items := make([]string, 0, len(list))
	for _, item := range list {
		items = append(items, providers.ProviderStringValue(item))
	}
	query.Set(name, strings.Join(items, ","))
}

func instatusCompactFields(input map[string]any, fields []string) map[string]any {
	out := make(map[string]any)
	for _, field := range fields {
		if value, ok := input[field]; ok {
			out[field] = value
		}
	}
	return out
}

func instatusTwoIDs(input map[string]any, first, second string) (string, string, error) {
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

func instatusIncidentUpdatePath(input map[string]any) (string, string, error) {
	pageID, incidentID, err := instatusTwoIDs(input, "pageId", "incidentId")
	if err != nil {
		return "", "", err
	}
	updateID, err := providers.ProviderInputString(input, "incidentUpdateId")
	if err != nil {
		return "", "", err
	}
	return "/v1/" + providers.JSEncode(pageID) + "/incidents/" + providers.JSEncode(incidentID) + "/incident-updates/" + providers.JSEncode(updateID), "incidentUpdate", nil
}

func instatusStatusError(status int, payload any) error {
	message := ""
	if object, ok := payload.(map[string]any); ok {
		if nested, ok := object["error"].(map[string]any); ok {
			message = providers.ProviderStringOrEmpty(nested["message"])
		}
		if message == "" {
			message = providers.ProviderStringOrEmpty(object["message"])
		}
		if message == "" {
			message = providers.ProviderStringOrEmpty(object["error"])
		}
	}
	if message == "" {
		if text, ok := payload.(string); ok {
			message = text
		}
	}
	if message == "" {
		message = http.StatusText(status)
	}
	return providers.ProviderStatusError(status, message)
}
