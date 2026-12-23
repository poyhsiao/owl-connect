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

const baserowBaseURL = "https://api.baserow.io"

// baserowExecutor implements the Baserow database token actions.
type baserowExecutor struct {
	client  *http.Client
	baseURL string
}

func NewBaserowExecutor() *baserowExecutor {
	return &baserowExecutor{client: http.DefaultClient, baseURL: baserowBaseURL}
}

func (e *baserowExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Baserow", providers.APIKeyHeader("Authorization", "Token "))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "baserow.list_tables":
		payload, err := e.request(ctx, auth.HeaderValue, secret, http.MethodGet, "/api/database/tables/all-tables/", nil, nil, false)
		if err != nil {
			return nil, err
		}
		return map[string]any{"tables": baserowObjectArray(payload)}, nil
	case "baserow.list_table_fields":
		tableID, err := baserowTableID(req.Input)
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth.HeaderValue, secret, http.MethodGet,
			"/api/database/fields/table/"+strconv.Itoa(tableID)+"/", nil, nil, false)
		if err != nil {
			return nil, err
		}
		return map[string]any{"fields": baserowObjectArray(payload)}, nil
	case "baserow.list_table_rows":
		return e.listTableRows(ctx, req, auth, secret)
	case "baserow.get_table_row":
		tableID, rowID, err := baserowRowIDs(req.Input)
		if err != nil {
			return nil, err
		}
		query, err := baserowUserFieldNames(req.Input)
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth.HeaderValue, secret, http.MethodGet,
			baserowRowPath(tableID, rowID), query, nil, false)
		if err != nil {
			return nil, err
		}
		return map[string]any{"row": baserowObject(payload)}, nil
	case "baserow.create_table_row":
		tableID, err := baserowTableID(req.Input)
		if err != nil {
			return nil, err
		}
		query, err := baserowUserFieldNames(req.Input)
		if err != nil {
			return nil, err
		}
		row, err := baserowRowPayload(req.Input)
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth.HeaderValue, secret, http.MethodPost,
			"/api/database/rows/table/"+strconv.Itoa(tableID)+"/", query, row, false)
		if err != nil {
			return nil, err
		}
		return map[string]any{"row": baserowObject(payload)}, nil
	case "baserow.update_table_row":
		tableID, rowID, err := baserowRowIDs(req.Input)
		if err != nil {
			return nil, err
		}
		query, err := baserowUserFieldNames(req.Input)
		if err != nil {
			return nil, err
		}
		row, err := baserowRowPayload(req.Input)
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth.HeaderValue, secret, http.MethodPatch,
			baserowRowPath(tableID, rowID), query, row, false)
		if err != nil {
			return nil, err
		}
		return map[string]any{"row": baserowObject(payload)}, nil
	case "baserow.delete_table_row":
		tableID, rowID, err := baserowRowIDs(req.Input)
		if err != nil {
			return nil, err
		}
		if _, err := e.request(ctx, auth.HeaderValue, secret, http.MethodDelete,
			baserowRowPath(tableID, rowID), nil, nil, false); err != nil {
			return nil, err
		}
		return map[string]any{"deleted": true, "rowId": rowID}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *baserowExecutor) listTableRows(ctx context.Context, req contract.ExecuteRequest, auth providers.APIKeyAuth, secret string) (any, error) {
	tableID, err := baserowTableID(req.Input)
	if err != nil {
		return nil, err
	}
	query, err := baserowUserFieldNames(req.Input)
	if err != nil {
		return nil, err
	}
	if query == nil {
		query = url.Values{}
	}
	for _, name := range []string{"search", "orderBy", "filterType"} {
		if value := strings.TrimSpace(providers.ProviderOptionalString(req.Input, name)); value != "" {
			key := map[string]string{"search": "search", "orderBy": "order_by", "filterType": "filter_type"}[name]
			query.Set(key, value)
		}
	}
	if raw, ok := req.Input["filters"]; ok && raw != nil {
		filters, ok := raw.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "filters must be an object.")
		}
		encoded, err := json.Marshal(filters)
		if err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "filters is not JSON serializable.")
		}
		query.Set("filters", string(encoded))
	}
	if page, ok, err := providers.ProviderOptionalInt(req.Input, "page"); err != nil {
		return nil, err
	} else if ok {
		if page < 1 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "page must be at least 1.")
		}
		query.Set("page", strconv.Itoa(page))
	}
	if size, ok, err := providers.ProviderOptionalInt(req.Input, "size"); err != nil {
		return nil, err
	} else if ok {
		if size < 1 || size > 200 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "size must be between 1 and 200.")
		}
		query.Set("size", strconv.Itoa(size))
	}

	payload, err := e.request(ctx, auth.HeaderValue, secret, http.MethodGet,
		"/api/database/rows/table/"+strconv.Itoa(tableID)+"/", query, nil, false)
	if err != nil {
		return nil, err
	}
	record, _ := payload.(map[string]any)
	count := 0
	if value, ok := record["count"].(float64); ok {
		count = int(value)
	}
	var next, previous any
	if value, ok := record["next"].(string); ok {
		next = value
	}
	if value, ok := record["previous"].(string); ok {
		previous = value
	}

	return map[string]any{
		"count":    count,
		"next":     next,
		"previous": previous,
		"rows":     baserowObjectArray(record["results"]),
	}, nil
}

