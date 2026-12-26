package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"sort"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const superSaasAPIBaseURL = "https://www.supersaas.com"

type superSaasExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSuperSaasExecutor() *superSaasExecutor {
	return &superSaasExecutor{client: http.DefaultClient, baseURL: superSaasAPIBaseURL}
}

type superSaasCredential struct {
	APIKey   string         `json:"apiKey"`
	Values   map[string]any `json:"values"`
	Metadata map[string]any `json:"metadata"`
	Account  string         `json:"accountName"`
}

type superSaasRoute struct {
	path      string
	outputKey string
	kind      string // "tuples", "fields", "bookings"
}

var superSaasRoutes = map[string]superSaasRoute{
	"super_saas.list_schedules":      {"/api/schedules.json", "schedules", "tuples"},
	"super_saas.list_super_forms":    {"/api/super_forms.json", "superForms", "tuples"},
	"super_saas.list_groups":         {"/api/groups.json", "groups", "tuples"},
	"super_saas.list_resources":      {"/api/resources.json", "resources", "tuples"},
	"super_saas.list_field_names":    {"/api/field_list.json", "fields", "fields"},
	"super_saas.list_recent_changes": {"/api/changes/%s.json", "bookings", "bookings"},
	"super_saas.list_appointments":   {"/api/range/%s.json", "bookings", "bookings"},
}

func (e *superSaasExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var credential superSaasCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The SuperSaaS Connection credential must be JSON with an apiKey.")
	}
	accountName := credential.Account
	if accountName == "" {
		accountName = providers.ProviderOptionalString(credential.Values, "accountName")
	}
	if accountName == "" {
		accountName = providers.ProviderOptionalString(credential.Metadata, "accountName")
	}
	accountName = strings.TrimSpace(accountName)
	if strings.TrimSpace(credential.APIKey) == "" || accountName == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The SuperSaaS Connection credential needs an apiKey and accountName.")
	}
	secret := strings.TrimSpace(credential.APIKey)
	route, ok := superSaasRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	path := route.path
	if strings.Contains(path, "%s") {
		scheduleID, err := providers.ProviderInputString(input, "schedule_id")
		if err != nil {
			return nil, err
		}
		path = strings.Replace(path, "%s", providers.JSEncode(scheduleID), 1)
	}
	query := url.Values{}
	query.Set("api_key", secret)
	query.Set("account", accountName)
	keys := make([]string, 0, len(input))
	for key := range input {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		value := input[key]
		if value == nil || key == "schedule_id" {
			continue
		}
		query.Set(key, providers.ProviderQueryString(value))
	}
	if route.path == "/api/resources.json" || route.path == "/api/field_list.json" {
		if value := input["schedule_id"]; value != nil {
			query.Set("schedule_id", providers.ProviderQueryString(value))
		}
	}
	raw, _, err := providers.ProviderRESTCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     e.baseURL + path + "?" + query.Encode(),
		Headers: map[string]string{"accept": "application/json"},
	}, "SuperSaaS", secret, false)
	if err != nil {
		return nil, err
	}
	value, err := providers.ProviderJSONValueExact(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	switch route.kind {
	case "tuples":
		items, ok := value.([]any)
		if !ok {
			return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "SuperSaaS returned a non-array tuple list."), secret)
		}
		tuples := make([][]any, 0, len(items))
		for _, item := range items {
			if row, ok := item.([]any); ok {
				tuples = append(tuples, row)
			} else {
				tuples = append(tuples, []any{item})
			}
		}
		return map[string]any{route.outputKey: tuples}, nil
	case "fields":
		object, ok := value.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "SuperSaaS returned a non-object response."), secret)
		}
		return map[string]any{"fields": object}, nil
	default:
		object, ok := value.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "SuperSaaS returned a non-object response."), secret)
		}
		return map[string]any{
			"bookings": superSaasObjectArray(object["bookings"]),
			"slots":    superSaasObjectArray(object["slots"]),
			"raw":      object,
		}, nil
	}
}

func superSaasObjectArray(value any) []any {
	items, ok := value.([]any)
	if !ok {
		return []any{}
	}
	return items
}
