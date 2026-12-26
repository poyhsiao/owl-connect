package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const quickbaseAPIBaseURL = "https://api.quickbase.com/v1"

var quickbaseRealmPattern = regexp.MustCompile(`^[a-z0-9.-]+\.quickbase\.(com|eu)$`)

type quickbaseExecutor struct {
	client  *http.Client
	baseURL string
}

func NewQuickbaseExecutor() *quickbaseExecutor {
	return &quickbaseExecutor{client: http.DefaultClient, baseURL: quickbaseAPIBaseURL}
}

type quickbaseCredential struct {
	APIKey        string `json:"apiKey"`
	RealmHostname string `json:"realmHostname"`
}

func (e *quickbaseExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var credential quickbaseCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil || strings.TrimSpace(credential.APIKey) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Quickbase Connection credential needs an apiKey.")
	}
	realm := strings.ToLower(strings.TrimSpace(credential.RealmHostname))
	if !quickbaseRealmPattern.MatchString(realm) {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Quickbase Connection credential needs a valid realmHostname.")
	}
	apiKey := strings.TrimSpace(credential.APIKey)
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	var method, path string
	query := url.Values{}
	var body any
	switch req.ActionID {
	case "quickbase.get_app":
		appID, err := providers.ProviderInputString(input, "appId")
		if err != nil {
			return nil, err
		}
		path = "/apps/" + providers.JSEncode(appID)
	case "quickbase.list_app_tables":
		appID, err := providers.ProviderInputString(input, "appId")
		if err != nil {
			return nil, err
		}
		query.Set("appId", appID)
		path = "/tables"
	case "quickbase.get_table_fields":
		tableID, err := providers.ProviderInputString(input, "tableId")
		if err != nil {
			return nil, err
		}
		query.Set("tableId", tableID)
		if flag, ok, err := providers.ProviderOptionalBool(input, "includeFieldPerms"); err != nil {
			return nil, err
		} else if ok {
			query.Set("includeFieldPerms", strconv.FormatBool(flag))
		}
		path = "/fields"
	case "quickbase.query_records":
		tableID, err := providers.ProviderInputString(input, "tableId")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/records/query"
		body = providers.ProviderCompactMap(map[string]any{
			"from":    tableID,
			"select":  providers.ProviderNullableArray(input["select"]),
			"where":   providers.ProviderNullableString(input["where"]),
			"sortBy":  providers.ProviderNullableArray(input["sortBy"]),
			"groupBy": providers.ProviderNullableArray(input["groupBy"]),
			"options": providers.ProviderNullableObject(input["options"]),
		})
	case "quickbase.upsert_records":
		tableID, err := providers.ProviderInputString(input, "tableId")
		if err != nil {
			return nil, err
		}
		data, ok := input["data"].([]any)
		if !ok || len(data) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "data must be a non-empty array.")
		}
		if _, a := input["mergeFieldId"]; a {
			if _, b := input["mergeFieldName"]; b {
				return nil, contract.Errorf(contract.ErrInvalidInput, "mergeFieldId and mergeFieldName cannot both be provided.")
			}
		}
		mergeField := providers.ProviderNullableNumber(input["mergeFieldId"])
		if mergeField == nil {
			mergeField = providers.ProviderNullableString(input["mergeFieldName"])
		}
		method, path = http.MethodPost, "/records"
		body = providers.ProviderCompactMap(map[string]any{
			"to":             tableID,
			"data":           data,
			"fieldsToReturn": providers.ProviderNullableArray(input["fieldsToReturn"]),
			"mergeFieldId":   mergeField,
		})
	case "quickbase.delete_records":
		tableID, err := providers.ProviderInputString(input, "tableId")
		if err != nil {
			return nil, err
		}
		ids, err := providers.ProviderInputStrings(input, "recordIds")
		if err != nil {
			return nil, err
		}
		conditions := make([]string, 0, len(ids))
		for _, id := range ids {
			conditions = append(conditions, "{3.EX."+id+"}")
		}
		method, path = http.MethodDelete, "/records"
		body = map[string]any{"from": tableID, "where": strings.Join(conditions, "OR")}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if method == "" {
		method = http.MethodGet
	}
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method,
		URL:    target,
		Body:   body,
		Headers: map[string]string{
			"Authorization":     "QB-USER-TOKEN " + apiKey,
			"QB-Realm-Hostname": realm,
			"content-type":      "application/json",
		},
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, apiKey)
	}
	payload, _ := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(quickbaseStatusError(status, payload), apiKey)
	}
	switch req.ActionID {
	case "quickbase.get_app":
		object, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Quickbase returned an invalid app response.")
		}
		return map[string]any{"app": object}, nil
	case "quickbase.list_app_tables", "quickbase.get_table_fields":
		list, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Quickbase returned an invalid list response.")
		}
		if req.ActionID == "quickbase.list_app_tables" {
			return map[string]any{"tables": list}, nil
		}
		return map[string]any{"fields": list}, nil
	case "quickbase.delete_records":
		object, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Quickbase returned an invalid delete response.")
		}
		deleted, ok := providers.ProviderInteger(object["numberDeleted"])
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Quickbase delete response omitted numberDeleted.")
		}
		ids, _ := providers.ProviderInputStrings(input, "recordIds")
		return map[string]any{"deletedRecordIds": ids, "numberDeleted": deleted}, nil
	default:
		object, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Quickbase returned an invalid response object.")
		}
		if req.ActionID == "quickbase.query_records" {
			return map[string]any{
				"data":     providers.ProviderNullableArray(object["data"]),
				"fields":   providers.ProviderNullableArray(object["fields"]),
				"metadata": providers.ProviderNullableObject(object["metadata"]),
			}, nil
		}
		return map[string]any{
			"data":     providers.ProviderNullableArray(object["data"]),
			"metadata": providers.ProviderNullableObject(object["metadata"]),
		}, nil
	}
}

func quickbaseStatusError(status int, payload any) error {
	message := providers.ProviderErrorMessage(payload)
	if status == http.StatusTooManyRequests {
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden || status >= 500 {
		return providers.ProviderStatusError(http.StatusBadGateway, message)
	}
	if status >= 400 && status < 500 {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}