// QueryIdentity lists accessible tables and reports the first table as the
// account identity.
func (e *baserowExecutor) QueryIdentity(ctx context.Context, credential string) (string, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(credential, "Baserow", providers.APIKeyHeader("Authorization", "Token "))
	if err != nil {
		return "", err
	}
	payload, err := e.request(ctx, auth.HeaderValue, secret, http.MethodGet, "/api/database/tables/all-tables/", nil, nil, true)
	if err != nil {
		return "", err
	}
	tables := baserowObjectArray(payload)
	if len(tables) == 0 {
		return "", nil
	}
	if first, ok := tables[0].(map[string]any); ok {
		if id, ok := first["id"].(float64); ok && id > 0 {
			return "baserow:table:" + strconv.Itoa(int(id)), nil
		}
	}

	return "", nil
}

func (e *baserowExecutor) request(ctx context.Context, token, secret, method, path string, query url.Values, body any, validate bool) (any, error) {
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{"Authorization": token}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	payload := baserowPayload(raw, status)
	if invalid, ok := payload.(baserowInvalidJSON); ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Baserow returned invalid JSON: %s", invalid.text)
	}
	if status < 200 || status >= 300 {
		return nil, baserowStatusError(status, payload, validate)
	}

	return payload, nil
}

func baserowPayload(raw []byte, status int) any {
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return nil
	}
	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		if status >= 200 && status < 300 {
			return baserowInvalidJSON{text: text}
		}
		return text
	}

	return payload
}

type baserowInvalidJSON struct{ text string }

func baserowStatusError(status int, payload any, validate bool) error {
	message := baserowErrorMessage(payload)
	if message == "" {
		message = fmt.Sprintf("Baserow request failed with %d", status)
	}
	switch {
	case status == http.StatusTooManyRequests:
		return providers.ProviderStatusError(status, message)
	case validate && status >= 400 && status < 500:
		return contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
	case status == http.StatusUnauthorized:
		return providers.ProviderStatusError(status, message)
	case status == http.StatusBadRequest || status == http.StatusNotFound ||
		status == http.StatusRequestEntityTooLarge || status == http.StatusUnprocessableEntity:
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	default:
		return providers.ProviderStatusError(status, message)
	}
}

func baserowErrorMessage(payload any) string {
	if value, ok := payload.(baserowInvalidJSON); ok {
		return "Baserow returned invalid JSON: " + value.text
	}
	if text, ok := payload.(string); ok {
		return strings.TrimSpace(text)
	}
	record, _ := payload.(map[string]any)
	for _, key := range []string{"description", "detail", "error", "message"} {
		if message, ok := record[key].(string); ok && strings.TrimSpace(message) != "" {
			return message
		}
	}

	return ""
}

func baserowTableID(input map[string]any) (int, error) {
	tableID, ok, err := providers.ProviderOptionalInt(input, "tableId")
	if err != nil {
		return 0, err
	}
	if !ok || tableID <= 0 {
		return 0, contract.Errorf(contract.ErrInvalidInput, "tableId is required.")
	}

	return tableID, nil
}

func baserowRowIDs(input map[string]any) (int, int, error) {
	tableID, err := baserowTableID(input)
	if err != nil {
		return 0, 0, err
	}
	rowID, ok, err := providers.ProviderOptionalInt(input, "rowId")
	if err != nil {
		return 0, 0, err
	}
	if !ok || rowID <= 0 {
		return 0, 0, contract.Errorf(contract.ErrInvalidInput, "rowId is required.")
	}

	return tableID, rowID, nil
}

func baserowRowPath(tableID, rowID int) string {
	return "/api/database/rows/table/" + strconv.Itoa(tableID) + "/" + strconv.Itoa(rowID) + "/"
}

func baserowRowPayload(input map[string]any) (map[string]any, error) {
	row, ok := input["row"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "row is required.")
	}

	return row, nil
}

func baserowUserFieldNames(input map[string]any) (url.Values, error) {
	value, ok := input["userFieldNames"]
	if !ok || value == nil {
		return nil, nil
	}
	flag, ok := value.(bool)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "userFieldNames must be a boolean.")
	}
	query := url.Values{}
	query.Set("user_field_names", strconv.FormatBool(flag))

	return query, nil
}

func baserowObjectArray(value any) []any {
	items, ok := value.([]any)
	if !ok {
		return []any{}
	}
	objects := make([]any, 0, len(items))
	for _, item := range items {
		objects = append(objects, baserowObject(item))
	}

	return objects
}

func baserowObject(value any) map[string]any {
	object, ok := value.(map[string]any)
	if !ok {
		return map[string]any{}
	}

	return object
}

type baserowProxy struct {
	baseURL string
	forward *providers.HTTPProxyExecutor
}

func NewBaserowProxy() *baserowProxy {
	return &baserowProxy{
		baseURL: baserowBaseURL,
		forward: &providers.HTTPProxyExecutor{
			MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
			Authorize:        func(apiKey string) (string, string) { return "Authorization", "Token " + apiKey },
			Headers: func(string) map[string]string {
				return map[string]string{"accept": "application/json"}
			},
		},
	}
}

func (p *baserowProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "Baserow")
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": p.baseURL, "apiKey": apiKey})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Baserow Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	response, err := p.forward.Proxy(ctx, req)
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}

	return response, nil
}
