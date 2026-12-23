package productivity

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

// booqableExecutor implements Booqable's JSON:API read actions. The company
// slug from the Connection credential selects the tenant host.
type booqableExecutor struct {
	client  *http.Client
	baseURL string
}

func NewBooqableExecutor() *booqableExecutor {
	return &booqableExecutor{client: http.DefaultClient}
}

func (e *booqableExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Booqable", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	companySlug, err := booqableCredentialSlug(req.Credentials)
	if err != nil {
		return nil, err
	}
	baseURL := e.apiBaseURL(companySlug)

	switch req.ActionID {
	case "booqable.get_current_company":
		query := url.Values{}
		booqableAppendQuery(query, []string{"fields"}, req.Input["fields"])
		booqableAppendQuery(query, []string{"extra_fields"}, req.Input["extraFields"])
		payload, err := e.request(ctx, auth, secret, baseURL, http.MethodGet, "/companies/current", query, nil, false, false)
		if err != nil {
			return nil, err
		}
		return booqableSingle(payload, "company", "company")
	case "booqable.list_customers":
		return e.listAction(ctx, auth, secret, baseURL, "/customers", "customers", "customers", req.Input)
	case "booqable.search_customers":
		return e.searchAction(ctx, auth, secret, baseURL, "/customers", "customers", "customers", req.Input)
	case "booqable.get_customer":
		return e.singleAction(ctx, auth, secret, baseURL, "/customers", "customerId", "customer", "customer", req.Input)
	case "booqable.list_orders":
		return e.listAction(ctx, auth, secret, baseURL, "/orders", "orders", "orders", req.Input)
	case "booqable.search_orders":
		return e.searchAction(ctx, auth, secret, baseURL, "/orders", "orders", "orders", req.Input)
	case "booqable.get_order":
		return e.singleAction(ctx, auth, secret, baseURL, "/orders", "orderId", "order", "order", req.Input)
	case "booqable.list_product_groups":
		return e.listAction(ctx, auth, secret, baseURL, "/product_groups", "productGroups", "product groups", req.Input)
	case "booqable.search_product_groups":
		return e.searchAction(ctx, auth, secret, baseURL, "/product_groups", "productGroups", "product groups", req.Input)
	case "booqable.get_product_group":
		return e.singleAction(ctx, auth, secret, baseURL, "/product_groups", "productGroupId", "productGroup", "product group", req.Input)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

// QueryIdentity reads the current company to prove the token and slug pair.
func (e *booqableExecutor) QueryIdentity(ctx context.Context, credential string) (string, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(credential, "Booqable", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return "", err
	}
	companySlug, err := booqableCredentialSlug(credential)
	if err != nil {
		return "", err
	}
	payload, err := e.request(ctx, auth, secret, e.apiBaseURL(companySlug), http.MethodGet, "/companies/current", nil, nil, true, false)
	if err != nil {
		return "", err
	}
	company, err := booqableObject(payload["data"], "company resource")
	if err != nil {
		return "", err
	}
	attributes, _ := company["attributes"].(map[string]any)
	if companyID, ok := company["id"].(string); ok && strings.TrimSpace(companyID) != "" {
		return "booqable:" + companyID, nil
	}
	if name, ok := attributes["name"].(string); ok && strings.TrimSpace(name) != "" {
		return "booqable:" + strings.TrimSpace(name), nil
	}
	if slug, ok := attributes["slug"].(string); ok && strings.TrimSpace(slug) != "" {
		return "booqable:" + strings.TrimSpace(slug), nil
	}

	return "booqable:" + companySlug, nil
}

func (e *booqableExecutor) listAction(
	ctx context.Context,
	auth providers.APIKeyAuth,
	secret, baseURL, path, outputKey, label string,
	input map[string]any,
) (any, error) {
	payload, err := e.request(ctx, auth, secret, baseURL, http.MethodGet, path, booqableListQuery(input), nil, false, false)
	if err != nil {
		return nil, err
	}

	return booqableCollection(payload, outputKey, label)
}

func (e *booqableExecutor) searchAction(
	ctx context.Context,
	auth providers.APIKeyAuth,
	secret, baseURL, path, outputKey, label string,
	input map[string]any,
) (any, error) {
	search, ok := input["search"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "search is required.")
	}
	payload, err := e.request(ctx, auth, secret, baseURL, http.MethodPost, path+"/search", nil, search, false, false)
	if err != nil {
		return nil, err
	}

	return booqableCollection(payload, outputKey, label)
}

func (e *booqableExecutor) singleAction(
	ctx context.Context,
	auth providers.APIKeyAuth,
	secret, baseURL, path, idField, outputKey, label string,
	input map[string]any,
) (any, error) {
	resourceID, err := providers.ProviderInputString(input, idField)
	if err != nil {
		return nil, err
	}
	query := url.Values{}
	booqableAppendQuery(query, []string{"fields"}, input["fields"])
	booqableAppendQuery(query, []string{"include"}, input["include"])
	payload, err := e.request(ctx, auth, secret, baseURL, http.MethodGet, path+"/"+url.PathEscape(resourceID), query, nil, false, true)
	if err != nil {
		return nil, err
	}

	return booqableSingle(payload, outputKey, label)
}

func (e *booqableExecutor) apiBaseURL(companySlug string) string {
	if e.baseURL != "" {
		return e.baseURL
	}

	return "https://" + companySlug + ".booqable.com/api/4"
}

func (e *booqableExecutor) request(
	ctx context.Context,
	auth providers.APIKeyAuth,
	secret, baseURL, method, path string,
	query url.Values,
	body map[string]any,
	validate, notFoundAsInvalidInput bool,
) (map[string]any, error) {
	target := strings.TrimRight(baseURL, "/") + "/" + strings.TrimLeft(path, "/")
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{"accept": "application/json", "content-type": "application/json"}
	if auth.HeaderName != "" {
		headers[auth.HeaderName] = auth.HeaderValue
	}
	call := providers.ProviderCall{Method: method, URL: target, Headers: headers}
	if body != nil {
		call.Body = body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := booqableJSON(raw)
	if status < 200 || status >= 300 {
		if parseErr != nil {
			payload = map[string]any{}
		}

		return nil, booqableStatusError(status, payload, validate, notFoundAsInvalidInput)
	}
	if parseErr != nil {
		return nil, parseErr
	}

	return payload, nil
}

func booqableJSON(raw []byte) (map[string]any, error) {
	if len(strings.TrimSpace(string(raw))) == 0 {
		return map[string]any{}, nil
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Booqable returned invalid JSON")
	}
	object, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Booqable returned a non-object JSON response.")
	}

	return object, nil
}

func booqableStatusError(status int, payload map[string]any, validate, notFoundAsInvalidInput bool) error {
	message := booqableErrorMessage(payload)
	if message == "" {
		message = fmt.Sprintf("Booqable API request failed with status %d", status)
	}
	if validate && status != http.StatusTooManyRequests && status >= 400 && status < 500 {
		return contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
	}
	if status == http.StatusBadRequest || status == http.StatusUnprocessableEntity ||
		(status == http.StatusNotFound && notFoundAsInvalidInput) {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}

	return providers.ProviderStatusError(status, message)
}

func booqableErrorMessage(payload map[string]any) string {
	for _, key := range []string{"message", "error", "error_description"} {
		if message, ok := payload[key].(string); ok && strings.TrimSpace(message) != "" {
			return strings.TrimSpace(message)
		}
	}
	errors, ok := payload["errors"].([]any)
	if !ok {
		return ""
	}
	for _, entry := range errors {
		if message, ok := entry.(string); ok && strings.TrimSpace(message) != "" {
			return strings.TrimSpace(message)
		}
		if object, ok := entry.(map[string]any); ok {
			for _, key := range []string{"detail", "title", "code"} {
				if message, ok := object[key].(string); ok && strings.TrimSpace(message) != "" {
					return strings.TrimSpace(message)
				}
			}
		}
	}

	return ""
}

func booqableCollection(payload map[string]any, outputKey, label string) (map[string]any, error) {
	data, ok := payload["data"].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Booqable returned invalid %s data", label)
	}
	resources := make([]any, 0, len(data))
	for _, item := range data {
		resource, err := booqableObject(item, label+" resource")
		if err != nil {
			return nil, err
		}
		resources = append(resources, resource)
	}
	included, err := booqableObjectArray(payload["included"], "included")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		outputKey:  resources,
		"included": included,
		"links":    booqableRecord(payload["links"]),
		"meta":     booqableRecord(payload["meta"]),
	}, nil
}

