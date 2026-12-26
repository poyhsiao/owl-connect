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

const elevioAPIBaseURL = "https://api.elev.io/v1"

type elevioCredential struct {
	APIKey string `json:"apiKey"`
	JWT    string `json:"jwt"`
}

type elevioExecutor struct {
	client  *http.Client
	baseURL string
}

func NewElevioExecutor() *elevioExecutor {
	return &elevioExecutor{client: http.DefaultClient, baseURL: elevioAPIBaseURL}
}

func (e *elevioExecutor) resolveCredential(credentials string) (elevioCredential, error) {
	var credential elevioCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return elevioCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Elevio Connection credential must be JSON with an apiKey and jwt.")
	}
	credential.APIKey = strings.TrimSpace(credential.APIKey)
	credential.JWT = strings.TrimSpace(credential.JWT)
	if credential.APIKey == "" || credential.JWT == "" {
		return elevioCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Elevio Connection credential needs an apiKey and jwt.")
	}

	return credential, nil
}

func (e *elevioExecutor) redact(err error, credential elevioCredential) error {
	err = providers.ProviderRedactError(err, credential.JWT)

	return providers.ProviderRedactError(err, credential.APIKey)
}

func (e *elevioExecutor) request(ctx context.Context, credential elevioCredential, path string, query url.Values) (any, error) {
	endpoint := e.baseURL + path
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet,
		URL:    endpoint,
		Headers: map[string]string{
			"x-api-key":     credential.APIKey,
			"authorization": "Bearer " + credential.JWT,
		},
	})
	if err != nil {
		return nil, e.redact(err, credential)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		payload = strings.TrimSpace(string(raw))
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderJSONErrorMessage(raw, "message", "error_description", "error")
		if message == "" {
			message = strings.TrimSpace(string(raw))
		}
		return nil, e.redact(providers.ProviderStatusError(status, message), credential)
	}

	return payload, nil
}

func elevioQuery(input map[string]any, mapping map[string]string) (url.Values, error) {
	query := url.Values{}
	for name, param := range mapping {
		value, ok := input[name]
		if !ok || value == nil || value == "" {
			continue
		}
		if items, isList := value.([]any); isList {
			for _, item := range items {
				text, ok := item.(string)
				if !ok || text == "" {
					return nil, contract.Errorf(contract.ErrInvalidInput, "%s must contain non-empty strings.", name)
				}
				query.Add(param, text)
			}
			continue
		}
		query.Set(param, fmt.Sprint(value))
	}

	return query, nil
}

func (e *elevioExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	credential, err := e.resolveCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	input := req.Input

	var path string
	var query url.Values
	switch req.ActionID {
	case "elevio.list_categories":
		path = "/categories"
	case "elevio.get_category":
		id, err := providers.ProviderRequiredInt(input, "id")
		if err != nil {
			return nil, err
		}
		path = "/categories/" + strconv.Itoa(id)
	case "elevio.list_articles":
		path = "/articles"
		query, err = elevioQuery(input, map[string]string{
			"page": "page", "pageSize": "page_size", "status": "status",
			"fromCreatedAt": "from_created_at", "toCreatedAt": "to_created_at",
			"fromPublishedAt": "from_published_at", "toPublishedAt": "to_published_at",
			"tags": "tag[]",
		})
		if err != nil {
			return nil, err
		}
	case "elevio.get_article":
		id, err := providers.ProviderRequiredInt(input, "id")
		if err != nil {
			return nil, err
		}
		path = "/articles/" + strconv.Itoa(id)
	case "elevio.search_articles":
		languageCode, err := providers.ProviderInputString(input, "languageCode")
		if err != nil {
			return nil, err
		}
		path = "/search/" + providers.JSEncode(languageCode)
		query, err = elevioQuery(input, map[string]string{
			"query": "query", "page": "page", "rows": "rows", "tags": "tag[]",
			"userEmail": "user_email", "groups": "group", "hash": "hash", "url": "url",
		})
		if err != nil {
			return nil, err
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Unknown Elevio action %q.", req.ActionID)
	}

	payload, err := e.request(ctx, credential, path, query)
	if err != nil {
		return nil, err
	}
	if req.ActionID == "elevio.search_articles" {
		return payload, nil
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Elevio response is not a JSON object.")
	}
	switch req.ActionID {
	case "elevio.list_categories":
		items, ok := record["categories"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Elevio response is missing categories.")
		}

		return map[string]any{"categories": items}, nil
	case "elevio.get_category":
		item, ok := record["category"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Elevio response is missing category.")
		}

		return map[string]any{"category": item}, nil
	case "elevio.get_article":
		item, ok := record["article"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Elevio response is missing article.")
		}

		return map[string]any{"article": item}, nil
	case "elevio.list_articles":
		items, ok := record["articles"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Elevio response is missing articles.")
		}
		result := map[string]any{"articles": items}
		for _, field := range []string{"page_number", "page_size", "total_pages", "total_entries"} {
			if value, ok := record[field]; ok {
				result[field] = value
			}
		}

		return result, nil
	}

	return payload, nil
}

type elevioProxy struct {
	forward *providers.HTTPProxyExecutor
	baseURL string
}

func NewElevioProxy() *elevioProxy {
	return &elevioProxy{
		forward: &providers.HTTPProxyExecutor{MaxResponseBytes: contract.DefaultProxyMaxResponseBytes},
		baseURL: elevioAPIBaseURL,
	}
}

func (p *elevioProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	credential, err := (&elevioExecutor{}).resolveCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	forward := *p.forward
	forward.Authorize = nil
	forward.Headers = func(string) map[string]string {
		return map[string]string{
			"x-api-key":     credential.APIKey,
			"authorization": "Bearer " + credential.JWT,
		}
	}
	raw, _ := json.Marshal(map[string]string{"baseUrl": p.baseURL, "apiKey": credential.APIKey})
	req.Credentials = string(raw)
	response, err := forward.Proxy(ctx, req)
	if err != nil {
		return nil, providers.ProviderRedactError(providers.ProviderRedactError(err, credential.JWT), credential.APIKey)
	}
	body := providers.ProviderRedactKey(string(response.Body), credential.JWT)
	response.Body = []byte(providers.ProviderRedactKey(body, credential.APIKey))

	return response, nil
}
