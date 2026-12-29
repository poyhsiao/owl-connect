package finance

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const jumpsellerDefaultBaseURL = "https://api.jumpseller.com/v1"

type jumpsellerActionConfig struct {
	method     string
	path       string
	resource   string
	outputKey  string
	bodyField  string
	requireID  bool
	requireQ   bool
	statusPath bool
}

var jumpsellerActions = map[string]jumpsellerActionConfig{
	"get_store_info":   {method: http.MethodGet, path: "/store/info.json", resource: "store", outputKey: "store"},
	"list_products":    {method: http.MethodGet, path: "/products.json", resource: "product", outputKey: "products"},
	"get_product":      {method: http.MethodGet, path: "/products/{id}.json", resource: "product", outputKey: "product", requireID: true},
	"search_products":  {method: http.MethodGet, path: "/products/search.json", resource: "product", outputKey: "products", requireQ: true},
	"create_product":   {method: http.MethodPost, path: "/products.json", resource: "product", outputKey: "product", bodyField: "product"},
	"update_product":   {method: http.MethodPut, path: "/products/{id}.json", resource: "product", outputKey: "product", bodyField: "product", requireID: true},
	"list_orders":      {method: http.MethodGet, path: "/orders.json", resource: "order", outputKey: "orders", statusPath: true},
	"get_order":        {method: http.MethodGet, path: "/orders/{id}.json", resource: "order", outputKey: "order", requireID: true},
	"search_orders":    {method: http.MethodGet, path: "/orders/search.json", resource: "order", outputKey: "orders", requireQ: true},
	"update_order":     {method: http.MethodPut, path: "/orders/{id}.json", resource: "order", outputKey: "order", bodyField: "order", requireID: true},
	"list_customers":   {method: http.MethodGet, path: "/customers.json", resource: "customer", outputKey: "customers"},
	"get_customer":     {method: http.MethodGet, path: "/customers/{id}.json", resource: "customer", outputKey: "customer", requireID: true},
	"search_customers": {method: http.MethodGet, path: "/customers/search.json", resource: "customer", outputKey: "customers", requireQ: true},
	"create_customer":  {method: http.MethodPost, path: "/customers.json", resource: "customer", outputKey: "customer", bodyField: "customer"},
	"update_customer":  {method: http.MethodPut, path: "/customers/{id}.json", resource: "customer", outputKey: "customer", bodyField: "customer", requireID: true},
	"list_categories":  {method: http.MethodGet, path: "/categories.json", resource: "category", outputKey: "categories"},
	"get_category":     {method: http.MethodGet, path: "/categories/{id}.json", resource: "category", outputKey: "category", requireID: true},
	"create_category":  {method: http.MethodPost, path: "/categories.json", resource: "category", outputKey: "category", bodyField: "category"},
	"update_category":  {method: http.MethodPut, path: "/categories/{id}.json", resource: "category", outputKey: "category", bodyField: "category", requireID: true},
}

// JumpsellerExecutor implements the Jumpseller store API actions.
type JumpsellerExecutor struct {
	Client  *http.Client
	BaseURL string
}

func NewJumpsellerExecutor() *JumpsellerExecutor {
	return &JumpsellerExecutor{Client: http.DefaultClient, BaseURL: jumpsellerDefaultBaseURL}
}

func (e *JumpsellerExecutor) baseURL() string {
	if strings.TrimSpace(e.BaseURL) == "" {
		return jumpsellerDefaultBaseURL
	}
	return strings.TrimRight(e.BaseURL, "/")
}

