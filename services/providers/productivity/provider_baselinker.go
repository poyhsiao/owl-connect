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

const (
	baselinkerBaseURL     = "https://api.baselinker.com"
	baselinkerConnector   = "/connector.php"
	baselinkerTokenHeader = "X-BLToken"
)

var baselinkerMethods = map[string]string{
	"baselinker.list_order_statuses":       "getOrderStatusList",
	"baselinker.list_orders":               "getOrders",
	"baselinker.list_order_events":         "getJournalList",
	"baselinker.list_inventories":          "getInventories",
	"baselinker.list_inventory_warehouses": "getInventoryWarehouses",
	"baselinker.list_inventory_products":   "getInventoryProductsList",
}

// baselinkerExecutor implements the BaseLinker order and inventory reads.
type baselinkerExecutor struct {
	client  *http.Client
	baseURL string
}

func NewBaselinkerExecutor() *baselinkerExecutor {
	return &baselinkerExecutor{client: http.DefaultClient, baseURL: baselinkerBaseURL}
}

func (e *baselinkerExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "BaseLinker", providers.APIKeyHeader(baselinkerTokenHeader, ""))
	if err != nil {
		return nil, err
	}
	method, ok := baselinkerMethods[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if req.ActionID == "baselinker.list_inventory_products" {
		inventoryID, ok, err := providers.ProviderOptionalInt(req.Input, "inventory_id")
		if err != nil {
			return nil, err
		}
		if !ok || inventoryID <= 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "inventory_id must be a positive integer.")
		}
	}

	payload, err := e.request(ctx, auth.HeaderValue, secret, method, req.Input, false)
	if err != nil {
		return nil, err
	}
	delete(payload, "status")

	return payload, nil
}

// QueryIdentity lists order statuses to prove the API token works.
func (e *baselinkerExecutor) QueryIdentity(ctx context.Context, credential string) (string, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(credential, "BaseLinker", providers.APIKeyHeader(baselinkerTokenHeader, ""))
	if err != nil {
		return "", err
	}
	if _, err := e.request(ctx, auth.HeaderValue, secret, "getOrderStatusList", nil, true); err != nil {
		return "", err
	}

	return "baselinker", nil
}

func (e *baselinkerExecutor) request(ctx context.Context, token, secret, method string, input map[string]any, validate bool) (map[string]any, error) {
	parameters := map[string]any{}
	for name, value := range input {
		if value != nil {
			parameters[name] = value
		}
	}
	encoded, err := json.Marshal(parameters)
	if err != nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "The BaseLinker parameters are not JSON serializable.")
	}
	form := url.Values{}
	form.Set("method", method)
	form.Set("parameters", string(encoded))

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     strings.TrimRight(e.baseURL, "/") + baselinkerConnector,
		Form:    form,
		Headers: map[string]string{baselinkerTokenHeader: token},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	payload := map[string]any{}
	if len(strings.TrimSpace(string(raw))) > 0 {
		if err := json.Unmarshal(raw, &payload); err != nil || payload == nil {
			if status == http.StatusTooManyRequests {
				return nil, providers.ProviderStatusError(status, "BaseLinker returned invalid JSON.")
			}
			return nil, contract.Errorf(contract.ErrProviderRequest, "BaseLinker returned invalid JSON.")
		}
	}

	if value, _ := payload["status"].(string); value == "ERROR" {
		code, _ := payload["error_code"].(string)
		message, _ := payload["error_message"].(string)
		if message == "" {
			message = "BaseLinker API request failed"
		}
		return nil, baselinkerError(code, message, validate)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, "BaseLinker request failed with HTTP "+strconv.Itoa(status)+".")
	}
	if payload["status"] != "SUCCESS" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "BaseLinker returned an unexpected status for %s.", method)
	}

	return payload, nil
}

func baselinkerError(code, message string, validate bool) error {
	lowerCode := strings.ToLower(code)
	lowerMessage := strings.ToLower(message)
	switch {
	case strings.Contains(lowerCode, "token") || strings.Contains(lowerCode, "auth") || strings.Contains(lowerMessage, "token"):
		if validate {
			return contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
		}
		return providers.ProviderStatusError(http.StatusUnauthorized, message)
	case strings.Contains(lowerCode, "limit") || strings.Contains(lowerMessage, "limit"):
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	case strings.Contains(lowerCode, "param") || strings.Contains(lowerCode, "input") || strings.Contains(lowerMessage, "parameter"):
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	default:
		return providers.ProviderStatusError(http.StatusBadGateway, message)
	}
}

type baselinkerProxy struct {
	baseURL string
	forward *providers.HTTPProxyExecutor
}

func NewBaselinkerProxy() *baselinkerProxy {
	return &baselinkerProxy{
		baseURL: baselinkerBaseURL,
		forward: &providers.HTTPProxyExecutor{
			MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
			Authorize:        func(apiKey string) (string, string) { return baselinkerTokenHeader, apiKey },
		},
	}
}

func (p *baselinkerProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "BaseLinker")
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": p.baseURL, "apiKey": apiKey})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The BaseLinker Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	response, err := p.forward.Proxy(ctx, req)
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}

	return response, nil
}
