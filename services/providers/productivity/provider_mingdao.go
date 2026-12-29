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

const mingdaoAPIBaseURL = "https://api.mingdao.com"

var mingdaoPathFields = []string{
	"worksheetId", "rowId", "field", "processId", "approvalId", "roleId", "userId", "optionsetId", "pageId",
}

type mingdaoRoute struct {
	method      string
	path        string
	pathKeys    []string
	noBody      bool
	retainPath  bool
	successZero bool
	bodyField   string
}

var mingdaoRoutes = map[string]mingdaoRoute{
	"mingdao.get_app":                     {http.MethodGet, "/v3/app", nil, false, false, false, ""},
	"mingdao.list_worksheets":             {http.MethodPost, "/v3/app/worksheets/list", nil, false, false, false, ""},
	"mingdao.get_worksheet":               {http.MethodGet, "/v3/app/worksheets/{worksheetId}", []string{"worksheetId"}, false, false, false, ""},
	"mingdao.list_records":                {http.MethodPost, "/v3/app/worksheets/{worksheetId}/rows/list", []string{"worksheetId"}, false, false, false, ""},
	"mingdao.get_record":                  {http.MethodGet, "/v3/app/worksheets/{worksheetId}/rows/{rowId}", []string{"worksheetId", "rowId"}, false, false, false, ""},
	"mingdao.create_record":               {http.MethodPost, "/v3/app/worksheets/{worksheetId}/rows", []string{"worksheetId"}, false, false, false, ""},
	"mingdao.update_record":               {http.MethodPatch, "/v3/app/worksheets/{worksheetId}/rows/{rowId}", []string{"worksheetId", "rowId"}, false, false, false, ""},
	"mingdao.delete_record":               {http.MethodDelete, "/v3/app/worksheets/{worksheetId}/rows/{rowId}", []string{"worksheetId", "rowId"}, false, false, false, ""},
	"mingdao.batch_create_records":        {http.MethodPost, "/v3/app/worksheets/{worksheetId}/rows/batch", []string{"worksheetId"}, false, false, false, ""},
	"mingdao.batch_update_records":        {http.MethodPatch, "/v3/app/worksheets/{worksheetId}/rows/batch", []string{"worksheetId"}, false, false, false, ""},
	"mingdao.batch_delete_records":        {http.MethodDelete, "/v3/app/worksheets/{worksheetId}/rows/batch", []string{"worksheetId"}, false, false, false, ""},
	"mingdao.get_related_records":         {http.MethodGet, "/v3/app/worksheets/{worksheetId}/rows/{rowId}/relations/{field}", []string{"worksheetId", "rowId", "field"}, false, false, false, ""},
	"mingdao.pivot_records":               {http.MethodPost, "/v3/app/worksheets/{worksheetId}/rows/pivot", []string{"worksheetId"}, false, false, false, ""},
	"mingdao.list_workflows":              {http.MethodGet, "/v3/app/workflow/processes", nil, false, false, false, ""},
	"mingdao.get_workflow":                {http.MethodGet, "/v3/app/workflow/processes/{processId}", []string{"processId"}, false, false, false, ""},
	"mingdao.trigger_workflow":            {http.MethodPost, "/v3/app/workflow/hooks/{processId}", []string{"processId"}, false, false, false, "parameters"},
	"mingdao.list_record_logs":            {http.MethodGet, "/v3/app/worksheets/{worksheetId}/rows/{rowId}/logs", []string{"worksheetId", "rowId"}, false, false, false, ""},
	"mingdao.list_record_discussions":     {http.MethodGet, "/v3/app/worksheets/{worksheetId}/rows/{rowId}/discussions", []string{"worksheetId", "rowId"}, false, false, false, ""},
	"mingdao.get_approval":                {http.MethodGet, "/v3/app/workflow/{worksheetId}/rows/{rowId}/approval/{approvalId}", []string{"worksheetId", "rowId", "approvalId"}, false, false, false, ""},
	"mingdao.list_approvals":              {http.MethodPost, "/v3/app/workflow/{worksheetId}/rows/{rowId}/approval/list", []string{"worksheetId", "rowId"}, false, false, false, ""},
	"mingdao.list_roles":                  {http.MethodGet, "/v3/app/roles", nil, false, false, false, ""},
	"mingdao.get_role":                    {http.MethodGet, "/v3/app/roles/{roleId}", []string{"roleId"}, false, false, false, ""},
	"mingdao.list_optionsets":             {http.MethodGet, "/v3/app/optionsets", nil, false, false, false, ""},
	"mingdao.lookup_users":                {http.MethodGet, "/v3/users/lookup", nil, false, false, false, ""},
	"mingdao.lookup_departments":          {http.MethodGet, "/v3/departments/lookup", nil, false, false, false, ""},
	"mingdao.list_regions":                {http.MethodGet, "/v3/regions", nil, false, false, false, ""},
	"mingdao.list_knowledge":              {http.MethodPost, "/v3/app/knowledge/list", nil, false, false, true, ""},
	"mingdao.search_knowledge":            {http.MethodPost, "/v3/app/knowledge/search", nil, false, false, true, ""},
	"mingdao.create_role":                 {http.MethodPost, "/v3/app/roles", nil, false, false, false, ""},
	"mingdao.delete_role":                 {http.MethodDelete, "/v3/app/roles/{roleId}", []string{"roleId"}, true, false, false, ""},
	"mingdao.add_role_members":            {http.MethodPost, "/v3/app/roles/{roleId}/members", []string{"roleId"}, false, false, false, ""},
	"mingdao.remove_role_members":         {http.MethodDelete, "/v3/app/roles/{roleId}/members", []string{"roleId"}, false, false, false, ""},
	"mingdao.remove_user_from_all_roles":  {http.MethodDelete, "/v3/app/roles/users/{userId}", []string{"userId"}, true, false, false, ""},
	"mingdao.create_optionset":            {http.MethodPost, "/v3/app/optionsets", nil, false, false, false, ""},
	"mingdao.update_optionset":            {http.MethodPut, "/v3/app/optionsets/{optionsetId}", []string{"optionsetId"}, false, false, false, ""},
	"mingdao.disable_optionset":           {http.MethodDelete, "/v3/app/optionsets/{optionsetId}", []string{"optionsetId"}, true, false, false, ""},
	"mingdao.generate_record_share_link":  {http.MethodPost, "/v3/app/worksheets/{worksheetId}/rows/{rowId}/share-link", []string{"worksheetId", "rowId"}, false, false, false, ""},
	"mingdao.create_app_sections":         {http.MethodPost, "/v3/app/sections/batch", nil, false, false, false, ""},
	"mingdao.create_app_items":            {http.MethodPost, "/v3/app/items/batch", nil, false, false, false, ""},
	"mingdao.create_chatbot":              {http.MethodPost, "/v3/app/chatbots", nil, false, false, false, ""},
	"mingdao.create_worksheet":            {http.MethodPost, "/v3/app/worksheets", nil, false, false, false, ""},
	"mingdao.update_worksheet":            {http.MethodPost, "/v3/app/worksheets/{worksheetId}", []string{"worksheetId"}, false, false, false, ""},
	"mingdao.delete_worksheet":            {http.MethodDelete, "/v3/app/worksheets/{worksheetId}", []string{"worksheetId"}, true, false, false, ""},
	"mingdao.batch_create_custom_actions": {http.MethodPost, "/v3/app/worksheets/{worksheetId}/custom-actions/batch", []string{"worksheetId"}, false, true, false, ""},
	"mingdao.update_custom_page":          {http.MethodPut, "/v3/app/custom-pages/{pageId}", []string{"pageId"}, false, false, false, ""},
	"mingdao.batch_create_views":          {http.MethodPost, "/v3/app/worksheets/{worksheetId}/views/batch", []string{"worksheetId"}, false, false, false, ""},
	"mingdao.create_chart":                {http.MethodPost, "/v3/app/worksheets/{worksheetId}/charts", []string{"worksheetId"}, false, false, false, ""},
}

