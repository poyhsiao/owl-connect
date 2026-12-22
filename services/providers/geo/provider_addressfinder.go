package geo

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

const addressfinderAPIBaseURL = "https://api.addressfinder.io/api"

type addressfinderCredential struct {
	APISecret string `json:"apiSecret"`
}

// addressfinderExecutor implements the Australian and New Zealand
// autocomplete, metadata and verification actions.
type addressfinderExecutor struct {
	client  *http.Client
	baseURL string
}

func NewAddressfinderExecutor() *addressfinderExecutor {
	return &addressfinderExecutor{client: http.DefaultClient, baseURL: addressfinderAPIBaseURL}
}

func (e *addressfinderExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, err := providers.ResolveAPIKey(req.Credentials, "Addressfinder", providers.APIKeyQuery("key"))
	if err != nil {
		return nil, err
	}
	credential, err := readAddressfinderCredential(req.Credentials)
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "addressfinder.find_au_addresses":
		return e.autocomplete(ctx, "au", "/au/address/autocomplete", req.Input, auth, credential)
	case "addressfinder.get_au_address_metadata":
		return e.metadata(ctx, "au", "/au/address/metadata", req.Input, auth, credential)
	case "addressfinder.verify_au_address":
		return e.verification(ctx, "au", "/au/address/v2/verification", req.Input, auth, credential)
	case "addressfinder.find_nz_addresses":
		return e.autocomplete(ctx, "nz", "/nz/address/autocomplete", req.Input, auth, credential)
	case "addressfinder.get_nz_address_metadata":
		return e.metadata(ctx, "nz", "/nz/address/metadata", req.Input, auth, credential)
	case "addressfinder.verify_nz_address":
		return e.verification(ctx, "nz", "/nz/address/verification", req.Input, auth, credential)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func readAddressfinderCredential(credentials string) (addressfinderCredential, error) {
	var credential addressfinderCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return addressfinderCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Addressfinder Connection credential must be a JSON object.")
	}
	credential.APISecret = strings.TrimSpace(credential.APISecret)
	if credential.APISecret == "" {
		return addressfinderCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Addressfinder Connection credential needs an apiSecret.")
	}

	return credential, nil
}

func (e *addressfinderExecutor) autocomplete(ctx context.Context, country, path string, input map[string]any, auth providers.APIKeyAuth, credential addressfinderCredential) (any, error) {
	query := url.Values{}
	addressfinderQueryString(query, input, "q", "query")
	if err := addressfinderQueryInt(query, input, "max", "max"); err != nil {
		return nil, err
	}
	addressfinderQueryString(query, input, "source", "source")
	addressfinderQueryString(query, input, "post_box", "postBox")
	addressfinderQueryString(query, input, "canonical", "canonical")
	addressfinderQueryList(query, input, "state_codes", "stateCodes")
	addressfinderQueryString(query, input, "domain", "domain")
	addressfinderQueryString(query, input, "highlight", "highlight")
	addressfinderQueryString(query, input, "ascii", "ascii")
	addressfinderQueryString(query, input, "delivered", "delivered")
	addressfinderQueryString(query, input, "rural", "rural")
	addressfinderQueryString(query, input, "strict", "strict")
	addressfinderQueryString(query, input, "region_code", "regionCode")

	record, err := e.request(ctx, path, query, auth, credential)
	if err != nil {
		return nil, err
	}

	completions, ok := record["completions"].([]any)
	if !ok {
		completions = []any{}
	}
	success, _ := record["success"].(bool)

	return map[string]any{
		"success":     success,
		"completions": completions,
		"meta":        map[string]any{"country": country, "endpoint": path},
		"raw":         record,
	}, nil
}

func (e *addressfinderExecutor) metadata(ctx context.Context, country, path string, input map[string]any, auth providers.APIKeyAuth, credential addressfinderCredential) (any, error) {
	query := url.Values{}
	addressfinderQueryString(query, input, "id", "id")
	addressfinderQueryString(query, input, "gnaf_id", "gnafId")
	addressfinderQueryString(query, input, "dpid", "dpid")
	addressfinderQueryString(query, input, "pxid", "pxid")
	addressfinderQueryString(query, input, "source", "source")
	addressfinderQueryString(query, input, "gps", "gps")
	if err := addressfinderQueryInt(query, input, "census", "census"); err != nil {
		return nil, err
	}
	addressfinderQueryString(query, input, "domain", "domain")
	addressfinderQueryString(query, input, "ascii", "ascii")

	record, err := e.request(ctx, path, query, auth, credential)
	if err != nil {
		return nil, err
	}
	success, _ := record["success"].(bool)

	return map[string]any{
		"success": success,
		"address": record,
		"meta":    map[string]any{"country": country, "endpoint": path},
	}, nil
}

