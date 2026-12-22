package finance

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

const altovizBaseURL = "https://api.altoviz.com"

// altovizExecutor implements the Altoviz customer API.
type altovizExecutor struct {
	client  *http.Client
	baseURL string
}

func NewAltovizExecutor() *altovizExecutor {
	return &altovizExecutor{client: http.DefaultClient, baseURL: altovizBaseURL}
}

func (e *altovizExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Altoviz", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "altoviz.list_customers":
		return e.listCustomers(ctx, req.Input, auth, secret)
	case "altoviz.get_customer":
		return e.getCustomer(ctx, req.Input, auth, secret)
	case "altoviz.find_customers":
		return e.findCustomers(ctx, req.Input, auth, secret)
	case "altoviz.create_customer":
		return e.createCustomer(ctx, req.Input, auth, secret)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *altovizExecutor) listCustomers(ctx context.Context, input map[string]any, auth providers.APIKeyAuth, secret string) (any, error) {
	pageIndex := 1
	if value, ok, err := providers.ProviderOptionalInt(input, "pageIndex"); err != nil {
		return nil, err
	} else if ok {
		if value < 1 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "pageIndex must be at least 1.")
		}
		pageIndex = value
	}
	pageSize := 10
	if value, ok, err := providers.ProviderOptionalInt(input, "pageSize"); err != nil {
		return nil, err
	} else if ok {
		if value < 1 || value > 100 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "pageSize must be between 1 and 100.")
		}
		pageSize = value
	}

	query := url.Values{}
	query.Set("PageIndex", strconv.Itoa(pageIndex))
	query.Set("PageSize", strconv.Itoa(pageSize))
	if value := strings.TrimSpace(providers.ProviderOptionalString(input, "orderBy")); value != "" {
		query.Set("OrderBy", value)
	}
	if value := strings.TrimSpace(providers.ProviderOptionalString(input, "query")); value != "" {
		query.Set("query", value)
	}

	header := http.Header{}
	payload, err := e.call(ctx, http.MethodGet, "/v1/Customers", query, nil, auth, secret, &header)
	if err != nil {
		return nil, err
	}
	customers, err := altovizArray(payload, "Altoviz customers")
	if err != nil {
		return nil, err
	}

	pagination := map[string]any{"pageIndex": pageIndex, "pageSize": pageSize}
	if value, ok := altovizHeaderInteger(header, "x-page-index"); ok {
		pagination["pageIndex"] = value
	}
	if value, ok := altovizHeaderInteger(header, "x-page-size"); ok {
		pagination["pageSize"] = value
	}
	if value, ok := altovizHeaderInteger(header, "x-page-count"); ok {
		pagination["pageCount"] = value
	}
	if value, ok := altovizHeaderInteger(header, "x-record-count"); ok {
		pagination["recordCount"] = value
	}
	if value := header.Get("x-page-next"); value != "" {
		pagination["next"] = value
	}
	if value := header.Get("x-page-prev"); value != "" {
		pagination["previous"] = value
	}

	return map[string]any{"customers": customers, "pagination": pagination}, nil
}

func (e *altovizExecutor) getCustomer(ctx context.Context, input map[string]any, auth providers.APIKeyAuth, secret string) (any, error) {
	customerID, ok, err := providers.ProviderOptionalInt(input, "customerId")
	if err != nil {
		return nil, err
	}
	if !ok || customerID <= 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "customerId must be a positive integer.")
	}

	payload, err := e.call(
		ctx,
		http.MethodGet,
		"/v1/Customers/"+url.PathEscape(strconv.Itoa(customerID)),
		nil,
		nil,
		auth,
		secret,
		nil,
	)
	if err != nil {
		return nil, err
	}
	customer, err := altovizObject(payload, "Altoviz customer")
	if err != nil {
		return nil, err
	}

	return map[string]any{"customer": customer}, nil
}

