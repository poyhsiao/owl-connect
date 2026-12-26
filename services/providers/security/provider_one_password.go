package security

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

type onePasswordExecutor struct {
	client  *http.Client
	baseURL string
}

func NewOnePasswordExecutor() *onePasswordExecutor {
	return &onePasswordExecutor{client: http.DefaultClient}
}

var onePasswordPaths = map[string]string{
	"one_password.get_health":    "/health",
	"one_password.list_vaults":   "/v1/vaults",
	"one_password.get_vault":     "/v1/vaults/{vaultId}",
	"one_password.list_items":    "/v1/vaults/{vaultId}/items",
	"one_password.get_item":      "/v1/vaults/{vaultId}/items/{itemId}",
	"one_password.list_activity": "/v1/activity",
}

func (e *onePasswordExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	path, ok := onePasswordPaths[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	var credential struct {
		APIKey  string `json:"apiKey"`
		BaseURL string `json:"baseUrl"`
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The 1Password Connection credential must be JSON with apiKey and baseUrl.")
	}
	credential.APIKey = strings.TrimSpace(credential.APIKey)
	if credential.APIKey == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The 1Password Connection needs an apiKey.")
	}
	baseURL := e.baseURL
	if baseURL == "" {
		normalized, err := onePasswordNormalizeBaseURL(credential.BaseURL)
		if err != nil {
			return nil, err
		}
		baseURL = normalized
	}

	if strings.Contains(path, "{vaultId}") {
		vaultID, err := providers.ProviderInputString(req.Input, "vaultId")
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{vaultId}", providers.JSEncode(vaultID))
	}
	if strings.Contains(path, "{itemId}") {
		itemID, err := providers.ProviderInputString(req.Input, "itemId")
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{itemId}", providers.JSEncode(itemID))
	}
	query := url.Values{}
	if filter := providers.ProviderOptionalString(req.Input, "filter"); filter != "" {
		query.Set("filter", filter)
	}
	if req.ActionID == "one_password.list_activity" {
		if limit, ok, err := providers.ProviderOptionalInt(req.Input, "limit"); err != nil || ok && limit < 1 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "limit must be at least 1.")
		} else if ok {
			query.Set("limit", strconv.Itoa(limit))
		}
		if offset, ok, err := providers.ProviderOptionalInt(req.Input, "offset"); err != nil || ok && offset < 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "offset must be non-negative.")
		} else if ok {
			query.Set("offset", strconv.Itoa(offset))
		}
	}
	target := strings.TrimRight(baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"authorization": "Bearer " + credential.APIKey},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, credential.APIKey)
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, credential.APIKey)
	}
	if status < http.StatusOK || status >= http.StatusMultipleChoices {
		object, _ := value.(map[string]any)
		message := onePasswordErrorMessage(object)
		if message == "" {
			message = "1Password request failed."
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), credential.APIKey)
	}
	key := strings.TrimPrefix(req.ActionID, "one_password.")
	switch key {
	case "list_vaults", "list_items", "list_activity":
		items, ok := value.([]any)
		if !ok {
			return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "1Password %s response must be an array.", key), credential.APIKey)
		}
		return map[string]any{key: items}, nil
	default:
		object, ok := value.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "1Password %s response must be an object.", key), credential.APIKey)
		}
		return map[string]any{key: object}, nil
	}
}

func onePasswordNormalizeBaseURL(raw string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "baseUrl must be a public HTTPS URL.")
	}
	if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
		return "", contract.Errorf(contract.ErrInvalidInput, "baseUrl must target a public host.")
	}
	if parsed.Path != "" && parsed.Path != "/" {
		return "", contract.Errorf(contract.ErrInvalidInput, "baseUrl must be the Connect Server root URL without any path.")
	}
	return strings.TrimRight(parsed.String(), "/"), nil
}

func onePasswordErrorMessage(object map[string]any) string {
	for _, key := range []string{"message", "error", "detail"} {
		if text := providers.ProviderOptionalString(object, key); text != "" {
			return text
		}
	}
	return ""
}
