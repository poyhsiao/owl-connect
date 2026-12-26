package productivity

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	"app/services/contract"
	"app/services/providers"
)

const maintainxBaseURL = "https://api.getmaintainx.com/v1"

var (
	maintainxWorkOrderBodyKeys = []string{
		"assetId", "assignees", "estimatedTime", "requesterId", "workRequestId", "workOrderTemplateId",
		"categories", "description", "dueDate", "externalData", "isParent", "startDate", "locationId",
		"priority", "procedureTemplateId", "title", "type", "extraFields", "vendorIds", "partsUsed", "parentId",
	}
	maintainxLocationBodyKeys = []string{"name", "description", "address", "barcode", "parentId", "extraFields", "vendorIds"}
	maintainxUserBodyKeys     = []string{
		"firstName", "lastName", "role", "customRole", "email", "phoneNumber",
		"externalData", "extraFields", "authType", "inviteType", "hourlyRate",
	}
)

type maintainxExecutor struct {
	client  *http.Client
	baseURL string
}

func NewMaintainxExecutor() *maintainxExecutor {
	return &maintainxExecutor{client: http.DefaultClient, baseURL: maintainxBaseURL}
}

func (e *maintainxExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "MaintainX", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	call := providers.ProviderCall{
		Headers: map[string]string{"Authorization": auth.HeaderValue},
		Method:  http.MethodGet,
	}
	var query url.Values
	var emptySuccess bool
	switch req.ActionID {
	case "maintainx.list_work_orders":
		call.URL = e.baseURL + "/workorders"
		query = maintainxListQuery(req.Input, []string{"cursor", "limit", "title", "sort",
			"assets", "notAssets", "locations", "notLocations", "parts", "notParts", "vendors", "notVendors",
			"assignees", "teams", "categories", "notCategories", "priorities", "statuses", "partStatuses", "expand"},
			map[string]string{"showUpcoming": "show_upcoming"})
		if err := maintainxOrganizationHeaders(call.Headers, req.Input, false); err != nil {
			return nil, err
		}
	case "maintainx.get_work_order":
		id, err := maintainxID(req.Input)
		if err != nil {
			return nil, err
		}
		call.URL = e.baseURL + "/workorders/" + id
		query = url.Values{}
		for _, key := range []string{"expand", "useSequentialId"} {
			if value := req.Input[key]; value != nil {
				query.Set(key, providers.ProviderQueryString(value))
			}
		}
	case "maintainx.create_work_order":
		call.Method, call.URL = http.MethodPost, e.baseURL+"/workorders"
		call.Body = providers.ProviderPickMap(req.Input, maintainxWorkOrderBodyKeys...)
		query = maintainxSkipWebhook(req.Input)
		if err := maintainxOrganizationHeaders(call.Headers, req.Input, false); err != nil {
			return nil, err
		}
	case "maintainx.update_work_order":
		id, err := maintainxID(req.Input)
		if err != nil {
			return nil, err
		}
		call.Method, call.URL = http.MethodPatch, e.baseURL+"/workorders/"+id
		call.Body = providers.ProviderPickMap(req.Input, maintainxWorkOrderBodyKeys...)
		query = maintainxSkipWebhook(req.Input)
	case "maintainx.update_work_order_status":
		id, err := maintainxID(req.Input)
		if err != nil {
			return nil, err
		}
		if _, err := providers.ProviderInputString(req.Input, "status"); err != nil {
			return nil, err
		}
		call.Method, call.URL = http.MethodPatch, e.baseURL+"/workorders/"+id+"/status"
		call.Body = map[string]any{"status": req.Input["status"]}
		query = maintainxSkipWebhook(req.Input)
	case "maintainx.list_work_order_comments":
		id, err := maintainxID(req.Input)
		if err != nil {
			return nil, err
		}
		call.URL = e.baseURL + "/workorders/" + id + "/comments"
		query = maintainxPagination(req.Input)
	case "maintainx.create_work_order_comment":
		id, err := maintainxID(req.Input)
		if err != nil {
			return nil, err
		}
		if _, err := providers.ProviderInputString(req.Input, "content"); err != nil {
			return nil, err
		}
		call.Method, call.URL = http.MethodPost, e.baseURL+"/workorders/"+id+"/comments"
		call.Body = map[string]any{"content": req.Input["content"]}
		query = maintainxSkipWebhook(req.Input)
	case "maintainx.list_locations":
		call.URL = e.baseURL + "/locations"
		query = maintainxListQuery(req.Input, []string{"cursor", "limit", "name", "customFieldName", "expand"}, nil)
		if err := maintainxOrganizationHeaders(call.Headers, req.Input, true); err != nil {
			return nil, err
		}
	case "maintainx.get_location":
		id, err := maintainxID(req.Input)
		if err != nil {
			return nil, err
		}
		call.URL = e.baseURL + "/locations/" + id
	case "maintainx.create_location":
		call.Method, call.URL = http.MethodPost, e.baseURL+"/locations"
		call.Body = providers.ProviderPickMap(req.Input, maintainxLocationBodyKeys...)
		query = maintainxSkipWebhook(req.Input)
		if err := maintainxOrganizationHeaders(call.Headers, req.Input, false); err != nil {
			return nil, err
		}
	case "maintainx.update_location":
		id, err := maintainxID(req.Input)
		if err != nil {
			return nil, err
		}
		call.Method, call.URL = http.MethodPatch, e.baseURL+"/locations/"+id
		call.Body = providers.ProviderPickMap(req.Input, maintainxLocationBodyKeys...)
		query = maintainxSkipWebhook(req.Input)
	case "maintainx.delete_location":
		id, err := maintainxID(req.Input)
		if err != nil {
			return nil, err
		}
		call.Method, call.URL, emptySuccess = http.MethodDelete, e.baseURL+"/locations/"+id, true
		query = maintainxSkipWebhook(req.Input)
	case "maintainx.list_users":
		call.URL = e.baseURL + "/users"
		query = maintainxListQuery(req.Input, []string{"cursor", "limit", "email", "expand"},
			map[string]string{"onlyAssignable": "onlyAssignable"})
		if err := maintainxOrganizationHeaders(call.Headers, req.Input, false); err != nil {
			return nil, err
		}
	case "maintainx.get_user":
		id, err := maintainxID(req.Input)
		if err != nil {
			return nil, err
		}
		call.URL = e.baseURL + "/users/" + id
		if err := maintainxOrganizationHeaders(call.Headers, req.Input, false); err != nil {
			return nil, err
		}
	case "maintainx.create_user":
		call.Method, call.URL = http.MethodPost, e.baseURL+"/users"
		call.Body = providers.ProviderPickMap(req.Input, maintainxUserBodyKeys...)
		query = maintainxSkipWebhook(req.Input)
		if err := maintainxOrganizationHeaders(call.Headers, req.Input, false); err != nil {
			return nil, err
		}
	case "maintainx.update_user":
		id, err := maintainxID(req.Input)
		if err != nil {
			return nil, err
		}
		call.Method, call.URL = http.MethodPatch, e.baseURL+"/users/"+id
		call.Body = providers.ProviderPickMap(req.Input, maintainxUserBodyKeys...)
		query = maintainxSkipWebhook(req.Input)
		if err := maintainxOrganizationHeaders(call.Headers, req.Input, false); err != nil {
			return nil, err
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if len(query) > 0 {
		call.URL += "?" + query.Encode()
	}

	raw, _, err := providers.ProviderRESTCall(ctx, e.client, call, "MaintainX", secret, true)
	if err != nil {
		return nil, err
	}
	if emptySuccess {
		return map[string]any{"ok": true}, nil
	}

	return providers.ProviderJSONValue(raw)
}

func maintainxID(input map[string]any) (string, error) {
	value, ok, err := providers.ProviderOptionalInt(input, "id")
	if err != nil || !ok || value <= 0 {
		return "", contract.Errorf(contract.ErrInvalidInput, "id must be a positive integer.")
	}

	return strconv.Itoa(value), nil
}

func maintainxPagination(input map[string]any) url.Values {
	query := url.Values{}
	for _, key := range []string{"cursor", "limit"} {
		if value := input[key]; value != nil {
			query.Set(key, providers.ProviderQueryString(value))
		}
	}

	return query
}

func maintainxSkipWebhook(input map[string]any) url.Values {
	query := url.Values{}
	if value, ok, err := providers.ProviderOptionalBool(input, "skipWebhook"); err == nil && ok {
		query.Set("skipWebhook", providers.ProviderQueryString(value))
	}

	return query
}

func maintainxListQuery(input map[string]any, arrayKeys []string, scalarKeys map[string]string) url.Values {
	query := maintainxPagination(input)
	for _, key := range arrayKeys {
		items, ok := input[key].([]any)
		if !ok {
			continue
		}
		for _, item := range items {
			query.Add(key, providers.ProviderQueryString(item))
		}
	}
	for inputKey, queryKey := range scalarKeys {
		if value := input[inputKey]; value != nil {
			query.Set(queryKey, providers.ProviderQueryString(value))
		}
	}

	return query
}

func maintainxOrganizationHeaders(headers map[string]string, input map[string]any, allowMultiple bool) error {
	orgID, okID, err := providers.ProviderOptionalInt(input, "organizationId")
	if err != nil {
		return err
	}
	orgIDs, okIDs := input["organizationIds"].([]any)
	if okID && okIDs {
		return contract.Errorf(contract.ErrInvalidInput, "Use either organizationId or organizationIds, not both.")
	}
	if okID && orgID > 0 {
		headers["x-organization-id"] = strconv.Itoa(orgID)
	}
	if allowMultiple && okIDs {
		values := make([]string, 0, len(orgIDs))
		for _, item := range orgIDs {
			values = append(values, providers.ProviderQueryString(item))
		}
		headers["x-organization-ids"] = joinCSV(values)
	}

	return nil
}

func joinCSV(values []string) string {
	result := ""
	for i, value := range values {
		if i > 0 {
			result += ","
		}
		result += value
	}

	return result
}
