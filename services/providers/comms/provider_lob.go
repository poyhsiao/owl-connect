package comms

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

// lobBaseURL is the Lob API root.
const lobBaseURL = "https://api.lob.com/v1"

// LobExecutor implements the Lob address verification actions.
type LobExecutor struct {
	Client  *http.Client
	BaseURL string
}

func NewLobExecutor() *LobExecutor {
	return &LobExecutor{Client: http.DefaultClient, BaseURL: lobBaseURL}
}

func (e *LobExecutor) baseURL() string {
	if strings.TrimSpace(e.BaseURL) == "" {
		return lobBaseURL
	}

	return strings.TrimRight(e.BaseURL, "/")
}

func (e *LobExecutor) client() *http.Client {
	if e.Client == nil {
		return http.DefaultClient
	}

	return e.Client
}

func (e *LobExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "lob.verify_us_address",
		"lob.bulk_verify_us_addresses",
		"lob.autocomplete_us_addresses",
		"lob.verify_international_address",
		"lob.bulk_verify_international_addresses":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "Lob", providers.APIKeyBasic(":"))
	if err != nil {
		return nil, err
	}

	method, path := http.MethodPost, "/us_verifications"
	var body any
	query := url.Values{}
	switch req.ActionID {
	case "lob.verify_us_address":
		if _, err := providers.ProviderInputString(req.Input, "primary_line"); err != nil {
			return nil, err
		}
		body = lobCompact(req.Input)
	case "lob.bulk_verify_us_addresses":
		addresses, ok := req.Input["addresses"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "addresses must be an array.")
		}
		body = map[string]any{"addresses": addresses}
		path = "/us_verifications/bulk"
	case "lob.autocomplete_us_addresses":
		prefix, err := providers.ProviderInputString(req.Input, "address_prefix")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodGet, "/us_autocompletions"
		query.Set("address_prefix", prefix)
		for _, name := range []string{"city", "state", "zip_code"} {
			if value := providers.ProviderOptionalString(req.Input, name); value != "" {
				query.Set(name, value)
			}
		}
		if value, ok := req.Input["geo_ip_sort"].(bool); ok {
			query.Set("geo_ip_sort", strconv.FormatBool(value))
		}
	case "lob.verify_international_address":
		if _, err := providers.ProviderInputString(req.Input, "primary_line"); err != nil {
			return nil, err
		}
		if _, err := providers.ProviderInputString(req.Input, "country"); err != nil {
			return nil, err
		}
		path = "/intl_verifications"
		body = lobCompact(req.Input)
	case "lob.bulk_verify_international_addresses":
		addresses, ok := req.Input["addresses"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "addresses must be an array.")
		}
		body = map[string]any{"addresses": addresses}
		path = "/intl_verifications/bulk"
	}

	requestURL := e.baseURL() + path
	if encoded := query.Encode(); encoded != "" {
		requestURL += "?" + encoded
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client(), providers.ProviderCall{
		Method: method,
		URL:    requestURL,
		Body:   body,
		Headers: map[string]string{
			auth.HeaderName: auth.HeaderValue,
		},
	})
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, lobErrorMessage(raw))
	}

	payload, err := providers.ProviderJSONObject(raw, "Lob")
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "lob.verify_us_address", "lob.verify_international_address":
		return map[string]any{"verification": payload}, nil
	case "lob.bulk_verify_us_addresses", "lob.bulk_verify_international_addresses":
		return map[string]any{"verifications": lobArray(payload["addresses"]), "raw": payload}, nil
	default:
		return map[string]any{"suggestions": lobArray(payload["suggestions"]), "raw": payload}, nil
	}
}

func lobCompact(input map[string]any) map[string]any {
	body := map[string]any{}
	for key, value := range input {
		if value != nil {
			body[key] = value
		}
	}

	return body
}

func lobArray(value any) []any {
	list, ok := value.([]any)
	if !ok {
		return []any{}
	}
	records := make([]any, 0, len(list))
	for _, item := range list {
		if record, ok := item.(map[string]any); ok {
			records = append(records, record)
		}
	}

	return records
}

func lobErrorMessage(raw []byte) string {
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return ""
	}
	if text, ok := payload.(string); ok {
		return strings.TrimSpace(text)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	if message, ok := record["message"].(string); ok && strings.TrimSpace(message) != "" {
		return message
	}
	switch errorValue := record["error"].(type) {
	case string:
		return errorValue
	case map[string]any:
		if message, ok := errorValue["message"].(string); ok {
			return message
		}
	}

	return ""
}
