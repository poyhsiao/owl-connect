package productivity

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const kommoHostSuffix = ".kommo.com"

// kommoExecutor implements the Kommo CRM account, lead, contact, company, task,
// user and pipeline actions.
type kommoExecutor struct {
	client  *http.Client
	baseURL string
}

func NewKommoExecutor() *kommoExecutor {
	return &kommoExecutor{client: http.DefaultClient}
}

func (e *kommoExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Kommo", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	var credential struct {
		Subdomain  string `json:"subdomain"`
		APIBaseURL string `json:"apiBaseUrl"`
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Kommo Connection credential must be JSON with an apiKey and subdomain.")
	}
	baseURL, err := kommoBaseURL(credential.Subdomain, credential.APIBaseURL)
	if err != nil {
		return nil, err
	}
	if e.baseURL != "" {
		baseURL = e.baseURL
	}

	input := req.Input
	query := url.Values{}
	var path, collection, entity string
	var idErr error

	switch req.ActionID {
	case "kommo.get_account":
		path, entity = "/api/v4/account", "account"
		kommoQuery(query, input, []string{"with"})
	case "kommo.list_leads":
		path, collection = "/api/v4/leads", "leads"
		idErr = kommoEntityQuery(query, input, "lead")
	case "kommo.get_lead":
		var id string
		id, idErr = kommoRequiredID(input, "id")
		path, entity = "/api/v4/leads/"+id, "lead"
		kommoQuery(query, input, []string{"with"})
	case "kommo.list_contacts":
		path, collection = "/api/v4/contacts", "contacts"
		idErr = kommoEntityQuery(query, input, "contact")
	case "kommo.get_contact":
		var id string
		id, idErr = kommoRequiredID(input, "id")
		path, entity = "/api/v4/contacts/"+id, "contact"
		kommoQuery(query, input, []string{"with"})
	case "kommo.list_companies":
		path, collection = "/api/v4/companies", "companies"
		idErr = kommoEntityQuery(query, input, "company")
	case "kommo.get_company":
		var id string
		id, idErr = kommoRequiredID(input, "id")
		path, entity = "/api/v4/companies/"+id, "company"
		kommoQuery(query, input, []string{"with"})
	case "kommo.list_tasks":
		path, collection = "/api/v4/tasks", "tasks"
		idErr = kommoTaskQuery(query, input)
	case "kommo.get_task":
		var id string
		id, idErr = kommoRequiredID(input, "id")
		path, entity = "/api/v4/tasks/"+id, "task"
	case "kommo.list_users":
		path, collection = "/api/v4/users", "users"
		kommoQuery(query, input, []string{"with", "page", "limit"})
	case "kommo.get_user":
		var id string
		id, idErr = kommoRequiredID(input, "id")
		path, entity = "/api/v4/users/"+id, "user"
		kommoQuery(query, input, []string{"with"})
	case "kommo.list_pipelines":
		path, collection = "/api/v4/leads/pipelines", "pipelines"
	case "kommo.get_pipeline":
		var id string
		id, idErr = kommoRequiredID(input, "id")
		path, entity = "/api/v4/leads/pipelines/"+id, "pipeline"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if idErr != nil {
		return nil, idErr
	}

	target := strings.TrimRight(baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet, URL: target, Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderUpstreamError(raw, status, secret, "Kommo")
	}
	payload, err := providers.ProviderJSONObject(raw, "Kommo response")
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if entity != "" {
		return map[string]any{entity: payload, "raw": payload}, nil
	}
	out := map[string]any{"raw": payload}
	embedded, ok := payload["_embedded"].(map[string]any)
	if ok {
		if items, ok := embedded[collection].([]any); ok {
			out[collection] = items
		}
	} else {
		out[collection] = []any{}
	}
	for _, field := range []string{"_page", "_page_count", "_total_items", "_links"} {
		if value, ok := payload[field]; ok {
			out[strings.TrimPrefix(field, "_")] = value
		}
	}
	return out, nil
}

func kommoBaseURL(subdomain, apiBaseURL string) (string, error) {
	value := strings.TrimSpace(subdomain)
	if value == "" {
		value = strings.TrimSpace(apiBaseURL)
	}
	if value == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "Kommo requires a subdomain in the Connection credential.")
	}
	if !strings.Contains(value, "://") && strings.Contains(value, ".") {
		value = "https://" + value
	}
	if strings.Contains(value, "://") {
		parsed, err := url.Parse(value)
		if err != nil || !strings.HasSuffix(strings.ToLower(parsed.Hostname()), kommoHostSuffix) {
			return "", contract.Errorf(contract.ErrCredentialInvalid, "Kommo subdomain must be a *.kommo.com host.")
		}
		value = strings.TrimSuffix(strings.ToLower(parsed.Hostname()), kommoHostSuffix)
	}
	if !kommoSafeSubdomain(value) {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "Kommo subdomain must be a valid *.kommo.com account subdomain.")
	}
	return "https://" + value + kommoHostSuffix, nil
}

func kommoSafeSubdomain(value string) bool {
	if value == "" {
		return false
	}
	if strings.Contains(value, ".") || strings.HasPrefix(value, "-") || strings.HasSuffix(value, "-") {
		return false
	}
	for _, char := range value {
		isLetter := char >= 'a' && char <= 'z'
		isDigit := char >= '0' && char <= '9'
		if !isLetter && !isDigit && char != '-' {
			return false
		}
	}
	return true
}

