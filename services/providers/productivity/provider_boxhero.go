package productivity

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

const boxheroBaseURL = "https://rest.boxhero-app.com"

const boxheroValidationPath = "/v1/team"

// boxheroExecutor implements the BoxHero inventory read actions.
type boxheroExecutor struct {
	client  *http.Client
	baseURL string
}

func NewBoxheroExecutor() *boxheroExecutor {
	return &boxheroExecutor{client: http.DefaultClient, baseURL: boxheroBaseURL}
}

func (e *boxheroExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "BoxHero", providers.APIKeyHeader("authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "boxhero.get_team_info":
		return e.request(ctx, auth, secret, boxheroValidationPath, nil, false)
	case "boxhero.list_items":
		query := url.Values{}
		boxheroAppendQuery(query, req.Input, "item_ids", "location_ids", "cursor", "limit")
		return e.request(ctx, auth, secret, "/v1/items", query, false)
	case "boxhero.get_item":
		itemID, err := boxheroNonNegativeInt(req.Input, "item_id")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		boxheroAppendQuery(query, req.Input, "location_ids")
		return e.request(ctx, auth, secret, "/v1/items/"+strconv.Itoa(itemID), query, false)
	case "boxhero.list_locations":
		return e.request(ctx, auth, secret, "/v1/locations", nil, false)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

// QueryIdentity reads the linked team to prove the API token.
func (e *boxheroExecutor) QueryIdentity(ctx context.Context, credential string) (string, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(credential, "BoxHero", providers.APIKeyHeader("authorization", "Bearer "))
	if err != nil {
		return "", err
	}
	payload, err := e.request(ctx, auth, secret, boxheroValidationPath, nil, true)
	if err != nil {
		return "", err
	}
	record, _ := payload.(map[string]any)
	team, _ := record["item"].(map[string]any)
	id, idOK := team["id"].(float64)
	name, nameOK := team["name"].(string)
	_, modeOK := team["mode"].(float64)
	if !idOK || !nameOK || name == "" || !modeOK {
		return "", contract.Errorf(contract.ErrProviderRequest, "BoxHero validation response is invalid.")
	}

	return strconv.FormatInt(int64(id), 10), nil
}

func (e *boxheroExecutor) request(
	ctx context.Context,
	auth providers.APIKeyAuth,
	secret, path string,
	query url.Values,
	validate bool,
) (any, error) {
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{"accept": "application/json"}
	if auth.HeaderName != "" {
		headers[auth.HeaderName] = auth.HeaderValue
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload := boxheroPayload(raw)
	if providerError := boxheroErrorPayload(payload); providerError != nil {
		return nil, boxheroMapError(providerError, secret, validate)
	}
	if status < 200 || status >= 300 {
		message := http.StatusText(status)
		if message == "" {
			message = fmt.Sprintf("BoxHero request failed with HTTP %d", status)
		}
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(message, secret))
	}

	return payload, nil
}

func boxheroPayload(raw []byte) any {
	if len(strings.TrimSpace(string(raw))) == 0 {
		return nil
	}
	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return string(raw)
	}

	return payload
}

func boxheroErrorPayload(payload any) map[string]string {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil
	}
	errorType, typeOK := record["type"].(string)
	title, titleOK := record["title"].(string)
	if !typeOK || !titleOK || errorType == "" || title == "" {
		return nil
	}

	return map[string]string{"type": errorType, "title": title}
}

func boxheroMapError(providerError map[string]string, secret string, validate bool) error {
	errorType, title := providerError["type"], providers.ProviderRedactKey(providerError["title"], secret)
	switch errorType {
	case "/errors/tokens/required", "/errors/tokens/invalid":
		if validate {
			return contract.Errorf(contract.ErrCredentialInvalid, "%s", title)
		}
		return providers.ProviderStatusError(http.StatusUnauthorized, title)
	case "/errors/not-found", "/errors/invalid-request":
		return contract.Errorf(contract.ErrInvalidInput, "%s", title)
	default:
		return contract.Errorf(contract.ErrProviderRequest, "%s", title)
	}
}

func boxheroAppendQuery(query url.Values, input map[string]any, names ...string) {
	for _, name := range names {
		value, ok := input[name]
		if !ok {
			continue
		}
		if items, ok := value.([]any); ok {
			for _, item := range items {
				boxheroAppendQueryValue(query, name, item)
			}
			continue
		}
		boxheroAppendQueryValue(query, name, value)
	}
}

func boxheroAppendQueryValue(query url.Values, name string, value any) {
	switch typed := value.(type) {
	case nil:
		return
	case string:
		if typed == "" {
			return
		}
		query.Add(name, typed)
	case float64:
		query.Add(name, strconv.FormatFloat(typed, 'f', -1, 64))
	case int:
		query.Add(name, strconv.Itoa(typed))
	case bool:
		query.Add(name, strconv.FormatBool(typed))
	default:
		query.Add(name, fmt.Sprint(typed))
	}
}

func boxheroNonNegativeInt(input map[string]any, name string) (int, error) {
	value, ok, err := providers.ProviderOptionalInt(input, name)
	if err != nil {
		return 0, err
	}
	if !ok || value < 0 {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be a non-negative integer.", name)
	}

	return value, nil
}

type boxheroProxy struct {
	forward *providers.HTTPProxyExecutor
}

func NewBoxheroProxy() *boxheroProxy {
	return &boxheroProxy{forward: &providers.HTTPProxyExecutor{
		MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
		Authorize: func(apiKey string) (string, string) {
			return "Authorization", "Bearer " + apiKey
		},
		Headers: func(string) map[string]string {
			return map[string]string{"accept": "application/json"}
		},
	}}
}

func (p *boxheroProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "BoxHero")
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": boxheroBaseURL, "apiKey": apiKey})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The BoxHero Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)
	response, err := p.forward.Proxy(ctx, req)
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}

	return response, nil
}
