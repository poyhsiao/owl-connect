package finance

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const cin7CoreAPIBaseURL = "https://inventory.dearsystems.com/ExternalApi/v2/"
const cin7CoreValidationPath = "/me"

type cin7CoreCredential struct {
	AccountID string `json:"accountId"`
}

// cin7CoreExecutor implements the Cin7 Core account, customer and product reads.
type cin7CoreExecutor struct {
	client  *http.Client
	baseURL string
}

func NewCin7CoreExecutor() *cin7CoreExecutor {
	return &cin7CoreExecutor{client: http.DefaultClient, baseURL: cin7CoreAPIBaseURL}
}

func (e *cin7CoreExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "cin7_core.get_current_account", "cin7_core.list_customers", "cin7_core.get_customer", "cin7_core.list_products", "cin7_core.get_product":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Cin7 Core", providers.APIKeyHeader("api-auth-applicationkey", ""))
	if err != nil {
		return nil, err
	}
	accountID, err := cin7CoreAccountID(req.Credentials)
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "cin7_core.get_current_account":
		payload, err := e.request(ctx, auth, secret, accountID, cin7CoreValidationPath, nil)
		if err != nil {
			return nil, err
		}
		account, err := cin7CoreObject(payload, "Cin7 Core account response")
		if err != nil {
			return nil, err
		}
		return map[string]any{"account": account}, nil
	case "cin7_core.list_customers":
		query := cin7CoreQuery(req.Input, [][2]string{
			{"page", "Page"}, {"limit", "Limit"}, {"id", "ID"}, {"name", "Name"}, {"contactFilter", "ContactFilter"},
			{"modifiedSince", "ModifiedSince"}, {"includeDeprecated", "IncludeDeprecated"}, {"includeProductPrices", "IncludeProductPrices"},
		})
		payload, err := e.request(ctx, auth, secret, accountID, "/customer", query)
		if err != nil {
			return nil, err
		}
		normalized, err := cin7CorePaged(payload, "CustomerList", "Cin7 Core customers")
		if err != nil {
			return nil, err
		}
		return map[string]any{"customers": normalized.records, "total": normalized.total, "page": normalized.page, "raw": normalized.raw}, nil
	case "cin7_core.get_customer":
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, secret, accountID, "/customer", url.Values{"ID": {id}})
		if err != nil {
			return nil, err
		}
		normalized, err := cin7CorePaged(payload, "CustomerList", "Cin7 Core customers")
		if err != nil {
			return nil, err
		}
		if len(normalized.records) == 0 {
			return nil, providers.ProviderStatusError(http.StatusNotFound, "Cin7 Core customer not found.")
		}
		return map[string]any{"customer": normalized.records[0], "raw": normalized.raw}, nil
	case "cin7_core.list_products":
		query := cin7CoreQuery(req.Input, [][2]string{
			{"id", "ID"}, {"page", "Page"}, {"limit", "Limit"}, {"name", "Name"}, {"sku", "Sku"}, {"modifiedSince", "ModifiedSince"},
			{"includeDeprecated", "IncludeDeprecated"}, {"includeBOM", "IncludeBOM"}, {"includeSuppliers", "IncludeSuppliers"},
			{"includeMovements", "IncludeMovements"}, {"includeAttachments", "IncludeAttachments"},
			{"includeReorderLevels", "IncludeReorderLevels"}, {"includeCustomPrices", "IncludeCustomPrices"},
		})
		payload, err := e.request(ctx, auth, secret, accountID, "/product", query)
		if err != nil {
			return nil, err
		}
		normalized, err := cin7CorePaged(payload, "Products", "Cin7 Core products")
		if err != nil {
			return nil, err
		}
		return map[string]any{"products": normalized.records, "total": normalized.total, "page": normalized.page, "raw": normalized.raw}, nil
	case "cin7_core.get_product":
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, secret, accountID, "/product", url.Values{"ID": {id}})
		if err != nil {
			return nil, err
		}
		normalized, err := cin7CorePaged(payload, "Products", "Cin7 Core products")
		if err != nil {
			return nil, err
		}
		if len(normalized.records) == 0 {
			return nil, providers.ProviderStatusError(http.StatusNotFound, "Cin7 Core product not found.")
		}
		return map[string]any{"product": normalized.records[0], "raw": normalized.raw}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *cin7CoreExecutor) request(ctx context.Context, auth providers.APIKeyAuth, secret, accountID, path string, query url.Values) (any, error) {
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet,
		URL:    target,
		Headers: map[string]string{
			auth.HeaderName:      auth.HeaderValue,
			"api-auth-accountid": accountID,
			"accept":             "application/json",
		},
	})
	if err != nil {
		return nil, cin7CoreRedactAccountIDError(providers.ProviderRedactError(err, secret), accountID)
	}

	var payload any
	if status != http.StatusNoContent && strings.TrimSpace(string(raw)) != "" {
		value, parseErr := providers.ProviderJSONValue(raw)
		if parseErr != nil {
			if status < 200 || status >= 300 {
				payload = strings.TrimSpace(string(raw))
			} else {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Cin7 Core returned invalid JSON.")
			}
		} else {
			payload = value
		}
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderRedactKey(cin7CoreErrorMessage(payload, status), secret)
		message = cin7CoreRedactAccountID(message, accountID)
		return nil, providers.ProviderStatusError(status, message)
	}

	return payload, nil
}