func (e *JumpsellerExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "Jumpseller")
	if err != nil {
		return nil, err
	}
	var credential struct {
		Login string `json:"login"`
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Jumpseller Connection credential must be JSON with an apiKey and login.")
	}
	if strings.TrimSpace(credential.Login) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Jumpseller Connection credential needs a login.")
	}

	action := strings.TrimPrefix(req.ActionID, "jumpseller.")
	config, ok := jumpsellerActions[action]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	path := config.path
	if config.requireID {
		id, idErr := jumpsellerID(req.Input)
		if idErr != nil {
			return nil, idErr
		}
		path = strings.Replace(path, "{id}", id, 1)
	}
	if config.statusPath {
		if status := providers.ProviderOptionalString(req.Input, "status"); status != "" {
			switch status {
			case "abandoned", "canceled", "pending_payment", "paid":
			default:
				return nil, contract.Errorf(contract.ErrInvalidInput, "status must be abandoned, canceled, pending_payment, or paid.")
			}
			path = "/orders/status/" + url.PathEscape(status) + ".json"
		}
	}
	query, err := jumpsellerQuery(config, req.Input)
	if err != nil {
		return nil, err
	}
	authorization := "Basic " + base64.StdEncoding.EncodeToString([]byte(credential.Login+":"+apiKey))
	headers := map[string]string{"Authorization": authorization}
	call := providers.ProviderCall{Method: config.method, URL: e.baseURL() + path, Headers: headers}
	if len(query) > 0 {
		call.URL += "?" + query.Encode()
	}
	if config.bodyField != "" {
		body, ok := req.Input[config.bodyField].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an object.", config.bodyField)
		}
		call.Body = map[string]any{config.bodyField: body}
		call.Headers["content-type"] = "application/json"
	}
	client := e.Client
	if client == nil {
		client = http.DefaultClient
	}
	raw, status, err := providers.DoProviderCall(ctx, client, call)
	if err != nil {
		return nil, jumpsellerRedact(err, apiKey, authorization)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, jumpsellerRedact(err, apiKey, authorization)
	}
	if status < 200 || status >= 300 {
		return nil, jumpsellerRedact(providers.ProviderStatusError(status, jumpsellerErrorMessage(payload)), apiKey, authorization)
	}
	if strings.HasPrefix(action, "list_") || strings.HasPrefix(action, "search_") {
		items := jumpsellerUnwrapList(payload, config.resource, config.outputKey)
		return map[string]any{config.outputKey: items, "raw": payload}, nil
	}
	return map[string]any{config.resource: jumpsellerUnwrapResource(payload), "raw": payload}, nil
}

func jumpsellerQuery(config jumpsellerActionConfig, input map[string]any) (url.Values, error) {
	query := url.Values{}
	if queryText := providers.ProviderOptionalString(input, "query"); queryText != "" {
		query.Set("query", queryText)
	} else if config.requireQ {
		return nil, contract.Errorf(contract.ErrInvalidInput, "query must be a non-empty string.")
	}
	if order := providers.ProviderOptionalString(input, "order"); order != "" {
		if order != "asc" && order != "desc" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "order must be asc or desc.")
		}
		query.Set("order", order)
	}
	if locale := providers.ProviderOptionalString(input, "locale"); locale != "" {
		query.Set("locale", locale)
	}
	if fields, ok := input["fields"].([]any); ok {
		parts := make([]string, 0, len(fields))
		for _, item := range fields {
			if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
				parts = append(parts, strings.TrimSpace(text))
			}
		}
		if len(parts) > 0 {
			query.Set("fields", strings.Join(parts, ","))
		}
	}
	if page, ok, err := providers.ProviderOptionalInt(input, "page"); err != nil {
		return nil, err
	} else if ok {
		if page < 1 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "page must be a positive integer.")
		}
		query.Set("page", strconv.Itoa(page))
	}
	if limit, ok, err := providers.ProviderOptionalInt(input, "limit"); err != nil {
		return nil, err
	} else if ok {
		if limit < 1 || limit > 100 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "limit must be between 1 and 100.")
		}
		query.Set("limit", strconv.Itoa(limit))
	}
	return query, nil
}

func jumpsellerID(input map[string]any) (string, error) {
	id, ok, err := providers.ProviderOptionalInt(input, "id")
	if err != nil {
		return "", err
	}
	if !ok || id < 1 {
		return "", contract.Errorf(contract.ErrInvalidInput, "id must be a positive integer.")
	}
	return strconv.Itoa(id), nil
}

func jumpsellerUnwrapList(payload any, resource, outputKey string) []any {
	if items, ok := payload.([]any); ok {
		return items
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return []any{}
	}
	for _, key := range []string{outputKey, resource} {
		if items, ok := record[key].([]any); ok {
			return items
		}
	}
	return []any{}
}

func jumpsellerUnwrapResource(payload any) any {
	record, ok := payload.(map[string]any)
	if !ok {
		return map[string]any{}
	}
	for _, key := range []string{"store", "product", "order", "customer", "category"} {
		if wrapped, ok := record[key].(map[string]any); ok {
			return wrapped
		}
	}
	return record
}

func jumpsellerRedact(err error, secrets ...string) error {
	for _, secret := range secrets {
		err = providers.ProviderRedactError(err, secret)
	}
	return err
}

func jumpsellerErrorMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
			return text
		}
		return ""
	}
	for _, key := range []string{"message", "error", "detail", "title"} {
		if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
			return text
		}
	}
	return ""
}
