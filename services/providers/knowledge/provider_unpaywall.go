package knowledge

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const unpaywallAPIBaseURL = "https://api.unpaywall.org/v2"

var unpaywallDOIPrefix = regexp.MustCompile(`(?i)^https?://doi\.org/`)

type unpaywallCredential struct {
	Email string `json:"email"`
}

// unpaywallExecutor implements the Unpaywall DOI and article search actions,
// the email identity query, and the Unpaywall proxy.
type unpaywallExecutor struct {
	client *http.Client
	apiURL string
}

func NewUnpaywallExecutor() *unpaywallExecutor {
	return &unpaywallExecutor{client: http.DefaultClient, apiURL: unpaywallAPIBaseURL}
}

func (e *unpaywallExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	credential, err := readUnpaywallCredential(req.Credentials)
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "unpaywall.get_doi":
		doi, err := providers.ProviderInputString(req.Input, "doi")
		if err != nil {
			return nil, err
		}
		doi = unpaywallDOIPrefix.ReplaceAllString(doi, "")
		payload, err := e.request(ctx, credential, "/"+url.PathEscape(doi), nil, false)
		if err != nil {
			return nil, err
		}
		return map[string]any{"record": payload}, nil
	case "unpaywall.search_articles":
		query, err := providers.ProviderInputString(req.Input, "query")
		if err != nil {
			return nil, err
		}
		page := 1
		if number, ok := req.Input["page"].(float64); ok {
			page = int(number)
		}
		params := url.Values{"query": {query}, "page": {strconv.Itoa(page)}}
		if isOa, ok := req.Input["isOa"].(bool); ok {
			params.Set("is_oa", strconv.FormatBool(isOa))
		}
		payload, err := e.request(ctx, credential, "/search", params, false)
		if err != nil {
			return nil, err
		}
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Unpaywall search response is invalid")
		}
		results, resultsOK := record["results"].([]any)
		elapsed, elapsedOK := record["elapsed_seconds"].(float64)
		if !resultsOK || !elapsedOK {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Unpaywall search response is invalid")
		}
		return map[string]any{"page": page, "elapsedSeconds": elapsed, "results": results}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

// QueryIdentity resolves a known DOI to prove the contact email works.
func (e *unpaywallExecutor) QueryIdentity(ctx context.Context, credential string) (string, error) {
	parsed, err := readUnpaywallCredential(credential)
	if err != nil {
		return "", err
	}
	if _, err := e.request(ctx, parsed, "/10.1038%2Fnature12373", nil, true); err != nil {
		return "", err
	}

	return parsed.Email, nil
}

func readUnpaywallCredential(credentials string) (unpaywallCredential, error) {
	if strings.TrimSpace(credentials) == "" {
		return unpaywallCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Unpaywall Connection credential is required.")
	}
	var credential unpaywallCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return unpaywallCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Unpaywall Connection credential must be a JSON object.")
	}
	credential.Email = strings.TrimSpace(credential.Email)
	if credential.Email == "" {
		return unpaywallCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "email is required")
	}
	if !strings.Contains(credential.Email, "@") {
		return unpaywallCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "email must be a valid email address")
	}

	return credential, nil
}

func (e *unpaywallExecutor) request(ctx context.Context, credential unpaywallCredential, path string, query url.Values, validate bool) (any, error) {
	target, err := url.Parse(e.apiURL + path)
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Unpaywall API URL is invalid")
	}
	values := target.Query()
	values.Set("email", credential.Email)
	for key, list := range query {
		for _, value := range list {
			values.Set(key, value)
		}
	}
	target.RawQuery = values.Encode()
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target.String(),
		Headers: map[string]string{"accept": "application/json"},
	})
	if err != nil {
		return nil, err
	}
	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		payload = string(raw)
	}
	if status < 200 || status >= 300 {
		message := "Unpaywall request failed"
		if text, ok := payload.(string); ok && text != "" {
			message = text
		}
		if status == http.StatusTooManyRequests {
			return nil, &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
		}
		if status < 500 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s", message)
		}
		return nil, providers.ProviderStatusError(http.StatusBadGateway, message)
	}

	return payload, nil
}

// unpaywallProxy forwards caller requests to the Unpaywall API with the contact
// email, reusing the bounded generic proxy.
type unpaywallProxy struct {
	executor *unpaywallExecutor
	forward  *providers.HTTPProxyExecutor
}

func NewUnpaywallProxy() *unpaywallProxy {
	return &unpaywallProxy{
		executor: NewUnpaywallExecutor(),
		forward:  &providers.HTTPProxyExecutor{MaxResponseBytes: contract.DefaultProxyMaxResponseBytes},
	}
}

func (p *unpaywallProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	credential, err := readUnpaywallCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	query := url.Values{}
	for name, values := range req.Query {
		for _, value := range values {
			query.Add(name, value)
		}
	}
	query.Set("email", credential.Email)
	req.Query = query
	forwarded, err := json.Marshal(map[string]string{"baseUrl": p.executor.apiURL})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Unpaywall Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return p.forward.Proxy(ctx, req)
}
