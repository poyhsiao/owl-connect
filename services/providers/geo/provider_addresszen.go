package geo

import (
	"app/services/contract"
	"app/services/providers"
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

const addresszenBaseURL = "https://api.addresszen.com/v1"

// addresszenExecutor implements the AddressZen address actions.
type addresszenExecutor struct {
	client  *http.Client
	baseURL string
}

func NewAddresszenExecutor() *addresszenExecutor {
	return &addresszenExecutor{client: http.DefaultClient, baseURL: addresszenBaseURL}
}

func (e *addresszenExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, err := providers.ResolveAPIKey(req.Credentials, "AddressZen", providers.APIKeyQuery("api_key"))
	if err != nil {
		return nil, err
	}

	var path string
	params := url.Values{}
	switch req.ActionID {
	case "addresszen.get_key_availability":
		path = "/keys/" + url.PathEscape(auth.QueryValue)
	case "addresszen.find_address":
		query, err := providers.ProviderInputString(req.Input, "query")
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
		path = "/autocomplete/addresses"
		params.Set("query", query)
		if value := providers.ProviderOptionalString(req.Input, "context"); value != "" {
			params.Set("context", value)
		}
		if value := providers.ProviderOptionalString(req.Input, "country"); value != "" {
			params.Set("country", value)
		}
		if hasLimit {
			params.Set("limit", strconv.Itoa(limit))
		}
	case "addresszen.retrieve_address_usa":
		address, err := providers.ProviderInputString(req.Input, "address")
		if err != nil {
			return nil, err
		}
		path = "/autocomplete/addresses/" + url.PathEscape(address) + "/usa"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	if req.ActionID != "addresszen.get_key_availability" {
		params.Set(auth.QueryName, auth.QueryValue)
	}
	requestURL := e.baseURL + path
	if encoded := params.Encode(); encoded != "" {
		requestURL += "?" + encoded
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{Method: http.MethodGet, URL: requestURL})
	if err != nil {
		return nil, providers.ProviderRedactError(err, auth.QueryValue)
	}
	payload, decodeErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, addresszenResponseError(payload, decodeErr, raw, status)
	}
	if decodeErr != nil {
		return nil, decodeErr
	}
	if _, ok := payload.(map[string]any); !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "AddressZen returned an invalid response.")
	}

	return payload, nil
}

func addresszenResponseError(payload any, decodeErr error, raw []byte, status int) error {
	message := ""
	if object, ok := payload.(map[string]any); ok {
		message, _ = object["message"].(string)
	}
	if strings.TrimSpace(message) == "" && decodeErr != nil {
		message = strings.TrimSpace(string(raw))
	}

	return providers.ProviderStatusError(status, message)
}
