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

const aitableBaseURL = "https://aitable.ai/fusion/v1"

type aitableExecutor struct {
	client  *http.Client
	baseURL string
}

func NewAitableExecutor() *aitableExecutor {
	return &aitableExecutor{client: http.DefaultClient, baseURL: aitableBaseURL}
}

func (e *aitableExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "AITable", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	path := ""
	query := url.Values{}
	method := http.MethodGet
	var body map[string]any
	listKey := ""
	switch req.ActionID {
	case "aitable_ai.list_spaces":
		path, listKey = "/spaces", "spaces"
	case "aitable_ai.list_nodes":
		spaceID, err := providers.ProviderInputString(req.Input, "spaceId")
		if err != nil {
			return nil, err
		}
		path, listKey = "/spaces/"+url.PathEscape(spaceID)+"/nodes", "nodes"
	case "aitable_ai.list_fields":
		datasheetID, err := providers.ProviderInputString(req.Input, "datasheetId")
		if err != nil {
			return nil, err
		}
		path, listKey = "/datasheets/"+url.PathEscape(datasheetID)+"/fields", "fields"
	case "aitable_ai.list_views":
		datasheetID, err := providers.ProviderInputString(req.Input, "datasheetId")
		if err != nil {
			return nil, err
		}
		path, listKey = "/datasheets/"+url.PathEscape(datasheetID)+"/views", "views"
	case "aitable_ai.list_records":
		datasheetID, err := providers.ProviderInputString(req.Input, "datasheetId")
		if err != nil {
			return nil, err
		}
		path = "/datasheets/" + url.PathEscape(datasheetID) + "/records"
		if err := aitableRecordQuery(query, req.Input); err != nil {
			return nil, err
		}
	case "aitable_ai.create_records":
		datasheetID, err := providers.ProviderInputString(req.Input, "datasheetId")
		if err != nil {
			return nil, err
		}
		records, err := aitableRecords(req.Input, true)
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/datasheets/"+url.PathEscape(datasheetID)+"/records"
		body = map[string]any{"records": records}
		if fieldKey, ok := req.Input["fieldKey"]; ok {
			body["fieldKey"] = fieldKey
		}
	case "aitable_ai.update_records":
		datasheetID, err := providers.ProviderInputString(req.Input, "datasheetId")
		if err != nil {
			return nil, err
		}
		records, err := aitableRecords(req.Input, false)
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPatch, "/datasheets/"+url.PathEscape(datasheetID)+"/records"
		body = map[string]any{"records": records}
		if fieldKey, ok := req.Input["fieldKey"]; ok {
			body["fieldKey"] = fieldKey
		}
	case "aitable_ai.delete_records":
		datasheetID, err := providers.ProviderInputString(req.Input, "datasheetId")
		if err != nil {
			return nil, err
		}
		ids, err := aitableRecordIDs(req.Input)
		if err != nil {
			return nil, err
		}
		method, path = http.MethodDelete, "/datasheets/"+url.PathEscape(datasheetID)+"/records"
		query.Set("recordIds", strings.Join(ids, ","))
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	envelope, err := e.request(ctx, auth, secret, method, path, query, body, false)
	if err != nil {
		return nil, err
	}
	if req.ActionID == "aitable_ai.delete_records" {
		deleted, _ := envelope["data"].(bool)
		return map[string]any{"deleted": deleted}, nil
	}
	data, err := aitableData(envelope)
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "aitable_ai.list_spaces", "aitable_ai.list_nodes", "aitable_ai.list_fields", "aitable_ai.list_views":
		items, ok := data[listKey].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "AITable %s response is incomplete", listKey)
		}
		return map[string]any{listKey: items}, nil
	case "aitable_ai.list_records":
		pageNum, pageNumOK := aitableInteger(data["pageNum"])
		pageSize, pageSizeOK := aitableInteger(data["pageSize"])
		total, totalOK := aitableInteger(data["total"])
		records, recordsOK := data["records"].([]any)
		if !pageNumOK || !pageSizeOK || !totalOK || !recordsOK {
			return nil, contract.Errorf(contract.ErrProviderRequest, "AITable records response is incomplete")
		}
		return map[string]any{"pageNum": pageNum, "pageSize": pageSize, "total": total, "records": records}, nil
	default:
		records, ok := data["records"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "AITable record write response is incomplete")
		}
		return map[string]any{"records": records}, nil
	}
}

