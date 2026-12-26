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

type erpnextCredential struct {
	APIKey    string `json:"apiKey"`
	APISecret string `json:"apiSecret"`
	BaseURL   string `json:"baseUrl"`
}

type erpnextExecutor struct {
	client              *http.Client
	AllowPrivateNetwork bool
}

func NewErpnextExecutor() *erpnextExecutor {
	return &erpnextExecutor{client: http.DefaultClient, AllowPrivateNetwork: providers.AllowPrivateNetwork()}
}

var erpnextActions = map[string]bool{
	"erpnext.get_logged_user":    true,
	"erpnext.list_documents":     true,
	"erpnext.get_document":       true,
	"erpnext.create_document":    true,
	"erpnext.update_document":    true,
	"erpnext.delete_document":    true,
	"erpnext.get_document_count": true,
	"erpnext.get_document_value": true,
	"erpnext.set_document_value": true,
}

func (e *erpnextExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !erpnextActions[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	_, err := providers.ParseAPIKeyCredential(req.Credentials, "ERPNext")
	if err != nil {
		return nil, err
	}
	var credential erpnextCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The ERPNext Connection credential must be JSON with apiKey, apiSecret and baseUrl.")
	}
	credential.APIKey = strings.TrimSpace(credential.APIKey)
	credential.APISecret = strings.TrimSpace(credential.APISecret)
	if credential.APISecret == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The ERPNext Connection credential needs apiSecret.")
	}
	baseURL, err := e.normalizeBaseURL(credential.BaseURL)
	if err != nil {
		return nil, err
	}

	method := http.MethodGet
	query := url.Values{}
	var body any
	path := ""

	doctype := providers.ProviderOptionalString(req.Input, "doctype")
	switch req.ActionID {
	case "erpnext.get_logged_user":
		path = "/api/method/frappe.auth.get_logged_user"
	case "erpnext.list_documents":
		if doctype == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "doctype must be a non-empty string.")
		}
		path = "/api/resource/" + providers.JSEncode(doctype)
		for inputKey, queryKey := range map[string]string{
			"order_by": "order_by", "start": "limit_start", "page_length": "limit_page_length",
		} {
			if value := providers.ProviderStringValue(req.Input[inputKey]); value != "" {
				query.Set(queryKey, value)
			}
		}
		for inputKey, queryKey := range map[string]string{"fields": "fields", "filters": "filters"} {
			if value, ok := req.Input[inputKey].(string); ok && value != "" {
				query.Set(queryKey, value)
			} else if value, ok := req.Input[inputKey]; ok && value != nil {
				encoded, err := json.Marshal(value)
				if err != nil {
					return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be JSON serializable.", inputKey)
				}
				query.Set(queryKey, string(encoded))
			}
		}
	case "erpnext.get_document", "erpnext.update_document", "erpnext.delete_document":
		if doctype == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "doctype must be a non-empty string.")
		}
		name, err := providers.ProviderInputString(req.Input, "name")
		if err != nil {
			return nil, err
		}
		path = "/api/resource/" + providers.JSEncode(doctype) + "/" + providers.JSEncode(name)
		if req.ActionID == "erpnext.update_document" {
			body, err = erpnextRequiredObject(req.Input, "fields")
			if err != nil {
				return nil, err
			}
			method = http.MethodPut
		} else if req.ActionID == "erpnext.delete_document" {
			method = http.MethodDelete
		}
	case "erpnext.create_document":
		if doctype == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "doctype must be a non-empty string.")
		}
		body, err = erpnextRequiredObject(req.Input, "data")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/api/resource/"+providers.JSEncode(doctype)
	case "erpnext.get_document_count":
		if doctype == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "doctype must be a non-empty string.")
		}
		path = "/api/method/frappe.client.get_count"
		query.Set("doctype", doctype)
		if filters := erpnextJSONQuery(req.Input, "filters"); filters != "" {
			query.Set("filters", filters)
		}
	case "erpnext.get_document_value":
		if doctype == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "doctype must be a non-empty string.")
		}
		fieldname, ok := req.Input["fieldname"]
		if !ok || fieldname == nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "fieldname is required.")
		}
		name := providers.ProviderOptionalString(req.Input, "name")
		filters, _ := req.Input["filters"]
		if (name == "" && filters == nil) || (name != "" && filters != nil) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Exactly one of name or filters is required.")
		}
		path = "/api/method/frappe.client.get_value"
		query.Set("doctype", doctype)
		if name != "" {
			query.Set("name", name)
		}
		if filters != nil {
			encoded, err := json.Marshal(filters)
			if err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "filters must be JSON serializable.")
			}
			query.Set("filters", string(encoded))
		}
		encoded, err := json.Marshal(fieldname)
		if err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "fieldname must be JSON serializable.")
		}
		query.Set("fieldname", string(encoded))
	case "erpnext.set_document_value":
		if doctype == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "doctype must be a non-empty string.")
		}
		name, err := providers.ProviderInputString(req.Input, "name")
		if err != nil {
			return nil, err
		}
		fieldname, err := providers.ProviderInputString(req.Input, "fieldname")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/api/method/frappe.client.set_value"
		body = map[string]any{"doctype": doctype, "name": name, "fieldname": fieldname, "value": req.Input["value"]}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{
		"Authorization": "token " + credential.APIKey + ":" + credential.APISecret,
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Body: body, Headers: headers,
	})
	if err != nil {
		return nil, erpnextRedact(erpnextRedact(err, credential.APISecret), credential.APIKey)
	}
	if status < 200 || status >= 300 {
		upstreamErr := providers.ProviderStatusError(status, erpnextErrorMessage(raw))
		return nil, erpnextRedact(erpnextRedact(upstreamErr, credential.APISecret), credential.APIKey)
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, erpnextRedact(contract.Errorf(contract.ErrProviderRequest, "ERPNext returned invalid JSON."), credential.APISecret)
	}
	object, _ := value.(map[string]any)
	switch req.ActionID {
	case "erpnext.get_logged_user":
		return map[string]any{"user": object["message"]}, nil
	case "erpnext.list_documents":
		return map[string]any{"documents": erpnextDataValue(object)}, nil
	case "erpnext.get_document", "erpnext.create_document", "erpnext.update_document":
		return map[string]any{"document": erpnextDataValue(object)}, nil
	case "erpnext.delete_document":
		return map[string]any{"ok": true}, nil
	case "erpnext.get_document_count":
		return map[string]any{"count": object["message"]}, nil
	case "erpnext.get_document_value":
		return map[string]any{"value": object["message"]}, nil
	case "erpnext.set_document_value":
		return map[string]any{"document": object["message"]}, nil
	default:
		return value, nil
	}
}