func kommoRequiredID(input map[string]any, name string) (string, error) {
	invalid := contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", name)
	var id int64
	switch typed := input[name].(type) {
	case float64:
		if typed != math.Trunc(typed) || typed < 1 || typed > 9007199254740991 {
			return "", invalid
		}
		id = int64(typed)
	case int:
		if typed < 1 {
			return "", invalid
		}
		id = int64(typed)
	case string:
		parsed, err := strconv.ParseInt(strings.TrimSpace(typed), 10, 64)
		if err != nil || parsed < 1 {
			return "", invalid
		}
		id = parsed
	default:
		return "", invalid
	}
	return strconv.FormatInt(id, 10), nil
}

func kommoQuery(query url.Values, input map[string]any, fields []string) {
	for _, field := range fields {
		kommoSet(query, field, input[field])
	}
}

func kommoPresent(value any) bool {
	switch typed := value.(type) {
	case nil:
		return false
	case string:
		return strings.TrimSpace(typed) != ""
	default:
		return true
	}
}

func kommoSet(query url.Values, key string, value any) {
	switch typed := value.(type) {
	case string:
		if strings.TrimSpace(typed) != "" {
			query.Set(key, typed)
		}
	case float64, int, bool:
		query.Set(key, fmt.Sprint(typed))
	case []any:
		items := make([]string, 0, len(typed))
		for _, item := range typed {
			if providers.ProviderStringValue(item) != "" {
				items = append(items, providers.ProviderStringValue(item))
			}
		}
		for _, item := range items {
			query.Add(key, item)
		}
	}
}

func kommoArray(query url.Values, key string, value any) {
	if items, ok := value.([]any); ok && len(items) > 0 {
		kommoSet(query, key, items)
	}
}

func kommoEntityQuery(query url.Values, input map[string]any, entity string) error {
	kommoQuery(query, input, []string{"page", "limit", "query", "with"})
	kommoSet(query, "order[updated_at]", input["orderUpdatedAt"])
	kommoSet(query, "order[id]", input["orderId"])
	kommoArray(query, "filter[id][]", input["ids"])
	kommoArray(query, "filter[name][]", input["names"])
	kommoArray(query, "filter[created_by][]", input["createdByIds"])
	kommoArray(query, "filter[updated_by][]", input["updatedByIds"])
	kommoArray(query, "filter[responsible_user_id][]", input["responsibleUserIds"])
	kommoSet(query, "filter[updated_at][from]", input["updatedAtFrom"])
	kommoSet(query, "filter[updated_at][to]", input["updatedAtTo"])
	kommoSet(query, "filter[closest_task_at][from]", input["closestTaskAtFrom"])
	kommoSet(query, "filter[closest_task_at][to]", input["closestTaskAtTo"])
	if entity == "lead" {
		if kommoPresent(input["statusPipelineId"]) != kommoPresent(input["statusId"]) {
			return contract.Errorf(contract.ErrInvalidInput, "statusPipelineId and statusId must be provided together.")
		}
		kommoSet(query, "order[created_at]", input["orderCreatedAt"])
		kommoSet(query, "filter[price]", input["price"])
		kommoSet(query, "filter[created_at][from]", input["createdAtFrom"])
		kommoSet(query, "filter[created_at][to]", input["createdAtTo"])
		kommoSet(query, "filter[closed_at][from]", input["closedAtFrom"])
		kommoSet(query, "filter[closed_at][to]", input["closedAtTo"])
		kommoArray(query, "filter[pipeline_id][]", input["pipelineIds"])
		kommoSet(query, "filter[statuses][0][pipeline_id]", input["statusPipelineId"])
		kommoSet(query, "filter[statuses][0][status_id]", input["statusId"])
	}
	if entity == "company" {
		kommoSet(query, "filter[created_at][from]", input["createdAtFrom"])
		kommoSet(query, "filter[created_at][to]", input["createdAtTo"])
	}
	return nil
}

func kommoTaskQuery(query url.Values, input map[string]any) error {
	kommoQuery(query, input, []string{"page", "limit"})
	kommoArray(query, "filter[responsible_user_id][]", input["responsibleUserIds"])
	if completed, ok := input["isCompleted"].(bool); ok {
		if completed {
			query.Set("filter[is_completed]", "1")
		} else {
			query.Set("filter[is_completed]", "0")
		}
	}
	kommoArray(query, "filter[task_type][]", input["taskTypeIds"])
	kommoSet(query, "filter[entity_type]", input["entityType"])
	if _, hasIDs := input["entityIds"].([]any); hasIDs && !kommoPresent(input["entityType"]) {
		return contract.Errorf(contract.ErrInvalidInput, "entityType is required when entityIds is provided.")
	}
	kommoArray(query, "filter[entity_id][]", input["entityIds"])
	kommoArray(query, "filter[id][]", input["ids"])
	kommoSet(query, "filter[updated_at]", input["updatedAt"])
	kommoSet(query, "filter[updated_at][from]", input["updatedAtFrom"])
	kommoSet(query, "filter[updated_at][to]", input["updatedAtTo"])
	kommoSet(query, "order[complete_till]", input["orderCompleteTill"])
	kommoSet(query, "order[created_at]", input["orderCreatedAt"])
	kommoSet(query, "order[id]", input["orderId"])
	return nil
}
