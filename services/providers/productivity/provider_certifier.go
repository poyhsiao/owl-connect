package productivity

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	certifierBaseURL    = "https://api.certifier.io/v1"
	certifierAPIVersion = "2022-10-26"
)

// certifierExecutor implements the Certifier credential, design and group
// reads plus credential search and creation.
type certifierExecutor struct {
	client  *http.Client
	baseURL string
}

func NewCertifierExecutor() *certifierExecutor {
	return &certifierExecutor{client: http.DefaultClient, baseURL: certifierBaseURL}
}

func (e *certifierExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Certifier", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "certifier.list_groups":
		return e.listCollection(ctx, "groups", "groups", req.Input, auth, secret)
	case "certifier.list_designs":
		return e.listCollection(ctx, "designs", "designs", req.Input, auth, secret)
	case "certifier.list_credentials":
		return e.listCollection(ctx, "credentials", "credentials", req.Input, auth, secret)
	case "certifier.search_credentials":
		return e.searchCredentials(ctx, req.Input, auth, secret)
	case "certifier.list_credential_interactions":
		return e.listCredentialInteractions(ctx, req.Input, auth, secret)
	case "certifier.create_issue_send_credential":
		return e.createIssueSendCredential(ctx, req.Input, auth, secret)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *certifierExecutor) listCollection(ctx context.Context, outputKey, path string, input map[string]any, auth providers.APIKeyAuth, secret string) (any, error) {
	query, err := certifierListQuery(input)
	if err != nil {
		return nil, err
	}
	payload, err := e.request(ctx, path, http.MethodGet, query, nil, auth, secret)
	if err != nil {
		return nil, err
	}
	items, pagination := certifierPaginatedCollection(payload, outputKey)

	return map[string]any{outputKey: items, "pagination": pagination}, nil
}

func (e *certifierExecutor) searchCredentials(ctx context.Context, input map[string]any, auth providers.APIKeyAuth, secret string) (any, error) {
	filter, ok := input["filter"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "filter must be an object.")
	}
	body := map[string]any{"filter": filter}
	if sortInput, ok := input["sort"].(map[string]any); ok {
		body["sort"] = sortInput
	}
	if limit, ok, err := providers.ProviderOptionalInt(input, "limit"); err != nil {
		return nil, err
	} else if ok {
		body["limit"] = limit
	}
	if cursor := providers.ProviderOptionalString(input, "cursor"); cursor != "" {
		body["cursor"] = cursor
	}

	payload, err := e.request(ctx, "credentials/search", http.MethodPost, nil, body, auth, secret)
	if err != nil {
		return nil, err
	}
	credentials, pagination := certifierPaginatedCollection(payload, "credentials")

	return map[string]any{"credentials": credentials, "pagination": pagination}, nil
}

func (e *certifierExecutor) listCredentialInteractions(ctx context.Context, input map[string]any, auth providers.APIKeyAuth, secret string) (any, error) {
	query, err := certifierListQuery(input)
	if err != nil {
		return nil, err
	}
	if credentialID := providers.ProviderOptionalString(input, "credentialId"); credentialID != "" {
		query.Set("credentialId", credentialID)
	}
	payload, err := e.request(ctx, "credential-interactions", http.MethodGet, query, nil, auth, secret)
	if err != nil {
		return nil, err
	}
	interactions, pagination := certifierPaginatedCollection(payload, "interactions")

	return map[string]any{"interactions": interactions, "pagination": pagination}, nil
}

func (e *certifierExecutor) createIssueSendCredential(ctx context.Context, input map[string]any, auth providers.APIKeyAuth, secret string) (any, error) {
	groupID, err := providers.ProviderInputString(input, "groupId")
	if err != nil {
		return nil, err
	}
	recipient, ok := input["recipient"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "recipient must be an object.")
	}
	body := map[string]any{"groupId": groupID, "recipient": recipient}
	for _, name := range []string{"issueDate", "expiryDate", "customAttributes"} {
		if value, ok := input[name]; ok && value != nil {
			body[name] = value
		}
	}

	payload, err := e.request(ctx, "credentials/create-issue-send", http.MethodPost, nil, body, auth, secret)
	if err != nil {
		return nil, err
	}

	return map[string]any{"credential": certifierSingleObject(payload, "credential")}, nil
}

func certifierListQuery(input map[string]any) (url.Values, error) {
	query := url.Values{}
	if limit, ok, err := providers.ProviderOptionalInt(input, "limit"); err != nil {
		return nil, err
	} else if ok {
		query.Set("limit", fmt.Sprintf("%d", limit))
	}
	if cursor := providers.ProviderOptionalString(input, "cursor"); cursor != "" {
		query.Set("cursor", cursor)
	}

	return query, nil
}

func (e *certifierExecutor) request(ctx context.Context, path, method string, query url.Values, body map[string]any, auth providers.APIKeyAuth, secret string) (any, error) {
	target := strings.TrimRight(e.baseURL, "/") + "/" + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{
		auth.HeaderName:     auth.HeaderValue,
		"certifier-version": certifierAPIVersion,
	}
	call := providers.ProviderCall{Method: method, URL: target, Headers: headers}
	if body != nil {
		call.Body = body
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, decodeErr := providers.ProviderJSONValue(raw)
	if decodeErr != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Certifier returned invalid JSON.")
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(certifierErrorMessage(payload, status), secret))
	}

	return payload, nil
}

func certifierPaginatedCollection(payload any, key string) ([]any, map[string]any) {
	record, _ := payload.(map[string]any)
	items := []any{}
	if list, ok := record[key].([]any); ok {
		items = list
	} else if list, ok := record["items"].([]any); ok {
		items = list
	}
	pagination, ok := record["pagination"].(map[string]any)
	if !ok {
		pagination = map[string]any{"next": record["next"], "prev": record["prev"]}
	}

	return items, pagination
}

func certifierSingleObject(payload any, key string) map[string]any {
	record, _ := payload.(map[string]any)
	if value, ok := record[key].(map[string]any); ok {
		return value
	}

	return record
}

func certifierErrorMessage(payload any, status int) string {
	if record, ok := payload.(map[string]any); ok {
		if text, ok := record["message"].(string); ok && text != "" {
			return text
		}
		if nested, ok := record["error"].(map[string]any); ok {
			if text, ok := nested["message"].(string); ok && text != "" {
				return text
			}
		}
	}
	if text := http.StatusText(status); text != "" {
		return text
	}

	return fmt.Sprintf("Certifier request failed with HTTP %d", status)
}

// certifierProxy forwards caller requests to the Certifier API with the
// connection's access token.
type certifierProxy struct {
	forward *providers.HTTPProxyExecutor
	baseURL string
}

func NewCertifierProxy() *certifierProxy {
	forward := providers.NewHTTPProxyExecutor()
	forward.Authorize = func(apiKey string) (string, string) {
		return "Authorization", "Bearer " + apiKey
	}
	forward.Headers = func(string) map[string]string {
		return map[string]string{"accept": "application/json", "certifier-version": certifierAPIVersion}
	}

	return &certifierProxy{forward: forward, baseURL: certifierBaseURL}
}

func (p *certifierProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "Certifier")
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": p.baseURL, "apiKey": apiKey})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Certifier Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return p.forward.Proxy(ctx, req)
}
