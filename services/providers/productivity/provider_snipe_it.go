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

type snipeItCredential struct {
	APIKey      string `json:"apiKey"`
	InstanceURL string `json:"instanceUrl"`
}

type snipeItExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSnipeItExecutor() *snipeItExecutor {
	return &snipeItExecutor{client: http.DefaultClient}
}

var snipeItQueryFields = map[string]map[string]string{
	"list_hardware": {
		"orderNumber": "order_number", "modelId": "model_id", "categoryId": "category_id",
		"manufacturerId": "manufacturer_id", "companyId": "company_id", "locationId": "location_id",
		"status": "status", "statusId": "status_id", "assignedTo": "assigned_to",
		"assignedType": "assigned_type", "filter": "filter",
	},
	"list_users": {
		"firstName": "first_name", "lastName": "last_name", "username": "username", "email": "email",
		"employeeNum": "employee_num", "state": "state", "zip": "zip", "country": "country",
		"groupId": "group_id", "departmentId": "department_id", "companyId": "company_id",
		"locationId": "location_id", "deleted": "deleted", "all": "all", "ldapImport": "ldap_import",
		"assetsCount": "assets_count", "licensesCount": "licenses_count",
		"accessoriesCount": "accessories_count", "consumablesCount": "consumables_count",
		"remote": "remote", "vip": "vip", "startDate": "start_date", "endDate": "end_date", "filter": "filter",
	},
	"list_companies": {"name": "name"},
	"list_categories": {
		"name": "name", "categoryId": "category_id", "categoryType": "category_type",
		"useDefaultEula": "use_default_eula", "requireAcceptance": "require_acceptance",
		"checkinEmail": "checkin_email",
	},
	"list_status_labels": {"name": "name", "statusType": "status_type"},
}

var snipeItListKeys = map[string]string{
	"list_hardware":      "hardware",
	"list_users":         "users",
	"list_companies":     "companies",
	"list_categories":    "categories",
	"list_status_labels": "statusLabels",
}

var snipeItPaths = map[string]string{
	"get_current_user":   "/users/me",
	"list_hardware":      "/hardware",
	"list_users":         "/users",
	"list_companies":     "/companies",
	"list_categories":    "/categories",
	"list_status_labels": "/statuslabels",
}

func (e *snipeItExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var credential snipeItCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Snipe-IT Connection credential must be JSON with apiKey and instanceUrl.")
	}
	apiKey := strings.TrimSpace(credential.APIKey)
	if apiKey == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Snipe-IT Connection credential needs an apiKey.")
	}
	baseURL := e.baseURL
	if baseURL == "" {
		resolved, err := snipeItResolveURL(credential.InstanceURL)
		if err != nil {
			return nil, err
		}
		baseURL = resolved
	}
	action := strings.TrimPrefix(req.ActionID, "snipe_it.")
	path, ok := snipeItPaths[action]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	query := url.Values{}
	if action != "get_current_user" {
		for _, key := range []string{"limit", "offset", "search", "sort", "order"} {
			snipeItSetQuery(query, input, key, key)
		}
		for inputKey, upstream := range snipeItQueryFields[action] {
			if inputKey == "filter" {
				if value, exists := input["filter"]; exists && value != nil {
					raw, err := json.Marshal(value)
					if err != nil {
						return nil, contract.Errorf(contract.ErrInvalidInput, "filter is not JSON serializable")
					}
					query.Set("filter", string(raw))
				}
				continue
			}
			snipeItSetQuery(query, input, inputKey, upstream)
		}
	}

	target := strings.TrimRight(baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"Authorization": "Bearer " + apiKey},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	record, _ := payload.(map[string]any)
	if status < 200 || status >= 300 {
		message := snipeItErrorMessage(record)
		if message == "" {
			message = "Snipe-IT request failed with HTTP " + strconv.Itoa(status)
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), apiKey)
	}
	if parseErr != nil {
		return nil, providers.ProviderRedactError(parseErr, apiKey)
	}
	if record == nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Snipe-IT returned a non-object payload")
	}
	if record["status"] == "error" {
		message := snipeItErrorMessage(record)
		if message == "" {
			message = "Snipe-IT returned an error"
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadRequest, message), apiKey)
	}
	if action == "get_current_user" {
		return map[string]any{"user": record}, nil
	}
	rows, ok := record["rows"].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Snipe-IT returned an invalid %s list payload", snipeItListKeys[action])
	}
	total, ok := providers.ProviderInteger(record["total"])
	if !ok {
		total = len(rows)
	}
	return map[string]any{"total": total, snipeItListKeys[action]: rows}, nil
}

func snipeItResolveURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "instanceUrl is required")
	}
	if !strings.HasPrefix(trimmed, "http://") && !strings.HasPrefix(trimmed, "https://") {
		trimmed = "https://" + trimmed
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "instanceUrl must be a valid URL")
	}
	if parsed.User != nil {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "instanceUrl must not include URL credentials")
	}
	if parsed.Scheme != "https" && !providers.AllowPrivateNetwork() {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "instanceUrl must use https")
	}
	path := strings.TrimRight(parsed.Path, "/")
	path = strings.TrimSuffix(path, "/api/v1")
	parsed.Path = path
	parsed.RawQuery, parsed.Fragment = "", ""
	return strings.TrimRight(parsed.String(), "/") + "/api/v1", nil
}

func snipeItErrorMessage(record map[string]any) string {
	return snipeItFirstMessage(record["messages"])
}

func snipeItFirstMessage(value any) string {
	switch typed := value.(type) {
	case string:
		return strings.TrimSpace(typed)
	case []any:
		for _, item := range typed {
			if message := snipeItFirstMessage(item); message != "" {
				return message
			}
		}
	case map[string]any:
		for _, item := range typed {
			if message := snipeItFirstMessage(item); message != "" {
				return message
			}
		}
	}
	return ""
}

func snipeItSetQuery(query url.Values, input map[string]any, inputKey, upstream string) {
	switch typed := input[inputKey].(type) {
	case string:
		if strings.TrimSpace(typed) != "" {
			query.Set(upstream, typed)
		}
	case bool:
		query.Set(upstream, strconv.FormatBool(typed))
	case int, float64:
		query.Set(upstream, providers.ProviderStringValue(typed))
	}
}
