package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

type espocrmCredential struct {
	APIKey  string `json:"apiKey"`
	BaseURL string `json:"baseUrl"`
}

type espocrmExecutor struct {
	client              *http.Client
	AllowPrivateNetwork bool
}

func NewEspocrmExecutor() *espocrmExecutor {
	return &espocrmExecutor{client: http.DefaultClient, AllowPrivateNetwork: providers.AllowPrivateNetwork()}
}

var espocrmActions = map[string]bool{
	"espocrm.get_app_user":  true,
	"espocrm.get_metadata":  true,
	"espocrm.list_records":  true,
	"espocrm.get_record":    true,
	"espocrm.create_record": true,
	"espocrm.update_record": true,
	"espocrm.delete_record": true,
}

func (e *espocrmExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !espocrmActions[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, err := providers.ParseAPIKeyCredential(req.Credentials, "EspoCRM")
	if err != nil {
		return nil, err
	}
	var credential espocrmCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The EspoCRM Connection credential must be JSON with apiKey and baseUrl.")
	}
	baseURL, err := e.normalizeBaseURL(credential.BaseURL)
	if err != nil {
		return nil, err
	}

	method := http.MethodGet
	query := url.Values{}
	var body any
	path := ""

	switch req.ActionID {
	case "espocrm.get_app_user":
		path = "/api/v1/App/user"
	case "espocrm.get_metadata":
		path = "/api/v1/metadata"
		if key := providers.ProviderOptionalString(req.Input, "key"); key != "" {
			query.Set("key", key)
		}
	case "espocrm.list_records":
		entity, err := providers.ProviderInputString(req.Input, "entityType")
		if err != nil {
			return nil, err
		}
		path = "/api/v1/" + providers.JSEncode(entity)
		for inputKey, queryKey := range map[string]string{
			"maxSize": "maxSize", "offset": "offset", "orderBy": "orderBy", "order": "order",
		} {
			if value := providers.ProviderStringValue(req.Input[inputKey]); value != "" {
				query.Set(queryKey, value)
			}
		}
		if where, ok := req.Input["where"]; ok && where != nil {
			encoded, err := json.Marshal(where)
			if err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "where must be JSON serializable.")
			}
			query.Set("where", string(encoded))
		}
	case "espocrm.get_record", "espocrm.update_record", "espocrm.delete_record":
		entity, err := providers.ProviderInputString(req.Input, "entityType")
		if err != nil {
			return nil, err
		}
		recordID, err := providers.ProviderInputString(req.Input, "recordId")
		if err != nil {
			return nil, err
		}
		path = "/api/v1/" + providers.JSEncode(entity) + "/" + providers.JSEncode(recordID)
		if req.ActionID == "espocrm.update_record" {
			body, err = espocrmRequiredObject(req.Input, "data")
			if err != nil {
				return nil, err
			}
			method = http.MethodPut
		} else if req.ActionID == "espocrm.delete_record" {
			method = http.MethodDelete
		}
	case "espocrm.create_record":
		entity, err := providers.ProviderInputString(req.Input, "entityType")
		if err != nil {
			return nil, err
		}
		body, err = espocrmRequiredObject(req.Input, "data")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/api/v1/"+providers.JSEncode(entity)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Body: body,
		Headers: map[string]string{"X-Api-Key": secret},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, espocrmErrorMessage(raw)), secret)
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "EspoCRM returned invalid JSON."), secret)
	}
	if req.ActionID == "espocrm.delete_record" {
		return map[string]any{"ok": true}, nil
	}
	if req.ActionID == "espocrm.get_metadata" {
		return map[string]any{"metadata": value}, nil
	}
	if req.ActionID == "espocrm.list_records" {
		object, _ := value.(map[string]any)
		if object == nil {
			return map[string]any{"records": []any{}, "total": nil}, nil
		}
		records, _ := object["records"].([]any)
		if records == nil {
			records = []any{}
		}
		return map[string]any{"records": records, "total": object["total"]}, nil
	}
	if req.ActionID == "espocrm.get_record" || req.ActionID == "espocrm.create_record" || req.ActionID == "espocrm.update_record" {
		return map[string]any{"record": value}, nil
	}
	return value, nil
}

func (e *espocrmExecutor) normalizeBaseURL(value string) (string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The EspoCRM Connection credential needs baseUrl.")
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The EspoCRM Connection baseUrl must be an absolute URL.")
	}
	if parsed.Scheme != "https" && !e.AllowPrivateNetwork {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The EspoCRM Connection baseUrl must use HTTPS.")
	}
	if parsed.Scheme != "https" && parsed.Scheme != "http" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The EspoCRM Connection baseUrl must use HTTP or HTTPS.")
	}
	if parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The EspoCRM Connection baseUrl must not contain credentials, a query, or a fragment.")
	}
	if !e.AllowPrivateNetwork {
		if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
			return "", contract.Errorf(contract.ErrCredentialInvalid, "The EspoCRM Connection baseUrl must not target a private address.")
		}
	}
	return parsed.Scheme + "://" + parsed.Host + strings.TrimRight(parsed.Path, "/"), nil
}

func espocrmRequiredObject(input map[string]any, field string) (map[string]any, error) {
	object, ok := input[field].(map[string]any)
	if !ok || len(object) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a non-empty JSON object.", field)
	}
	return object, nil
}

func espocrmErrorMessage(raw []byte) string {
	object, err := providers.ProviderJSONObject(raw, "")
	if err != nil {
		return ""
	}
	for _, key := range []string{"errorMessage", "message", "error"} {
		if message := providers.ProviderOptionalString(object, key); message != "" {
			return message
		}
	}
	return ""
}