func booqableSingle(payload map[string]any, outputKey, label string) (map[string]any, error) {
	resource, err := booqableObject(payload["data"], label+" resource")
	if err != nil {
		return nil, err
	}
	included, err := booqableObjectArray(payload["included"], "included")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		outputKey:  resource,
		"included": included,
		"meta":     booqableRecord(payload["meta"]),
	}, nil
}

func booqableObject(value any, label string) (map[string]any, error) {
	object, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Booqable returned invalid %s", label)
	}

	return object, nil
}

func booqableObjectArray(value any, label string) ([]any, error) {
	if value == nil {
		return []any{}, nil
	}
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Booqable returned invalid %s", label)
	}
	objects := make([]any, 0, len(items))
	for _, item := range items {
		object, err := booqableObject(item, label+" resource")
		if err != nil {
			return nil, err
		}
		objects = append(objects, object)
	}

	return objects, nil
}

func booqableRecord(value any) map[string]any {
	record, ok := value.(map[string]any)
	if !ok {
		return map[string]any{}
	}

	return record
}

func booqableListQuery(input map[string]any) url.Values {
	query := url.Values{}
	booqableAppendQuery(query, []string{"fields"}, input["fields"])
	booqableAppendQuery(query, []string{"filter"}, input["filter"])
	booqableAppendQuery(query, []string{"include"}, input["include"])
	booqableAppendQuery(query, []string{"meta"}, input["meta"])
	page := map[string]any{}
	if value, ok := input["pageNumber"]; ok && value != nil {
		page["number"] = value
	}
	if value, ok := input["pageSize"]; ok && value != nil {
		page["size"] = value
	}
	booqableAppendQuery(query, []string{"page"}, page)
	booqableAppendQuery(query, []string{"sort"}, input["sort"])

	return query
}

