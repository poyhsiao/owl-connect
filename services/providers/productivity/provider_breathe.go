package productivity

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const breatheBaseURL = "https://api.breathehr.com/v1"

// breatheExecutor implements the Breathe HR read actions.
type breatheExecutor struct {
	client  *http.Client
	baseURL string
}

func NewBreatheExecutor() *breatheExecutor {
	return &breatheExecutor{client: http.DefaultClient, baseURL: breatheBaseURL}
}

func (e *breatheExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Breathe", providers.APIKeyHeader("X-API-KEY", ""))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "breathe.list_employees":
		query, err := breathePaginationQuery(req.Input)
		if err != nil {
			return nil, err
		}
		if filter := providers.ProviderOptionalString(req.Input, "filter"); filter != "" {
			query.Set("filter", filter)
		}
		if rotacloud, ok := req.Input["rotacloud"].(bool); ok {
			query.Set("rotacloud", strconv.FormatBool(rotacloud))
		}
		payload, err := e.request(ctx, auth, secret, "/employees", query, false)
		if err != nil {
			return nil, err
		}
		employees, err := breatheListPayload(payload, "employees")
		if err != nil {
			return nil, err
		}
		return map[string]any{"employees": employees, "raw": payload}, nil
	case "breathe.get_employee":
		employeeID, err := breathePositiveInt(req.Input, "employeeId")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, secret, "/employees/"+strconv.Itoa(employeeID), nil, false)
		if err != nil {
			return nil, err
		}
		employee, err := breatheSinglePayload(payload, "employee")
		if err != nil {
			return nil, err
		}
		return map[string]any{"employee": employee, "raw": payload}, nil
	case "breathe.list_departments":
		query, err := breathePaginationQuery(req.Input)
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, secret, "/departments", query, false)
		if err != nil {
			return nil, err
		}
		departments, err := breatheListPayload(payload, "departments")
		if err != nil {
			return nil, err
		}
		return map[string]any{"departments": departments, "raw": payload}, nil
	case "breathe.list_locations":
		payload, err := e.request(ctx, auth, secret, "/locations", nil, false)
		if err != nil {
			return nil, err
		}
		locations, err := breatheListPayload(payload, "locations")
		if err != nil {
			return nil, err
		}
		return map[string]any{"locations": locations, "raw": payload}, nil
	case "breathe.get_account":
		payload, err := e.request(ctx, auth, secret, "/account", nil, false)
		if err != nil {
			return nil, err
		}
		account, err := breatheSinglePayload(payload, "account")
		if err != nil {
			return nil, err
		}
		return map[string]any{"account": account, "raw": payload}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

// QueryIdentity reads the account to prove the API key.
func (e *breatheExecutor) QueryIdentity(ctx context.Context, credential string) (string, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(credential, "Breathe", providers.APIKeyHeader("X-API-KEY", ""))
	if err != nil {
		return "", err
	}
	payload, err := e.request(ctx, auth, secret, "/account", nil, true)
	if err != nil {
		return "", err
	}
	account, err := breatheSinglePayload(payload, "account")
	if err != nil {
		return "", err
	}
	for _, key := range []string{"id", "uuid", "domain", "name"} {
		if identity := breatheMetadataValue(account[key]); identity != "" {
			return identity, nil
		}
	}

	return "breathe", nil
}

func (e *breatheExecutor) request(
	ctx context.Context,
	auth providers.APIKeyAuth,
	secret, path string,
	query url.Values,
	validate bool,
) (map[string]any, error) {
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{"accept": "application/json"}
	if auth.HeaderName != "" {
		headers[auth.HeaderName] = auth.HeaderValue
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	var payload any
	if len(strings.TrimSpace(string(raw))) > 0 {
		if err := json.Unmarshal(raw, &payload); err != nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Breathe returned invalid JSON.")
		}
	}
	if status < 200 || status >= 300 {
		return nil, breatheStatusError(status, payload, secret, validate)
	}
	payloadRecord, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Breathe returned an invalid payload.")
	}

	return payloadRecord, nil
}

func breatheStatusError(status int, payload any, secret string, validate bool) error {
	message := providers.ProviderRedactKey(breatheErrorMessage(payload), secret)
	if message == "" {
		message = fmt.Sprintf("Breathe request failed with status %d", status)
	}
	if status == http.StatusTooManyRequests {
		return providers.ProviderStatusError(status, message)
	}
	if validate && status >= 400 && status < 500 {
		return contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
	}

	return providers.ProviderStatusError(status, message)
}

func breatheErrorMessage(payload any) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"error", "message", "detail"} {
		if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text)
		}
	}
	if errors, ok := record["errors"].([]any); ok {
		for _, item := range errors {
			if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
		}
	}

	return ""
}

func breatheListPayload(payload map[string]any, preferredKey string) ([]any, error) {
	if direct, ok := payload[preferredKey].([]any); ok {
		return breatheRecordList(direct)
	}
	if data, ok := payload["data"].([]any); ok {
		return breatheRecordList(data)
	}
	if len(payload) == 1 {
		for _, only := range payload {
			if items, ok := only.([]any); ok {
				return breatheRecordList(items)
			}
		}
	}

	return nil, contract.Errorf(contract.ErrProviderRequest, "Breathe returned an invalid %s payload.", preferredKey)
}

func breatheSinglePayload(payload map[string]any, preferredKey string) (map[string]any, error) {
	if direct, ok := payload[preferredKey].(map[string]any); ok {
		return direct, nil
	}
	if data, ok := payload["data"].(map[string]any); ok {
		return data, nil
	}
	if len(payload) > 0 {
		return payload, nil
	}

	return nil, contract.Errorf(contract.ErrProviderRequest, "Breathe returned an invalid %s payload.", preferredKey)
}

func breatheRecordList(items []any) ([]any, error) {
	records := make([]any, 0, len(items))
	for _, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Breathe returned a non-object list item.")
		}
		records = append(records, record)
	}

	return records, nil
}

func breathePaginationQuery(input map[string]any) (url.Values, error) {
	query := url.Values{}
	for inputKey, queryKey := range map[string]string{"page": "page", "perPage": "per_page"} {
		value, ok, err := providers.ProviderOptionalInt(input, inputKey)
		if err != nil {
			return nil, err
		}
		if ok {
			query.Set(queryKey, strconv.Itoa(value))
		}
	}

	return query, nil
}

func breathePositiveInt(input map[string]any, name string) (int, error) {
	value, ok, err := providers.ProviderOptionalInt(input, name)
	if err != nil {
		return 0, err
	}
	if !ok || value <= 0 {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", name)
	}

	return value, nil
}

func breatheMetadataValue(value any) string {
	switch typed := value.(type) {
	case string:
		return strings.TrimSpace(typed)
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(typed)
	default:
		return ""
	}
}

type breatheProxy struct {
	forward *providers.HTTPProxyExecutor
}

func NewBreatheProxy() *breatheProxy {
	return &breatheProxy{forward: &providers.HTTPProxyExecutor{
		MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
		Authorize: func(apiKey string) (string, string) {
			return "X-API-KEY", apiKey
		},
		Headers: func(string) map[string]string {
			return map[string]string{"accept": "application/json"}
		},
	}}
}

func (p *breatheProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "Breathe")
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": breatheBaseURL, "apiKey": apiKey})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Breathe Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)
	response, err := p.forward.Proxy(ctx, req)
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}

	return response, nil
}
