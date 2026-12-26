package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const pipedriveDefaultBaseURL = "https://api.pipedrive.com"

type pipedriveExecutor struct {
	client  *http.Client
	baseURL string
}

func NewPipedriveExecutor() *pipedriveExecutor {
	return &pipedriveExecutor{client: http.DefaultClient, baseURL: pipedriveDefaultBaseURL}
}

type pipedriveOperation struct {
	method  string
	path    string
	idField string
	listKey string
	itemKey string
	search  bool
}

var pipedriveOperations = map[string]pipedriveOperation{
	"pipedrive.list_persons":         {method: http.MethodGet, path: "/api/v2/persons", listKey: "persons"},
	"pipedrive.get_person":           {method: http.MethodGet, path: "/api/v2/persons/{id}", idField: "personId", itemKey: "person"},
	"pipedrive.create_person":        {method: http.MethodPost, path: "/api/v2/persons", itemKey: "person"},
	"pipedrive.update_person":        {method: http.MethodPatch, path: "/api/v2/persons/{id}", idField: "personId", itemKey: "person"},
	"pipedrive.delete_person":        {method: http.MethodDelete, path: "/api/v2/persons/{id}", idField: "personId"},
	"pipedrive.search_persons":       {method: http.MethodGet, path: "/api/v2/persons/search", search: true},
	"pipedrive.list_organizations":   {method: http.MethodGet, path: "/api/v2/organizations", listKey: "organizations"},
	"pipedrive.get_organization":     {method: http.MethodGet, path: "/api/v2/organizations/{id}", idField: "organizationId", itemKey: "organization"},
	"pipedrive.create_organization":  {method: http.MethodPost, path: "/api/v2/organizations", itemKey: "organization"},
	"pipedrive.update_organization":  {method: http.MethodPatch, path: "/api/v2/organizations/{id}", idField: "organizationId", itemKey: "organization"},
	"pipedrive.delete_organization":  {method: http.MethodDelete, path: "/api/v2/organizations/{id}", idField: "organizationId"},
	"pipedrive.search_organizations": {method: http.MethodGet, path: "/api/v2/organizations/search", search: true},
	"pipedrive.list_deals":           {method: http.MethodGet, path: "/api/v2/deals", listKey: "deals"},
	"pipedrive.get_deal":             {method: http.MethodGet, path: "/api/v2/deals/{id}", idField: "dealId", itemKey: "deal"},
	"pipedrive.create_deal":          {method: http.MethodPost, path: "/api/v2/deals", itemKey: "deal"},
	"pipedrive.update_deal":          {method: http.MethodPatch, path: "/api/v2/deals/{id}", idField: "dealId", itemKey: "deal"},
	"pipedrive.delete_deal":          {method: http.MethodDelete, path: "/api/v2/deals/{id}", idField: "dealId"},
	"pipedrive.search_deals":         {method: http.MethodGet, path: "/api/v2/deals/search", search: true},
	"pipedrive.list_activities":      {method: http.MethodGet, path: "/api/v2/activities", listKey: "activities"},
	"pipedrive.get_activity":         {method: http.MethodGet, path: "/api/v2/activities/{id}", idField: "activityId", itemKey: "activity"},
	"pipedrive.create_activity":      {method: http.MethodPost, path: "/api/v2/activities", itemKey: "activity"},
	"pipedrive.update_activity":      {method: http.MethodPatch, path: "/api/v2/activities/{id}", idField: "activityId", itemKey: "activity"},
	"pipedrive.delete_activity":      {method: http.MethodDelete, path: "/api/v2/activities/{id}", idField: "activityId"},
	"pipedrive.list_pipelines":       {method: http.MethodGet, path: "/api/v2/pipelines", listKey: "pipelines"},
	"pipedrive.get_pipeline":         {method: http.MethodGet, path: "/api/v2/pipelines/{id}", idField: "pipelineId", itemKey: "pipeline"},
	"pipedrive.list_stages":          {method: http.MethodGet, path: "/api/v2/stages", listKey: "stages"},
	"pipedrive.get_stage":            {method: http.MethodGet, path: "/api/v2/stages/{id}", idField: "stageId", itemKey: "stage"},
}

var pipedriveCamelCase = regexp.MustCompile(`[A-Z]`)