func (e *altovizExecutor) findCustomers(ctx context.Context, input map[string]any, auth providers.APIKeyAuth, secret string) (any, error) {
	query := url.Values{}
	for name, parameter := range map[string]string{"email": "email", "internalId": "internalId", "number": "number"} {
		if value := strings.TrimSpace(providers.ProviderOptionalString(input, name)); value != "" {
			query.Set(parameter, value)
		}
	}
	if len(query) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "email, internalId, or number is required.")
	}

	payload, err := e.call(ctx, http.MethodGet, "/v1/Customers/Find", query, nil, auth, secret, nil)
	if err != nil {
		return nil, err
	}
	customers, err := altovizArray(payload, "Altoviz customers")
	if err != nil {
		return nil, err
	}

	return map[string]any{"customers": customers}, nil
}

func (e *altovizExecutor) createCustomer(ctx context.Context, input map[string]any, auth providers.APIKeyAuth, secret string) (any, error) {
	payload, err := e.call(ctx, http.MethodPost, "/v1/Customers", nil, input, auth, secret, nil)
	if err != nil {
		return nil, err
	}
	customer, err := altovizObject(payload, "Altoviz customer")
	if err != nil {
		return nil, err
	}

	return map[string]any{"customer": customer}, nil
}

func (e *altovizExecutor) call(
	ctx context.Context,
	method string,
	path string,
	query url.Values,
	body any,
	auth providers.APIKeyAuth,
	secret string,
	header *http.Header,
) (any, error) {
	target := e.baseURL + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}

	call := providers.ProviderCall{
		Method: method,
		URL:    target,
		Headers: map[string]string{
			auth.HeaderName: auth.HeaderValue,
			"accept":        "application/json",
		},
		ResponseHeader: header,
	}
	if body != nil {
		call.Body = body
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	payload, parseErr := providers.ProviderJSONValue(raw)
	if parseErr != nil && len(strings.TrimSpace(string(raw))) > 0 {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Altoviz returned malformed JSON.")
	}
	if status < 200 || status >= 300 {
		return nil, altovizStatusError(status, payload, secret)
	}

	return payload, nil
}

func altovizStatusError(status int, payload any, secret string) error {
	message := ""
	if record, ok := payload.(map[string]any); ok {
		if text, ok := record["message"].(string); ok && strings.TrimSpace(text) != "" {
			message = text
		}
	}
	if message == "" {
		message = fmt.Sprintf("Altoviz request failed with status %d", status)
	}

	mapped := status
	switch {
	case status == http.StatusBadRequest || status == http.StatusNotFound:
		mapped = http.StatusBadRequest
	case status < 400:
		mapped = http.StatusBadGateway
	}

	return providers.ProviderRedactError(providers.ProviderStatusError(mapped, message), secret)
}

func altovizObject(payload any, label string) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s response must be an object.", label)
	}

	return record, nil
}

func altovizArray(payload any, label string) ([]any, error) {
	items, ok := payload.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s response must be an array.", label)
	}

	return items, nil
}

func altovizHeaderInteger(header http.Header, name string) (int, bool) {
	value := strings.TrimSpace(header.Get(name))
	if value == "" {
		return 0, false
	}
	parsed, err := strconv.Atoi(value)
	if err != nil {
		return 0, false
	}

	return parsed, true
}

// altovizProxy forwards caller requests to the Altoviz API with the
// Connection's x-api-key credential.
type altovizProxy struct {
	forward *providers.HTTPProxyExecutor
	baseURL string
}

func NewAltovizProxy() *altovizProxy {
	return &altovizProxy{
		baseURL: altovizBaseURL,
		forward: &providers.HTTPProxyExecutor{
			MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
			Authorize: func(apiKey string) (string, string) {
				return "x-api-key", apiKey
			},
			Headers: func(string) map[string]string {
				return map[string]string{"accept": "application/json"}
			},
		},
	}
}

func (p *altovizProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "Altoviz")
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": p.baseURL, "apiKey": apiKey})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Altoviz Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return p.forward.Proxy(ctx, req)
}
