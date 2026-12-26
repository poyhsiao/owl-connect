package finance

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

const elorusAPIBaseURL = "https://api.elorus.com"

var elorusQueryFields = map[string][]string{
	"contacts": {
		"ordering", "search", "search_fields", "letter", "ctype", "profession", "company", "active",
		"custom_id", "created_after", "created_before", "modified_after", "modified_before",
		"modified_period", "created_period", "page", "page_size",
	},
	"products": {
		"search", "search_fields", "sales", "purchases", "active", "custom_id", "ordering",
		"created_after", "created_before", "modified_after", "modified_before",
		"modified_period", "created_period", "page", "page_size",
	},
	"invoices": {
		"ordering", "search", "search_fields", "period_from", "period_to", "period", "status",
		"draft", "pending_approval", "fpaid", "is_void", "overdue", "client", "currency_code",
		"documenttype", "sequence", "custom_id", "created_after", "created_before",
		"modified_after", "modified_before", "modified_period", "created_period", "page", "page_size",
	},
}

type elorusCredential struct {
	APIKey         string `json:"apiKey"`
	OrganizationID string `json:"organizationId"`
}

type elorusExecutor struct {
	client  *http.Client
	baseURL string
}

func NewElorusExecutor() *elorusExecutor {
	return &elorusExecutor{client: http.DefaultClient, baseURL: elorusAPIBaseURL}
}

func (e *elorusExecutor) resolveCredential(credentials string) (elorusCredential, error) {
	var credential elorusCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return elorusCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Elorus Connection credential must be JSON with an apiKey and organizationId.")
	}
	credential.APIKey = strings.TrimSpace(credential.APIKey)
	credential.OrganizationID = strings.TrimSpace(credential.OrganizationID)
	if credential.APIKey == "" || credential.OrganizationID == "" {
		return elorusCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Elorus Connection credential needs an apiKey and organizationId.")
	}

	return credential, nil
}

func (e *elorusExecutor) redact(err error, credential elorusCredential) error {
	return providers.ProviderRedactError(providers.ProviderRedactError(err, credential.APIKey), credential.OrganizationID)
}

func (e *elorusExecutor) request(ctx context.Context, credential elorusCredential, method, path string, query url.Values, body any) (any, error) {
	endpoint := e.baseURL + path
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}
	headers := map[string]string{
		"authorization":         "Token " + credential.APIKey,
		"x-elorus-organization": credential.OrganizationID,
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: endpoint, Body: body, Headers: headers,
	})
	if err != nil {
		return nil, e.redact(err, credential)
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderJSONErrorMessage(raw, "detail", "message")
		if message == "" {
			message = elorusFieldErrorMessage(raw)
		}
		if message == "" {
			message = strings.TrimSpace(string(raw))
		}
		return nil, e.redact(providers.ProviderStatusError(status, message), credential)
	}

	return providers.ProviderJSONValue(raw)
}

func elorusFieldErrorMessage(raw []byte) string {
	var record map[string]any
	if err := json.Unmarshal(raw, &record); err != nil {
		return ""
	}
	if errors, ok := record["non_field_errors"].([]any); ok {
		for _, item := range errors {
			if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
				return text
			}
		}
	}
	keys := make([]string, 0, len(record))
	for key := range record {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
			return key + ": " + text
		}
		if items, ok := record[key].([]any); ok {
			for _, item := range items {
				if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
					return key + ": " + text
				}
			}
		}
	}

	return ""
}

func elorusListQuery(input map[string]any, resource string) (url.Values, error) {
	query := url.Values{}
	for _, field := range elorusQueryFields[resource] {
		value := input[field]
		if value == nil {
			continue
		}
		switch value.(type) {
		case string, float64, int, bool:
			query.Set(field, providers.ProviderStringValue(value))
		default:
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a string, number, or boolean.", field)
		}
	}

	return query, nil
}

func (e *elorusExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	credential, err := e.resolveCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	parts := strings.Split(strings.TrimPrefix(req.ActionID, "elorus."), "_")
	if len(parts) != 2 {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Unknown Elorus action %q.", req.ActionID)
	}
	verb, target := parts[0], parts[1]
	singular, resource := target, target+"s"
	if strings.HasSuffix(target, "s") {
		singular, resource = strings.TrimSuffix(target, "s"), target
	}
	if verb != "list" && verb != "get" && verb != "create" && verb != "update" {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Unknown Elorus action %q.", req.ActionID)
	}
	if _, ok := elorusQueryFields[resource]; !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Unknown Elorus action %q.", req.ActionID)
	}

	path := "/v1.2/" + resource + "/"
	method := http.MethodGet
	var query url.Values
	var body any
	switch verb {
	case "list":
		query, err = elorusListQuery(req.Input, resource)
		if err != nil {
			return nil, err
		}
	case "get":
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		path += providers.JSEncode(id) + "/"
	case "create", "update":
		data, ok, err := providers.ProviderObject(req.Input, "data")
		if err != nil || !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "data must be an object.")
		}
		body = data
		if verb == "create" {
			method = http.MethodPost
		} else {
			id, err := providers.ProviderInputString(req.Input, "id")
			if err != nil {
				return nil, err
			}
			path += providers.JSEncode(id) + "/"
			method = http.MethodPut
		}
	}

	payload, err := e.request(ctx, credential, method, path, query, body)
	if err != nil {
		return nil, err
	}
	if verb == "list" {
		return payload, nil
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Elorus response is not a JSON object.")
	}

	return map[string]any{singular: record}, nil
}

type elorusProxy struct {
	forward *providers.HTTPProxyExecutor
	baseURL string
}

func NewElorusProxy() *elorusProxy {
	return &elorusProxy{
		forward: &providers.HTTPProxyExecutor{MaxResponseBytes: contract.DefaultProxyMaxResponseBytes},
		baseURL: elorusAPIBaseURL,
	}
}

func (p *elorusProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	var credential elorusCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Elorus Connection credential must be JSON with an apiKey and organizationId.")
	}
	credential.APIKey = strings.TrimSpace(credential.APIKey)
	credential.OrganizationID = strings.TrimSpace(credential.OrganizationID)
	if credential.APIKey == "" || credential.OrganizationID == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Elorus Connection credential needs an apiKey and organizationId.")
	}
	forward := *p.forward
	forward.Authorize = nil
	forward.Headers = func(string) map[string]string {
		return map[string]string{
			"authorization":         "Token " + credential.APIKey,
			"x-elorus-organization": credential.OrganizationID,
		}
	}
	raw, _ := json.Marshal(map[string]string{"baseUrl": p.baseURL, "apiKey": credential.APIKey})
	req.Credentials = string(raw)
	response, err := forward.Proxy(ctx, req)
	if err != nil {
		return nil, providers.ProviderRedactError(providers.ProviderRedactError(err, credential.APIKey), credential.OrganizationID)
	}
	body := providers.ProviderRedactKey(string(response.Body), credential.APIKey)
	response.Body = []byte(providers.ProviderRedactKey(body, credential.OrganizationID))

	return response, nil
}
