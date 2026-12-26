package knowledge

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const embaseAPIBaseURL = "https://api.elsevier.com/content/embase"

type embaseCredential struct {
	APIKey           string `json:"apiKey"`
	InstitutionToken string `json:"institutionToken"`
}

type embaseExecutor struct {
	client  *http.Client
	baseURL string
}

func NewEmbaseExecutor() *embaseExecutor {
	return &embaseExecutor{client: http.DefaultClient, baseURL: embaseAPIBaseURL}
}

func (e *embaseExecutor) resolveCredential(credentials string) (embaseCredential, error) {
	var credential embaseCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return embaseCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Embase Connection credential must be JSON with an apiKey.")
	}
	credential.APIKey = strings.TrimSpace(credential.APIKey)
	credential.InstitutionToken = strings.TrimSpace(credential.InstitutionToken)
	if credential.APIKey == "" {
		return embaseCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Embase Connection credential needs an apiKey.")
	}

	return credential, nil
}

func embaseRedact(err error, credential embaseCredential) error {
	return providers.ProviderRedactError(providers.ProviderRedactError(err, credential.InstitutionToken), credential.APIKey)
}

func embaseQuota(header http.Header) map[string]any {
	quota := map[string]any{"limit": nil, "remaining": nil, "resetAt": nil}
	if value, err := strconv.Atoi(header.Get("x-ratelimit-limit")); err == nil {
		quota["limit"] = value
	}
	if value, err := strconv.Atoi(header.Get("x-ratelimit-remaining")); err == nil {
		quota["remaining"] = value
	}
	if epoch, err := strconv.ParseInt(header.Get("x-ratelimit-reset"), 10, 64); err == nil {
		quota["resetAt"] = time.Unix(epoch, 0).UTC().Format(time.RFC3339)
	}

	return quota
}

func (e *embaseExecutor) request(ctx context.Context, credential embaseCredential, path string, query url.Values) (map[string]any, map[string]any, error) {
	endpoint := e.baseURL + path
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}
	headers := map[string]string{"x-els-apikey": credential.APIKey}
	if credential.InstitutionToken != "" {
		headers["x-els-insttoken"] = credential.InstitutionToken
	}
	var responseHeader http.Header
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet, URL: endpoint, Headers: headers, ResponseHeader: &responseHeader,
	})
	if err != nil {
		return nil, nil, embaseRedact(err, credential)
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderJSONErrorMessage(raw, "message", "statusText", "error-message", "error", "detail")
		if message == "" {
			message = strings.TrimSpace(string(raw))
		}
		return nil, nil, embaseRedact(providers.ProviderStatusError(status, message), credential)
	}
	payload, err := providers.ProviderJSONObject(raw, "Embase")
	if err != nil {
		return nil, nil, embaseRedact(err, credential)
	}

	return payload, embaseQuota(responseHeader), nil
}

func embaseResultRecords(value any) ([]any, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Embase response is missing the expected results array.")
	}
	for _, item := range items {
		if _, ok := item.(map[string]any); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Embase results contain a non-object item.")
		}
	}

	return items, nil
}

func (e *embaseExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	credential, err := e.resolveCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	input := req.Input

	switch req.ActionID {
	case "embase.search_articles":
		queryText := providers.ProviderOptionalString(input, "query")
		alertID := providers.ProviderOptionalString(input, "alertId")
		if (queryText != "") == (alertID != "") {
			return nil, contract.Errorf(contract.ErrInvalidInput, "exactly one of query or alertId is required.")
		}
		params := url.Values{}
		for name, param := range map[string]string{"query": "query", "alertId": "alertid", "start": "start", "count": "count", "sort": "sort"} {
			if value := providers.ProviderOptionalString(input, name); value != "" {
				params.Set(param, value)
			}
		}
		payload, quota, err := e.request(ctx, credential, "/article", params)
		if err != nil {
			return nil, err
		}
		header, _ := payload["header"].(map[string]any)
		var totalResults any
		if header != nil {
			totalResults = header["hits"]
		}
		entries, err := embaseResultRecords(payload["results"])
		if err != nil {
			return nil, err
		}

		return map[string]any{
			"totalResults": totalResults, "entries": entries, "quota": quota, "raw": payload,
		}, nil
	case "embase.get_article":
		identifierType, err := providers.ProviderInputString(input, "identifierType")
		if err != nil {
			return nil, err
		}
		identifier, err := providers.ProviderInputString(input, "identifier")
		if err != nil {
			return nil, err
		}
		payload, quota, err := e.request(ctx, credential, "/article/"+providers.JSEncode(identifierType)+"/"+providers.JSEncode(identifier), nil)
		if err != nil {
			return nil, err
		}
		records, err := embaseResultRecords(payload["results"])
		if err != nil || len(records) == 0 {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Embase response is missing the expected results record.")
		}

		return map[string]any{"record": records[0], "quota": quota, "raw": payload}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Unknown Embase action %q.", req.ActionID)
	}
}

type embaseProxy struct {
	forward *providers.HTTPProxyExecutor
	baseURL string
}

func NewEmbaseProxy() *embaseProxy {
	return &embaseProxy{
		forward: &providers.HTTPProxyExecutor{MaxResponseBytes: contract.DefaultProxyMaxResponseBytes},
		baseURL: embaseAPIBaseURL,
	}
}

func (p *embaseProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	credential, err := (&embaseExecutor{}).resolveCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	forward := *p.forward
	forward.Authorize = nil
	forward.Headers = func(string) map[string]string {
		headers := map[string]string{"accept": "application/json", "x-els-apikey": credential.APIKey}
		if credential.InstitutionToken != "" {
			headers["x-els-insttoken"] = credential.InstitutionToken
		}
		return headers
	}
	raw, _ := json.Marshal(map[string]string{"baseUrl": p.baseURL, "apiKey": credential.APIKey})
	req.Credentials = string(raw)
	response, err := forward.Proxy(ctx, req)
	if err != nil {
		return nil, embaseRedact(err, credential)
	}
	body := providers.ProviderRedactKey(string(response.Body), credential.InstitutionToken)
	response.Body = []byte(providers.ProviderRedactKey(body, credential.APIKey))

	return response, nil
}