func booqableAppendQuery(query url.Values, path []string, value any) {
	if value == nil {
		return
	}
	switch typed := value.(type) {
	case []any:
		for _, item := range typed {
			booqableAppendQuery(query, booqablePath(path, ""), item)
		}
	case map[string]any:
		keys := make([]string, 0, len(typed))
		for key := range typed {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			booqableAppendQuery(query, booqablePath(path, key), typed[key])
		}
	default:
		if len(path) > 0 {
			query.Add(booqableQueryKey(path), booqableScalarString(value))
		}
	}
}

func booqablePath(path []string, part string) []string {
	next := make([]string, len(path)+1)
	copy(next, path)
	next[len(path)] = part

	return next
}

func booqableQueryKey(path []string) string {
	var builder strings.Builder
	builder.WriteString(path[0])
	for _, part := range path[1:] {
		builder.WriteString("[")
		builder.WriteString(part)
		builder.WriteString("]")
	}

	return builder.String()
}

func booqableScalarString(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case bool:
		return strconv.FormatBool(typed)
	case int:
		return strconv.Itoa(typed)
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	default:
		return fmt.Sprint(typed)
	}
}

func booqableCredentialSlug(credentials string) (string, error) {
	var raw struct {
		CompanySlug string `json:"companySlug"`
	}
	if err := json.Unmarshal([]byte(credentials), &raw); err != nil {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Booqable Connection credential must be JSON with an apiKey.")
	}

	return booqableNormalizeSlug(raw.CompanySlug)
}

func booqableNormalizeSlug(value string) (string, error) {
	slug := strings.ToLower(strings.TrimSpace(value))
	if slug == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Booqable Connection needs a companySlug.")
	}
	if strings.HasPrefix(slug, "http://") || strings.HasPrefix(slug, "https://") ||
		strings.ContainsAny(slug, "/.") || strings.HasPrefix(slug, "-") || strings.HasSuffix(slug, "-") {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Booqable Connection companySlug must be a Booqable company slug.")
	}
	for _, char := range slug {
		if (char < 'a' || char > 'z') && (char < '0' || char > '9') && char != '-' {
			return "", contract.Errorf(contract.ErrCredentialInvalid, "The Booqable Connection companySlug must be a Booqable company slug.")
		}
	}

	return slug, nil
}

type booqableProxy struct {
	forward *providers.HTTPProxyExecutor
}

func NewBooqableProxy() *booqableProxy {
	return &booqableProxy{
		forward: &providers.HTTPProxyExecutor{
			MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
			Authorize: func(apiKey string) (string, string) {
				return "Authorization", "Bearer " + apiKey
			},
			Headers: func(string) map[string]string {
				return map[string]string{"accept": "application/json"}
			},
		},
	}
}

func (p *booqableProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "Booqable")
	if err != nil {
		return nil, err
	}
	companySlug, err := booqableCredentialSlug(req.Credentials)
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{
		"baseUrl": "https://" + companySlug + ".booqable.com/api/4",
		"apiKey":  apiKey,
	})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Booqable Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)
	response, err := p.forward.Proxy(ctx, req)
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}

	return response, nil
}
