package marketing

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

const ablefyBaseURL = "https://api.myablefy.com/api"

type ablefyCredential struct {
	APISecret string `json:"apiSecret"`
}

// ablefyExecutor implements the ablefy account, product and pricing plan
// reads, which authenticate with a key/secret query pair.
type ablefyExecutor struct {
	client  *http.Client
	baseURL string
}

func NewAblefyExecutor() *ablefyExecutor {
	return &ablefyExecutor{client: http.DefaultClient, baseURL: ablefyBaseURL}
}

func (e *ablefyExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var path string
	switch req.ActionID {
	case "ablefy.get_account":
		path = "/me"
	case "ablefy.list_products":
		path = "/products"
	case "ablefy.get_product":
		id, err := ablefyRequiredID(req.Input, "id")
		if err != nil {
			return nil, err
		}
		path = "/products/" + strconv.Itoa(id)
	case "ablefy.list_pricing_plans":
		path = "/pricing_plans"
	case "ablefy.get_pricing_plan":
		id, err := ablefyRequiredID(req.Input, "id")
		if err != nil {
			return nil, err
		}
		path = "/pricing_plans/" + strconv.Itoa(id)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	apiKey, apiSecret, err := ablefyCredentials(req.Credentials)
	if err != nil {
		return nil, err
	}
	data, err := e.request(ctx, path, apiKey, apiSecret)
	if err != nil {
		return nil, err
	}

	return map[string]any{"data": data}, nil
}

func (e *ablefyExecutor) request(ctx context.Context, path, apiKey, apiSecret string) (any, error) {
	query := url.Values{}
	query.Set("key", apiKey)
	query.Set("secret", apiSecret)

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet,
		URL:    strings.TrimRight(e.baseURL, "/") + path + "?" + query.Encode(),
	})
	if err != nil {
		return nil, providers.ProviderRedactError(providers.ProviderRedactError(err, apiSecret), apiKey)
	}

	text := strings.TrimSpace(string(raw))
	var payload any
	if text != "" {
		if err := json.Unmarshal(raw, &payload); err != nil {
			if status >= 200 && status < 300 {
				return nil, contract.Errorf(contract.ErrProviderRequest, "ablefy returned a non-JSON response")
			}
			payload = map[string]any{"message": string(raw)}
		}
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(ablefyErrorMessage(payload, status), apiSecret))
	}

	return payload, nil
}

func ablefyCredentials(credentials string) (string, string, error) {
	auth, _, err := providers.ResolveAPIKeySecret(credentials, "ablefy", providers.APIKeyQuery("key"))
	if err != nil {
		return "", "", err
	}
	var credential ablefyCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return "", "", contract.Errorf(contract.ErrCredentialInvalid, "The ablefy Connection credential must be JSON with an apiKey.")
	}
	apiSecret := strings.TrimSpace(credential.APISecret)
	if apiSecret == "" {
		return "", "", contract.Errorf(contract.ErrCredentialInvalid, "The ablefy Connection credential needs an apiSecret.")
	}

	return auth.QueryValue, apiSecret, nil
}

func ablefyRequiredID(input map[string]any, name string) (int, error) {
	id, ok, err := providers.ProviderOptionalInt(input, name)
	if err != nil {
		return 0, err
	}
	if !ok || id < 1 {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", name)
	}

	return id, nil
}

func ablefyErrorMessage(payload any, status int) string {
	if record, ok := payload.(map[string]any); ok {
		if text, ok := record["message"].(string); ok && strings.TrimSpace(text) != "" {
			return text
		}
		if text, ok := record["error"].(string); ok && strings.TrimSpace(text) != "" {
			return text
		}
	}

	return "ablefy request failed (" + strconv.Itoa(status) + ")"
}