// QueryIdentity lists spaces to prove the API token works.
func (e *aitableExecutor) QueryIdentity(ctx context.Context, credential string) (string, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(credential, "AITable", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return "", err
	}
	envelope, err := e.request(ctx, auth, secret, http.MethodGet, "/spaces", nil, nil, true)
	if err != nil {
		return "", err
	}
	if _, err := aitableData(envelope); err != nil {
		return "", err
	}

	return "", nil
}

func (e *aitableExecutor) request(ctx context.Context, auth providers.APIKeyAuth, secret, method, path string, query url.Values, body map[string]any, validate bool) (map[string]any, error) {
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	var bodyValue any
	if body != nil {
		bodyValue = body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    bodyValue,
		Headers: map[string]string{"accept": "application/json", "content-type": "application/json", auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	var payload any
	if len(strings.TrimSpace(string(raw))) > 0 {
		if err := json.Unmarshal(raw, &payload); err != nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "AITable returned invalid JSON")
		}
	}
	envelope, ok := payload.(map[string]any)
	if !ok {
		if status < 200 || status >= 300 {
			return nil, providers.ProviderStatusError(status, "AITable request failed with status "+strconv.Itoa(status))
		}
		return nil, contract.Errorf(contract.ErrProviderRequest, "AITable response must be a JSON object")
	}

	success, hasSuccess := envelope["success"].(bool)
	if status < 200 || status >= 300 || (hasSuccess && !success) {
		message, _ := envelope["message"].(string)
		if message == "" {
			message = "AITable request failed with status " + strconv.Itoa(status)
		}
		message = providers.ProviderRedactKey(message, secret)
		code, _ := aitableInteger(envelope["code"])
		if status == http.StatusTooManyRequests || code == http.StatusTooManyRequests {
			return nil, providers.ProviderStatusError(http.StatusTooManyRequests, message)
		}
		if validate && status == http.StatusUnauthorized && code == http.StatusUnauthorized {
			return nil, contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
		}
		return nil, providers.ProviderStatusError(status, message)
	}

	return envelope, nil
}

func aitableData(envelope map[string]any) (map[string]any, error) {
	data, ok := envelope["data"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "AITable response data is incomplete")
	}

	return data, nil
}

func aitableInteger(value any) (int, bool) {
	number, ok := value.(float64)
	if !ok || number != float64(int(number)) {
		return 0, false
	}

	return int(number), true
}

func aitableRecordQuery(query url.Values, input map[string]any) error {
	for _, field := range []string{"pageSize", "pageNum", "maxRecords"} {
		value, ok, err := providers.ProviderOptionalInt(input, field)
		if err != nil {
			return err
		}
		if !ok {
			continue
		}
		switch field {
		case "pageSize":
			if value < 1 || value > 1000 {
				return contract.Errorf(contract.ErrInvalidInput, "pageSize must be between 1 and 1000.")
			}
		default:
			if value <= 0 {
				return contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", field)
			}
		}
		query.Set(field, strconv.Itoa(value))
	}
	for _, field := range []string{"viewId", "filterByFormula", "fieldKey", "cellFormat"} {
		if value := strings.TrimSpace(providers.ProviderOptionalString(input, field)); value != "" {
			query.Set(field, value)
		}
	}

	return nil
}

func aitableRecords(input map[string]any, creating bool) ([]any, error) {
	records, ok := input["records"].([]any)
	if !ok || len(records) == 0 || len(records) > 10 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "records must contain between 1 and 10 items.")
	}
	for _, item := range records {
		record, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "records must contain objects.")
		}
		if !creating {
			if _, err := providers.ProviderInputString(record, "recordId"); err != nil {
				return nil, err
			}
		}
	}

	return records, nil
}

func aitableRecordIDs(input map[string]any) ([]string, error) {
	items, ok := input["recordIds"].([]any)
	if !ok || len(items) == 0 || len(items) > 10 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "recordIds must contain between 1 and 10 items.")
	}
	ids := make([]string, 0, len(items))
	for _, item := range items {
		text, ok := item.(string)
		if !ok || strings.TrimSpace(text) == "" || strings.Contains(text, ",") {
			return nil, contract.Errorf(contract.ErrInvalidInput, "recordIds must be non-empty strings without commas.")
		}
		ids = append(ids, text)
	}

	return ids, nil
}