type mingdaoExecutor struct {
	client  *http.Client
	baseURL string
	sign    string
}

func NewMingdaoExecutor() *mingdaoExecutor {
	return &mingdaoExecutor{client: http.DefaultClient, baseURL: mingdaoAPIBaseURL}
}

func (e *mingdaoExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Mingdao", providers.APIKeyHeader("HAP-Appkey", ""))
	if err != nil {
		return nil, err
	}
	sign := e.sign
	if sign == "" {
		var fields map[string]any
		if err := json.Unmarshal([]byte(req.Credentials), &fields); err != nil {
			return nil, contract.Errorf(contract.ErrCredentialInvalid, "Mingdao credential must be a JSON object.")
		}
		sign = providers.ProviderOptionalString(fields, "sign")
	}
	if sign == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "Mingdao sign is required.")
	}

	route, ok := mingdaoRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	path, query, body, err := mingdaoBuildRequest(route, req.Input)
	if err != nil {
		return nil, err
	}
	requestURL := e.baseURL + path
	if len(query) > 0 {
		requestURL += "?" + query.Encode()
	}
	call := providers.ProviderCall{
		Method:  route.method,
		URL:     requestURL,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue, "HAP-Sign": sign, "Accept": "application/json"},
	}
	if !route.noBody && route.method != http.MethodGet && body != nil {
		call.Body = body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secret, sign)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secret, sign)
	}
	if status == http.StatusTooManyRequests {
		return nil, providers.ProviderRedactAll(contract.Errorf(&contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests}, "Mingdao request rate limit exceeded."), secret, sign)
	}
	envelope, ok := payload.(map[string]any)
	if !ok {
		return nil, providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "Mingdao returned an invalid response."), secret, sign)
	}
	successCode := 1
	if route.successZero {
		successCode = 0
	}
	code, hasCode, err := providers.ProviderOptionalInt(envelope, "error_code")
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secret, sign)
	}
	if !hasCode {
		code, hasCode, err = providers.ProviderOptionalInt(envelope, "errorCode")
		if err != nil {
			return nil, providers.ProviderRedactAll(err, secret, sign)
		}
	}
	failed := status < 200 || status >= 300 || envelope["success"] == false || (hasCode && code != successCode)
	if failed {
		message := providers.ProviderOptionalString(envelope, "error_msg")
		if message == "" {
			message = providers.ProviderOptionalString(envelope, "errorMsg")
		}
		if code == 51 || code == 90000 || code == 90001 {
			return nil, providers.ProviderRedactAll(contract.Errorf(&contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests}, "%s", mingdaoErrorMessage(message, code)), secret, sign)
		}
		if status < 200 || status >= 300 {
			return nil, providers.ProviderRedactAll(providers.ProviderStatusError(status, mingdaoErrorMessage(message, code)), secret, sign)
		}
		return nil, providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "%s", mingdaoErrorMessage(message, code)), secret, sign)
	}
	data, exists := envelope["data"]
	if !exists {
		return nil, providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "Mingdao response is missing data."), secret, sign)
	}
	return map[string]any{"data": data}, nil
}

