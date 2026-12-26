package geo

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const addresszenAPIBaseURL = "https://api.addresszen.com"

const addresszenAPIVersion = "v1"

// addresszenExecutor implements the AddressZen key availability,
// autocomplete and USA address retrieval actions.
type addresszenExecutor struct {
	client  *http.Client
	baseURL string
}

func NewAddresszenExecutor() *addresszenExecutor {
	return &addresszenExecutor{client: http.DefaultClient, baseURL: addresszenAPIBaseURL}
}

func (e *addresszenExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, err := providers.ResolveAPIKey(req.Credentials, "AddressZen", providers.APIKeyQuery("api_key"))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "addresszen.get_key_availability":
		return e.request(ctx, addresszenKeysURL(e.baseURL, auth.QueryValue), auth.QueryValue)
	case "addresszen.find_address":
		queryText, err := providers.ProviderInputString(req.Input, "query")
		if err != nil {
			return nil, err
		}
		limit, hasLimit, err := providers.ProviderOptionalInt(req.Input, "limit")
		if err != nil {
			return nil, err
		}
		if hasLimit && (limit < 1 || limit > 100) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "limit must be between 1 and 100.")
		}
		query := url.Values{}
		query.Set("query", strings.TrimSpace(queryText))
		if value := strings.TrimSpace(providers.ProviderOptionalString(req.Input, "context")); value != "" {
			query.Set("context", value)
		}
		if value := strings.TrimSpace(providers.ProviderOptionalString(req.Input, "country")); value != "" {
			query.Set("country", value)
		}
		if hasLimit {
			query.Set("limit", strconv.Itoa(limit))
		}
		return e.request(ctx, addresszenURL(e.baseURL, "/autocomplete/addresses", auth.QueryValue, query), auth.QueryValue)
	case "addresszen.retrieve_address_usa":
		address, err := providers.ProviderInputString(req.Input, "address")
		if err != nil {
			return nil, err
		}
		return e.request(ctx, addresszenURL(e.baseURL, "/autocomplete/addresses/"+providers.JSEncode(address)+"/usa", auth.QueryValue, nil), auth.QueryValue)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func addresszenKeysURL(baseURL, apiKey string) string {
	return strings.TrimRight(baseURL, "/") + "/" + addresszenAPIVersion + "/keys/" + url.PathEscape(apiKey)
}

func addresszenURL(baseURL, path, apiKey string, query url.Values) string {
	values := url.Values{}
	for name, items := range query {
		for _, item := range items {
			values.Add(name, item)
		}
	}
	values.Set("api_key", apiKey)

	return strings.TrimRight(baseURL, "/") + "/" + addresszenAPIVersion + path + "?" + values.Encode()
}

func (e *addresszenExecutor) request(ctx context.Context, target, apiKey string) (any, error) {
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet,
		URL:    target,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}

	if status < 200 || status >= 300 {
		payload, _ := providers.ProviderJSONValue(raw)
		message := providers.ProviderRedactKey(addresszenErrorMessage(payload, status), apiKey)
		return nil, providers.ProviderStatusError(addresszenStatus(status), message)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, err
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "AddressZen returned a non-object JSON response.")
	}

	return record, nil
}

func addresszenStatus(status int) int {
	switch {
	case status == http.StatusPaymentRequired || status == http.StatusTooManyRequests || status == http.StatusServiceUnavailable:
		return http.StatusTooManyRequests
	case status == http.StatusUnauthorized:
		return status
	case status == http.StatusBadRequest || status == http.StatusNotFound:
		return http.StatusBadRequest
	default:
		return status
	}
}

func addresszenErrorMessage(payload any, status int) string {
	if record, ok := payload.(map[string]any); ok {
		if text, ok := record["message"].(string); ok && strings.TrimSpace(text) != "" {
			return text
		}
	}
	if text := strings.TrimSpace(http.StatusText(status)); text != "" {
		return text
	}

	return fmt.Sprintf("AddressZen request failed with %d", status)
}
