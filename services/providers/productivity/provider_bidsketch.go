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

const bidsketchBaseURL = "https://bidsketch.com/api/v1"

// bidsketchExecutor implements the BidSketch client and proposal reads.
type bidsketchExecutor struct {
	client  *http.Client
	baseURL string
}

func NewBidsketchExecutor() *bidsketchExecutor {
	return &bidsketchExecutor{client: http.DefaultClient, baseURL: bidsketchBaseURL}
}

func (e *bidsketchExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "BidSketch", providers.APIKeyHeader("Authorization", ""))
	if err != nil {
		return nil, err
	}
	token := bidsketchToken(auth.HeaderValue)

	switch req.ActionID {
	case "bidsketch.list_clients":
		return e.list(ctx, token, secret, "/clients.json", req.Input, "clients")
	case "bidsketch.get_client":
		id, err := bidsketchPositiveID(req.Input, "clientId")
		if err != nil {
			return nil, err
		}
		return e.detail(ctx, token, secret, "/clients/"+strconv.Itoa(id)+".json", "client")
	case "bidsketch.list_proposals":
		return e.list(ctx, token, secret, "/proposals.json", req.Input, "proposals")
	case "bidsketch.list_client_proposals":
		id, err := bidsketchPositiveID(req.Input, "clientId")
		if err != nil {
			return nil, err
		}
		return e.list(ctx, token, secret, "/clients/"+strconv.Itoa(id)+"/proposals.json", req.Input, "proposals")
	case "bidsketch.get_proposal":
		id, err := bidsketchPositiveID(req.Input, "proposalId")
		if err != nil {
			return nil, err
		}
		return e.detail(ctx, token, secret, "/proposals/"+strconv.Itoa(id)+".json", "proposal")
	case "bidsketch.get_proposal_content":
		id, err := bidsketchPositiveID(req.Input, "proposalId")
		if err != nil {
			return nil, err
		}
		return e.detail(ctx, token, secret, "/proposals/"+strconv.Itoa(id)+"/content.json", "proposal")
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

// QueryIdentity reads proposal stats to prove the API token works.
func (e *bidsketchExecutor) QueryIdentity(ctx context.Context, credential string) (string, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(credential, "BidSketch", providers.APIKeyHeader("Authorization", ""))
	if err != nil {
		return "", err
	}
	if _, err := e.request(ctx, bidsketchToken(auth.HeaderValue), secret, "/proposals/stats.json", nil, true); err != nil {
		return "", err
	}

	return "bidsketch-api-token", nil
}

func bidsketchToken(apiKey string) string {
	return `Token token="` + apiKey + `"`
}

func (e *bidsketchExecutor) list(ctx context.Context, token, secret, path string, input map[string]any, key string) (any, error) {
	query, err := bidsketchPagination(input)
	if err != nil {
		return nil, err
	}
	payload, err := e.request(ctx, token, secret, path, query, false)
	if err != nil {
		return nil, err
	}
	items, ok := payload.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "BidSketch %s must be an array", key)
	}
	objects := make([]any, 0, len(items))
	for index, item := range items {
		object, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "BidSketch %s[%d] is missing or invalid", key, index)
		}
		objects = append(objects, object)
	}

	return map[string]any{key: objects}, nil
}

func (e *bidsketchExecutor) detail(ctx context.Context, token, secret, path, key string) (any, error) {
	payload, err := e.request(ctx, token, secret, path, nil, false)
	if err != nil {
		return nil, err
	}
	object, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "BidSketch %s is missing or invalid", key)
	}

	return map[string]any{key: object}, nil
}

func (e *bidsketchExecutor) request(ctx context.Context, token, secret, path string, query url.Values, validate bool) (any, error) {
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"Authorization": token},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	var payload any
	if text := strings.TrimSpace(string(raw)); text != "" {
		if err := json.Unmarshal(raw, &payload); err != nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "BidSketch returned invalid JSON")
		}
	}
	if status < 200 || status >= 300 {
		return nil, bidsketchStatusError(status, payload, validate, secret)
	}

	return payload, nil
}

func bidsketchStatusError(status int, payload any, validate bool, secret string) error {
	message := providers.ProviderRedactKey(bidsketchErrorMessage(payload), secret)
	if message == "" {
		message = "BidSketch request failed with status " + strconv.Itoa(status)
	}
	switch {
	case status == http.StatusTooManyRequests:
		return providers.ProviderStatusError(status, message)
	case validate && status >= 400 && status < 500:
		return contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
	default:
		return providers.ProviderStatusError(status, message)
	}
}

func bidsketchErrorMessage(payload any) string {
	if text, ok := payload.(string); ok {
		return strings.TrimSpace(text)
	}
	record, _ := payload.(map[string]any)
	for _, key := range []string{"message", "error", "errorMessage"} {
		if message, ok := record[key].(string); ok && message != "" {
			return message
		}
	}
	entries, _ := record["errors"].([]any)
	for _, entry := range entries {
		if message, ok := entry.(string); ok && message != "" {
			return message
		}
		if object, ok := entry.(map[string]any); ok {
			for _, key := range []string{"message", "error", "detail"} {
				if message, ok := object[key].(string); ok && message != "" {
					return message
				}
			}
		}
	}

	return ""
}

func bidsketchPagination(input map[string]any) (url.Values, error) {
	query := url.Values{}
	if page, ok, err := providers.ProviderOptionalInt(input, "page"); err != nil {
		return nil, err
	} else if ok {
		if page <= 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "page must be a positive integer.")
		}
		query.Set("page", strconv.Itoa(page))
	}
	if perPage, ok, err := providers.ProviderOptionalInt(input, "perPage"); err != nil {
		return nil, err
	} else if ok {
		if perPage <= 0 || perPage > 100 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "perPage must be between 1 and 100.")
		}
		query.Set("per_page", strconv.Itoa(perPage))
	}

	return query, nil
}

func bidsketchPositiveID(input map[string]any, name string) (int, error) {
	value, ok, err := providers.ProviderOptionalInt(input, name)
	if err != nil {
		return 0, err
	}
	if !ok || value <= 0 {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", name)
	}

	return value, nil
}

type bidsketchProxy struct {
	baseURL string
	forward *providers.HTTPProxyExecutor
}

func NewBidsketchProxy() *bidsketchProxy {
	return &bidsketchProxy{
		baseURL: bidsketchBaseURL,
		forward: &providers.HTTPProxyExecutor{
			MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
			Authorize: func(apiKey string) (string, string) {
				return "Authorization", `Token token="` + apiKey + `"`
			},
		},
	}
}

func (p *bidsketchProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "BidSketch")
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": p.baseURL, "apiKey": apiKey})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The BidSketch Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	response, err := p.forward.Proxy(ctx, req)
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}

	return response, nil
}