func (e *pipedriveExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	secret, err := providers.ProviderAPIKey(req.Credentials, "Pipedrive", true)
	if err != nil {
		return nil, err
	}
	if secret == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Pipedrive Connection credential needs an apiKey.")
	}
	op, ok := pipedriveOperations[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	path := op.path
	if op.idField != "" {
		id, err := pipedrivePositiveInt(input, op.idField)
		if err != nil {
			return nil, err
		}
		path = strings.Replace(op.path, "{id}", url.PathEscape(id), 1)
	}
	var query url.Values
	var rawBody string
	headers := map[string]string{
		"accept":       "application/json",
		"content-type": "application/json",
		"x-api-token":  secret,
	}
	if op.method == http.MethodGet {
		query, err = pipedriveQuery(input, op)
		if err != nil {
			return nil, err
		}
	} else if op.method == http.MethodPost || op.method == http.MethodPatch {
		body := pipedriveBody(input, op.idField)
		encoded, err := json.Marshal(body)
		if err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Pipedrive request body is invalid.")
		}
		rawBody = string(encoded)
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  op.method,
		URL:     providers.ProviderURL(strings.TrimRight(e.baseURL, "/"), path, query),
		Headers: headers,
		RawBody: rawBody,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := pipedriveErrorMessage(raw)
		if message == "" {
			message = "Pipedrive request failed"
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	if parseErr != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Pipedrive returned invalid JSON.")
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Pipedrive response must be a JSON object.")
	}
	if success, ok := record["success"].(bool); ok && !success {
		message := pipedriveErrorMessage(raw)
		if message == "" {
			message = "Pipedrive reported an unsuccessful response"
		}
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s", providers.ProviderRedactKey(message, secret))
	}
	return pipedriveShapeOutput(record, op)
}

func pipedriveShapeOutput(record map[string]any, op pipedriveOperation) (any, error) {
	data := record["data"]
	if op.listKey != "" {
		items, ok := data.([]any)
		if !ok {
			items = []any{}
		}
		return map[string]any{op.listKey: items, "nextCursor": pipedriveNextCursor(record)}, nil
	}
	if op.itemKey != "" {
		item, ok := data.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Pipedrive response data must be an object.")
		}
		return map[string]any{op.itemKey: item}, nil
	}
	if op.search {
		dataRecord, ok := data.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Pipedrive search data must be an object.")
		}
		items, ok := dataRecord["items"].([]any)
		if !ok {
			items = []any{}
		}
		return map[string]any{"items": items, "nextCursor": pipedriveNextCursor(record)}, nil
	}
	var id any
	if dataRecord, ok := data.(map[string]any); ok {
		id = dataRecord["id"]
	}
	return map[string]any{"id": id, "deleted": true, "raw": data}, nil
}

func pipedriveNextCursor(record map[string]any) any {
	additional, _ := record["additional_data"].(map[string]any)
	pagination, _ := additional["pagination"].(map[string]any)
	if cursor, ok := pagination["next_cursor"].(string); ok && cursor != "" {
		return cursor
	}
	return nil
}

func pipedriveErrorMessage(raw []byte) string {
	return providers.ProviderJSONErrorMessage(raw, "error", "error_info", "message", "statusText")
}

func pipedrivePositiveInt(input map[string]any, field string) (string, error) {
	value, ok, err := providers.ProviderOptionalNumber(input, field)
	if err != nil || !ok || value != float64(int(value)) || value < 1 {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", field)
	}
	return providers.ProviderStringValue(value), nil
}

func pipedriveSnakeCase(value string) string {
	return pipedriveCamelCase.ReplaceAllStringFunc(value, func(match string) string {
		return "_" + strings.ToLower(match)
	})
}

func pipedriveQuery(input map[string]any, op pipedriveOperation) (url.Values, error) {
	query := url.Values{}
	keys := make([]string, 0, len(input))
	for key := range input {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		if key == op.idField {
			continue
		}
		value := input[key]
		switch typed := value.(type) {
		case string:
			if typed != "" {
				query.Set(pipedriveSnakeCase(key), typed)
			}
		case float64, int:
			query.Set(pipedriveSnakeCase(key), providers.ProviderStringValue(typed))
		case bool:
			query.Set(pipedriveSnakeCase(key), providers.ProviderStringValue(typed))
		}
	}
	if op.search && query.Get("term") == "" {
		term := providers.ProviderOptionalString(input, "query")
		if term == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "term is required.")
		}
		query.Set("term", term)
	}
	return query, nil
}

func pipedriveBody(input map[string]any, omitted string) map[string]any {
	body := make(map[string]any, len(input))
	for key, value := range input {
		if key == omitted || value == nil {
			continue
		}
		body[pipedriveSnakeCase(key)] = value
	}
	return body
}