func mingdaoBuildRequest(route mingdaoRoute, input map[string]any) (string, url.Values, map[string]any, error) {
	path := route.path
	payload := make(map[string]any, len(input))
	for key, value := range input {
		if value != nil {
			payload[key] = value
		}
	}
	for _, field := range mingdaoPathFields {
		if !strings.Contains(path, "{"+field+"}") {
			continue
		}
		value := providers.ProviderStringValue(payload[field])
		if value == "" || value == "." || value == ".." {
			return "", nil, nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a valid path segment.", field)
		}
		path = strings.Replace(path, "{"+field+"}", providers.JSEncode(value), 1)
		if !route.retainPath {
			delete(payload, field)
		}
	}
	query := url.Values{}
	if route.method == http.MethodGet {
		for key, value := range payload {
			switch typed := value.(type) {
			case []any:
				for _, item := range typed {
					query.Add(key, providers.ProviderStringValue(item))
				}
			default:
				query.Set(key, providers.ProviderStringValue(value))
			}
		}
		return path, query, nil, nil
	}
	if route.bodyField != "" {
		body, ok := payload[route.bodyField].(map[string]any)
		if !ok {
			return "", nil, nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an object.", route.bodyField)
		}
		return path, query, body, nil
	}
	return path, query, payload, nil
}

func mingdaoErrorMessage(message string, code int) string {
	if message != "" {
		return message
	}
	return "Mingdao request failed (" + strconv.Itoa(code) + ")"
}