// cin7CoreRedactAccountID scrubs echoed account IDs without corrupting numeric values in JSON bodies.
func cin7CoreRedactAccountID(message, accountID string) string {
	if accountID == "" {
		return message
	}
	for _, prefix := range []string{"api-auth-accountid=", "api-auth-accountid: "} {
		message = strings.ReplaceAll(message, prefix+accountID, prefix+"[REDACTED]")
	}
	message = strings.ReplaceAll(message, `"`+accountID+`"`, `"[REDACTED]"`)
	if len(accountID) >= 6 && !cin7CoreDigitsOnly(accountID) {
		message = providers.ProviderRedactKey(message, accountID)
	}

	return message
}

func cin7CoreDigitsOnly(value string) bool {
	if value == "" {
		return false
	}
	for _, character := range value {
		if character < '0' || character > '9' {
			return false
		}
	}
	return true
}

func cin7CoreRedactAccountIDError(err error, accountID string) error {
	var runtimeError *contract.RuntimeError
	if errors.As(err, &runtimeError) && runtimeError != nil {
		redacted := *runtimeError
		redacted.Message = cin7CoreRedactAccountID(redacted.Message, accountID)
		return &redacted
	}

	return contract.Errorf(contract.ErrProviderRequest, "%s", cin7CoreRedactAccountID(err.Error(), accountID))
}

func cin7CoreAccountID(credentials string) (string, error) {
	var credential cin7CoreCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Cin7 Core Connection credential must be JSON with an accountId.")
	}
	accountID := strings.TrimSpace(credential.AccountID)
	if accountID == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Cin7 Core Connection credential needs an accountId.")
	}

	return accountID, nil
}

func cin7CoreQuery(input map[string]any, fields [][2]string) url.Values {
	query := url.Values{}
	for _, field := range fields {
		value, ok := input[field[0]]
		if !ok || value == nil {
			continue
		}
		if text := cin7CoreScalar(value); text != "" {
			query.Set(field[1], text)
		}
	}

	return query
}

func cin7CoreScalar(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case bool:
		return strconv.FormatBool(typed)
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case int:
		return strconv.Itoa(typed)
	case int64:
		return strconv.FormatInt(typed, 10)
	default:
		return ""
	}
}

type cin7CorePage struct {
	records []any
	total   any
	page    any
	raw     map[string]any
}

func cin7CorePaged(payload any, listKey, label string) (cin7CorePage, error) {
	body, err := cin7CoreObject(payload, label+" response")
	if err != nil {
		return cin7CorePage{}, err
	}
	items, ok := body[listKey].([]any)
	if !ok {
		return cin7CorePage{}, contract.Errorf(contract.ErrProviderRequest, "%s list must be an array.", label)
	}
	records := make([]any, 0, len(items))
	for _, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			return cin7CorePage{}, contract.Errorf(contract.ErrProviderRequest, "%s list must contain objects.", label)
		}
		records = append(records, record)
	}

	return cin7CorePage{
		records: records,
		total:   cin7CoreNullableInteger(body["Total"]),
		page:    cin7CoreNullableInteger(body["Page"]),
		raw:     body,
	}, nil
}

func cin7CoreNullableInteger(value any) any {
	switch typed := value.(type) {
	case float64:
		if typed == float64(int(typed)) {
			return int(typed)
		}
	case string:
		if parsed, err := strconv.Atoi(strings.TrimSpace(typed)); err == nil {
			return parsed
		}
	}

	return nil
}

func cin7CoreObject(payload any, label string) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s is invalid.", label)
	}

	return record, nil
}

func cin7CoreErrorMessage(payload any, status int) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	if record, ok := payload.(map[string]any); ok {
		for _, field := range []string{"Message", "message", "Error", "error", "ExceptionMessage"} {
			if text, ok := record[field].(string); ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
		}
		errors, ok := record["Errors"].([]any)
		if !ok {
			errors, _ = record["errors"].([]any)
		}
		for _, item := range errors {
			if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
			if itemRecord, ok := item.(map[string]any); ok {
				for _, field := range []string{"Message", "message"} {
					if text, ok := itemRecord[field].(string); ok && strings.TrimSpace(text) != "" {
						return strings.TrimSpace(text)
					}
				}
			}
		}
	}

	return fmt.Sprintf("Cin7 Core request failed with status %d.", status)
}

// cin7CoreProxy forwards caller requests to the Cin7 Core API with the stored
// application key and account ID.
type cin7CoreProxy struct {
	forward *providers.HTTPProxyExecutor
	baseURL string
}

func NewCin7CoreProxy() *cin7CoreProxy {
	return &cin7CoreProxy{
		baseURL: cin7CoreAPIBaseURL,
		forward: &providers.HTTPProxyExecutor{
			MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
		},
	}
}

func (p *cin7CoreProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	_, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Cin7 Core", providers.APIKeyHeader("api-auth-applicationkey", ""))
	if err != nil {
		return nil, err
	}
	accountID, err := cin7CoreAccountID(req.Credentials)
	if err != nil {
		return nil, err
	}
	forward := *p.forward
	forward.Authorize = func(apiKey string) (string, string) { return "api-auth-applicationkey", apiKey }
	forward.Headers = func(string) map[string]string {
		return map[string]string{"api-auth-accountid": accountID, "user-agent": providers.ProviderUserAgent}
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": p.baseURL, "apiKey": secret})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Cin7 Core Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	response, err := forward.Proxy(ctx, req)
	if err != nil {
		return nil, cin7CoreRedactAccountIDError(providers.ProviderRedactError(err, secret), accountID)
	}
	if response != nil {
		body := providers.ProviderRedactKey(string(response.Body), secret)
		body = cin7CoreRedactAccountID(body, accountID)
		response.Body = []byte(body)
	}

	return response, nil
}