func (e *addressfinderExecutor) verification(ctx context.Context, country, path string, input map[string]any, auth providers.APIKeyAuth, credential addressfinderCredential) (any, error) {
	query := url.Values{}
	addressfinderQueryString(query, input, "q", "query")
	addressfinderQueryString(query, input, "gnaf", "gnaf")
	addressfinderQueryString(query, input, "paf", "paf")
	addressfinderQueryString(query, input, "post_box", "postBox")
	addressfinderQueryString(query, input, "gps", "gps")
	addressfinderQueryString(query, input, "extended", "extended")
	if err := addressfinderQueryInt(query, input, "census", "census"); err != nil {
		return nil, err
	}
	addressfinderQueryList(query, input, "state_codes", "stateCodes")
	addressfinderQueryString(query, input, "region_code", "regionCode")
	addressfinderQueryString(query, input, "domain", "domain")
	addressfinderQueryString(query, input, "ascii", "ascii")

	record, err := e.request(ctx, path, query, auth, credential)
	if err != nil {
		return nil, err
	}
	success, _ := record["success"].(bool)
	var address any
	if value, ok := record["address"].(map[string]any); ok {
		address = value
	}

	return map[string]any{
		"success": success,
		"matched": addressfinderNullableBool(record["matched"]),
		"address": address,
		"meta":    map[string]any{"country": country, "endpoint": path},
		"raw":     record,
	}, nil
}

func addressfinderNullableBool(value any) any {
	if boolean, ok := value.(bool); ok {
		return boolean
	}

	return nil
}

func (e *addressfinderExecutor) request(ctx context.Context, path string, query url.Values, auth providers.APIKeyAuth, credential addressfinderCredential) (map[string]any, error) {
	query.Set("key", auth.QueryValue)
	query.Set("format", "json")

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet,
		URL:    strings.TrimRight(e.baseURL, "/") + path + "?" + query.Encode(),
		Headers: map[string]string{
			"authorization": credential.APISecret,
		},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(providers.ProviderRedactError(err, credential.APISecret), auth.QueryValue)
	}

	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(providers.ProviderRedactError(err, credential.APISecret), auth.QueryValue)
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderRedactKey(addressfinderErrorMessage(payload, status), credential.APISecret)
		return nil, providers.ProviderStatusError(addressfinderStatus(status), message)
	}

	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Addressfinder returned invalid JSON.")
	}
	success, ok := record["success"].(bool)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Addressfinder returned an invalid success flag.")
	}
	if !success {
		message := providers.ProviderRedactKey(addressfinderErrorMessage(record, status), credential.APISecret)
		return nil, providers.ProviderStatusError(http.StatusBadRequest, message)
	}

	return record, nil
}

func addressfinderStatus(status int) int {
	switch {
	case status == http.StatusTooManyRequests:
		return status
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return status
	case status >= 400 && status < 500:
		return http.StatusBadRequest
	default:
		return status
	}
}

func addressfinderErrorMessage(payload any, status int) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	if record, ok := payload.(map[string]any); ok {
		for _, name := range []string{"message", "error", "error_message"} {
			if text, ok := record[name].(string); ok && strings.TrimSpace(text) != "" {
				return text
			}
		}
	}

	return fmt.Sprintf("Addressfinder request failed with %d", status)
}

func addressfinderQueryString(query url.Values, input map[string]any, name, key string) {
	if value, ok := input[key].(string); ok {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			query.Set(name, trimmed)
		}
	}
}

func addressfinderQueryInt(query url.Values, input map[string]any, name, key string) error {
	value, ok, err := providers.ProviderOptionalInt(input, key)
	if err != nil {
		return err
	}
	if ok {
		query.Set(name, strconv.Itoa(value))
	}

	return nil
}

func addressfinderQueryList(query url.Values, input map[string]any, name, key string) {
	items, ok := input[key].([]any)
	if !ok {
		return
	}
	parts := make([]string, 0, len(items))
	for _, item := range items {
		if text, ok := item.(string); ok {
			parts = append(parts, text)
		}
	}
	query.Set(name, strings.Join(parts, ","))
}
