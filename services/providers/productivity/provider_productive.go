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

const productiveAPIBaseURL = "https://api.productive.io/api/v2"

type productiveExecutor struct {
	client  *http.Client
	baseURL string
}

func NewProductiveExecutor() *productiveExecutor {
	return &productiveExecutor{client: http.DefaultClient, baseURL: productiveAPIBaseURL}
}

var productiveActionNames = map[string]bool{
	"productive.create_task":       true,
	"productive.create_time_entry": true,
	"productive.delete_time_entry": true,
	"productive.get_task":          true,
	"productive.list_tasks":        true,
	"productive.list_time_entries": true,
	"productive.update_task":       true,
	"productive.update_time_entry": true,
}

type productiveCredential struct {
	APIKey         string `json:"apiKey"`
	OrganizationID string `json:"organizationId"`
}

func (e *productiveExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !productiveActionNames[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if strings.TrimSpace(req.Credentials) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Productive Connection has no api_key credential.")
	}
	var credential productiveCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Productive Connection credential must be JSON with an apiKey and organizationId.")
	}
	secret := strings.TrimSpace(credential.APIKey)
	orgID := strings.TrimSpace(credential.OrganizationID)
	if secret == "" || orgID == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Productive Connection credential needs an apiKey and organizationId.")
	}

	method, path := http.MethodGet, ""
	var body map[string]any
	switch req.ActionID {
	case "productive.list_tasks":
		path = productiveListPath("tasks", req.Input)
	case "productive.get_task":
		id, err := providers.ProviderInputString(req.Input, "taskId")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		if include := providers.ProviderOptionalString(req.Input, "include"); include != "" {
			query.Set("include", include)
		}
		path = "tasks/" + providers.JSEncode(id) + productiveQuerySuffix(query)
	case "productive.create_task":
		title, err := providers.ProviderInputString(req.Input, "title")
		if err != nil {
			return nil, err
		}
		attrs, err := productiveAttributes(req.Input, map[string]string{"title": "title", "description": "description", "dueDate": "due_date"})
		if err != nil {
			return nil, err
		}
		attrs["title"] = title
		method, path, body = http.MethodPost, "tasks", productiveJSONAPI("tasks", attrs, req.Input["relationships"], "")
	case "productive.update_task":
		id, err := providers.ProviderInputString(req.Input, "taskId")
		if err != nil {
			return nil, err
		}
		attrs, err := productiveAttributes(req.Input, map[string]string{"title": "title", "description": "description", "dueDate": "due_date"})
		if err != nil {
			return nil, err
		}
		if err := productiveEnsureUpdate(attrs, req.Input["relationships"]); err != nil {
			return nil, err
		}
		method, path, body = http.MethodPatch, "tasks/"+providers.JSEncode(id), productiveJSONAPI("tasks", attrs, req.Input["relationships"], id)
	case "productive.list_time_entries":
		path = productiveListPath("time_entries", req.Input)
	case "productive.create_time_entry":
		date, err := providers.ProviderInputString(req.Input, "date")
		if err != nil {
			return nil, err
		}
		timeValue, err := providers.ProviderInputString(req.Input, "time")
		if err != nil {
			return nil, err
		}
		personID, err := providers.ProviderInputString(req.Input, "personId")
		if err != nil {
			return nil, err
		}
		serviceID, err := providers.ProviderInputString(req.Input, "serviceId")
		if err != nil {
			return nil, err
		}
		attrs, err := productiveAttributes(req.Input, map[string]string{"date": "date", "time": "time", "note": "note", "billable": "billable"})
		if err != nil {
			return nil, err
		}
		attrs["date"], attrs["time"] = date, timeValue
		relationships := productiveRelationships(req.Input["relationships"])
		relationships["person"] = map[string]string{"type": "people", "id": personID}
		relationships["service"] = map[string]string{"type": "services", "id": serviceID}
		method, path = http.MethodPost, "time_entries"
		body = productiveJSONAPIBody("time_entries", "", attrs, relationships)
	case "productive.update_time_entry":
		id, err := providers.ProviderInputString(req.Input, "timeEntryId")
		if err != nil {
			return nil, err
		}
		attrs, err := productiveAttributes(req.Input, map[string]string{"date": "date", "time": "time", "note": "note", "billable": "billable"})
		if err != nil {
			return nil, err
		}
		if err := productiveEnsureUpdate(attrs, req.Input["relationships"]); err != nil {
			return nil, err
		}
		method, path, body = http.MethodPatch, "time_entries/"+providers.JSEncode(id), productiveJSONAPI("time_entries", attrs, req.Input["relationships"], id)
	case "productive.delete_time_entry":
		id, err := providers.ProviderInputString(req.Input, "timeEntryId")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodDelete, "time_entries/"+providers.JSEncode(id)
	}

	headers := map[string]string{"accept": "application/vnd.api+json", "x-auth-token": secret, "x-organization-id": orgID}
	if body != nil {
		headers["content-type"] = "application/vnd.api+json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     strings.TrimRight(e.baseURL, "/") + "/" + path,
		Body:    body,
		Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secret, orgID)
	}
	if status == http.StatusNoContent {
		return map[string]any{"success": true}, nil
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := productiveErrorMessage(payload)
		if message == "" {
			message = providers.ProviderExtractErrorMessage(raw)
		}
		if status == http.StatusTooManyRequests || status == http.StatusUnauthorized || status == http.StatusForbidden || status >= 500 {
			return nil, providers.ProviderRedactAll(providers.ProviderStatusError(status, message), secret, orgID)
		}
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s", providers.ProviderRedactKey(message, secret, orgID))
	}
	if parseErr != nil {
		return nil, providers.ProviderRedactAll(parseErr, secret, orgID)
	}
	if payload == nil {
		return map[string]any{}, nil
	}
	return payload, nil
}