func (e *erpnextExecutor) normalizeBaseURL(value string) (string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The ERPNext Connection credential needs baseUrl.")
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The ERPNext Connection baseUrl must be an absolute URL.")
	}
	if parsed.Scheme != "https" && !e.AllowPrivateNetwork {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The ERPNext Connection baseUrl must use HTTPS.")
	}
	if parsed.Scheme != "https" && parsed.Scheme != "http" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The ERPNext Connection baseUrl must use HTTP or HTTPS.")
	}
	if parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The ERPNext Connection baseUrl must not contain credentials, a query, or a fragment.")
	}
	if !e.AllowPrivateNetwork {
		if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
			return "", contract.Errorf(contract.ErrCredentialInvalid, "The ERPNext Connection baseUrl must not target a private address.")
		}
	}
	return parsed.Scheme + "://" + parsed.Host + strings.TrimRight(parsed.Path, "/"), nil
}

func erpnextRequiredObject(input map[string]any, field string) (map[string]any, error) {
	object, ok := input[field].(map[string]any)
	if !ok || len(object) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a non-empty JSON object.", field)
	}
	return object, nil
}

func erpnextJSONQuery(input map[string]any, field string) string {
	value, present := input[field]
	if !present || value == nil {
		return ""
	}
	if text, ok := value.(string); ok {
		return text
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return ""
	}
	return string(encoded)
}

func erpnextDataValue(object map[string]any) any {
	if object == nil {
		return nil
	}
	if value, ok := object["data"]; ok {
		return value
	}
	return object
}

func erpnextErrorMessage(raw []byte) string {
	object, err := providers.ProviderJSONObject(raw, "")
	if err != nil {
		return ""
	}
	if message := providers.ProviderOptionalString(object, "message"); message != "" {
		return message
	}
	if message := providers.ProviderOptionalString(object, "error"); message != "" {
		return message
	}
	return ""
}

func erpnextRedact(err error, secret string) error {
	if err == nil || secret == "" {
		return err
	}
	return providers.ProviderRedactError(err, secret)
}
