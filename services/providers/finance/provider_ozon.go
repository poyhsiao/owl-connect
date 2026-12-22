package finance

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"

	"app/services/contract"
	"app/services/providers"
)

const ozonAPIBaseURL = "https://api-seller.ozon.ru"

var ozonActionPaths = map[string]string{
	"ozon.get_seller_info":     "/v1/seller/info",
	"ozon.list_products":       "/v3/product/list",
	"ozon.get_product_info":    "/v3/product/info/list",
	"ozon.list_product_prices": "/v5/product/info/prices",
	"ozon.list_product_stocks": "/v4/product/info/stocks",
	"ozon.list_fbs_postings":   "/v4/posting/fbs/list",
	"ozon.get_fbs_posting":     "/v3/posting/fbs/get",
}

type ozonCredential struct {
	ClientID string `json:"clientId"`
	APIKey   string `json:"apiKey"`
}

// ozonExecutor implements the Ozon Seller API read actions, the seller-info
// identity query, and the Ozon proxy.
type ozonExecutor struct {
	client *http.Client
	apiURL string
}

func NewOzonExecutor() *ozonExecutor {
	return &ozonExecutor{client: http.DefaultClient, apiURL: ozonAPIBaseURL}
}

func (e *ozonExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	credential, err := readOzonCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	path, ok := ozonActionPaths[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if req.ActionID == "ozon.get_product_info" {
		if err := ozonValidateIdentifierCount(req.Input); err != nil {
			return nil, err
		}
	}

	return e.request(ctx, credential, path, req.Input, false)
}

// QueryIdentity reads the seller info to prove the key pair works.
func (e *ozonExecutor) QueryIdentity(ctx context.Context, credential string) (string, error) {
	parsed, err := readOzonCredential(credential)
	if err != nil {
		return "", err
	}
	if _, err := e.request(ctx, parsed, "/v1/seller/info", map[string]any{}, true); err != nil {
		return "", err
	}

	return "ozon:" + parsed.ClientID, nil
}

func readOzonCredential(credentials string) (ozonCredential, error) {
	if len(credentials) == 0 {
		return ozonCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Ozon Connection credential is required.")
	}
	var credential ozonCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return ozonCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Ozon Connection credential must be a JSON object.")
	}
	if credential.APIKey == "" {
		return ozonCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "apiKey is required")
	}
	if credential.ClientID == "" {
		return ozonCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "clientId is required")
	}

	return credential, nil
}

func (e *ozonExecutor) request(ctx context.Context, credential ozonCredential, path string, body map[string]any, validate bool) (any, error) {
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodPost,
		URL:    e.apiURL + path,
		Body:   body,
		Headers: map[string]string{
			"accept":       "application/json",
			"content-type": "application/json",
			"Api-Key":      credential.APIKey,
			"Client-Id":    credential.ClientID,
		},
	})
	if err != nil {
		return nil, err
	}
	var payload any
	if text := string(raw); text != "" {
		if err := json.Unmarshal(raw, &payload); err != nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Ozon returned invalid JSON")
		}
	}
	if status < 200 || status >= 300 {
		message := ""
		if record, ok := payload.(map[string]any); ok {
			if text, ok := record["message"].(string); ok && text != "" {
				message = text
			} else if text, ok := record["error"].(string); ok && text != "" {
				message = text
			}
		}
		if message == "" {
			message = "Ozon request failed with status " + strconv.Itoa(status)
		}
		if status == http.StatusTooManyRequests {
			return nil, &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
		}
		if validate {
			return nil, contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
		}
		return nil, providers.ProviderStatusError(status, message)
	}

	return payload, nil
}

func ozonValidateIdentifierCount(input map[string]any) error {
	count := 0
	for _, field := range []string{"offer_id", "product_id", "sku"} {
		if array, ok := input[field].([]any); ok {
			count += len(array)
		}
	}
	if count < 1 {
		return contract.Errorf(contract.ErrInvalidInput, "at least one of offer_id, product_id, or sku is required")
	}
	if count > 1000 {
		return contract.Errorf(contract.ErrInvalidInput, "offer_id, product_id, and sku may contain at most 1000 identifiers in total")
	}

	return nil
}

// ozonProxy forwards caller requests to the Ozon Seller API with the key
// headers, reusing the bounded generic proxy.
type ozonProxy struct {
	executor *ozonExecutor
}

func NewOzonProxy() *ozonProxy {
	return &ozonProxy{executor: NewOzonExecutor()}
}

func (p *ozonProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	credential, err := readOzonCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	forward := &providers.HTTPProxyExecutor{
		MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
		Headers: func(string) map[string]string {
			return map[string]string{
				"Api-Key":   credential.APIKey,
				"Client-Id": credential.ClientID,
			}
		},
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": p.executor.apiURL, "apiKey": credential.APIKey})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Ozon Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return forward.Proxy(ctx, req)
}