func productiveListPath(resource string, input map[string]any) string {
	query := url.Values{}
	if pageNumber, ok, err := providers.ProviderOptionalInt(input, "pageNumber"); err == nil && ok {
		query.Set("page[number]", strconv.Itoa(pageNumber))
	}
	if pageSize, ok, err := providers.ProviderOptionalInt(input, "pageSize"); err == nil && ok {
		query.Set("page[size]", strconv.Itoa(pageSize))
	}
	if sort := providers.ProviderOptionalString(input, "sort"); sort != "" {
		query.Set("sort", sort)
	}
	if include := providers.ProviderOptionalString(input, "include"); include != "" {
		query.Set("include", include)
	}
	if filter, ok, err := providers.ProviderOptionalObject(input, "filter"); err == nil && ok {
		for key, value := range filter {
			switch typed := value.(type) {
			case string:
				query.Set("filter["+key+"]", typed)
			case float64:
				query.Set("filter["+key+"]", strconv.FormatFloat(typed, 'f', -1, 64))
			case bool:
				query.Set("filter["+key+"]", strconv.FormatBool(typed))
			}
		}
	}
	return resource + productiveQuerySuffix(query)
}

func productiveQuerySuffix(query url.Values) string {
	if len(query) == 0 {
		return ""
	}
	return "?" + query.Encode()
}

func productiveAttributes(input map[string]any, fields map[string]string) (map[string]any, error) {
	attrs := map[string]any{}
	if provided, ok, err := providers.ProviderOptionalObject(input, "attributes"); err != nil {
		return nil, err
	} else if ok {
		for key, value := range provided {
			attrs[key] = value
		}
	}
	for inputKey, attrKey := range fields {
		if value, exists := input[inputKey]; exists && value != nil {
			attrs[attrKey] = value
		}
	}
	return attrs, nil
}

func productiveRelationships(value any) map[string]map[string]string {
	out := map[string]map[string]string{}
	record, ok := value.(map[string]any)
	if !ok {
		return out
	}
	for key, item := range record {
		entry, ok := item.(map[string]any)
		if !ok {
			continue
		}
		relType, _ := entry["type"].(string)
		relID, _ := entry["id"].(string)
		if relType != "" && relID != "" {
			out[key] = map[string]string{"type": relType, "id": relID}
		}
	}
	return out
}

func productiveEnsureUpdate(attrs map[string]any, relationships any) error {
	if len(attrs) > 0 || len(productiveRelationships(relationships)) > 0 {
		return nil
	}
	return contract.Errorf(contract.ErrInvalidInput, "at least one field is required.")
}

func productiveJSONAPI(resource string, attrs map[string]any, relationships any, id string) map[string]any {
	return productiveJSONAPIBody(resource, id, attrs, productiveRelationships(relationships))
}

func productiveJSONAPIBody(resource, id string, attrs map[string]any, relationships map[string]map[string]string) map[string]any {
	data := map[string]any{"type": resource, "attributes": attrs}
	if id != "" {
		data["id"] = id
	}
	if len(relationships) > 0 {
		rels := map[string]any{}
		for key, rel := range relationships {
			rels[key] = map[string]any{"data": rel}
		}
		data["relationships"] = rels
	}
	return map[string]any{"data": data}
}

func productiveErrorMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	if errors, ok := record["errors"].([]any); ok && len(errors) > 0 {
		if entry, ok := errors[0].(map[string]any); ok {
			for _, key := range []string{"detail", "title", "message"} {
				if text, ok := entry[key].(string); ok && text != "" {
					return text
				}
			}
		}
	}
	for _, key := range []string{"error", "message", "detail"} {
		if text, ok := record[key].(string); ok && text != "" {
			return text
		}
	}
	return ""
}
