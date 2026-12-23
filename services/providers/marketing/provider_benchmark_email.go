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

type benchmarkEmailCredential struct {
	BaseURL string `json:"baseUrl"`
}

// benchmarkEmailExecutor implements the Benchmark Email contact list actions
// against the account's regional XMLAPI base URL.
type benchmarkEmailExecutor struct {
	client              *http.Client
	AllowPrivateNetwork bool
}

func NewBenchmarkEmailExecutor() *benchmarkEmailExecutor {
	return &benchmarkEmailExecutor{client: http.DefaultClient, AllowPrivateNetwork: providers.AllowPrivateNetwork()}
}

func (e *benchmarkEmailExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "benchmark_email.get_account_summary", "benchmark_email.get_contacts_in_list",
		"benchmark_email.get_contact_details", "benchmark_email.get_contact_list_summary":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Benchmark Email", providers.APIKeyQuery("token"))
	if err != nil {
		return nil, err
	}
	baseURL, err := e.baseURL(req.Credentials)
	if err != nil {
		return nil, err
	}

	query := url.Values{}
	query.Set("token", auth.QueryValue)
	query.Set("output", "json")
	switch req.ActionID {
	case "benchmark_email.get_account_summary":
		query.Set("method", "clientGetPlanInfo")
	case "benchmark_email.get_contacts_in_list":
		listID, err := providers.ProviderInputString(req.Input, "list_id")
		if err != nil {
			return nil, err
		}
		query.Set("method", "listGetFilteredContacts")
		query.Set("listID", listID)
		benchmarkEmailMappedQuery(query, req.Input, map[string]string{
			"language": "language", "filter": "filter", "order_by": "orderBy",
			"sort_order": "sortOrder", "search_type": "searchType",
			"search_field": "searchField", "search_filter": "searchFilter",
		})
		for inputName, queryName := range map[string]string{"page_size": "pageSize", "page_number": "pageNumber"} {
			value, ok, err := providers.ProviderOptionalInt(req.Input, inputName)
			if err != nil {
				return nil, err
			}
			if ok {
				query.Set(queryName, strconv.Itoa(value))
			}
		}
	case "benchmark_email.get_contact_details":
		listID, err := providers.ProviderInputString(req.Input, "list_id")
		if err != nil {
			return nil, err
		}
		email, err := providers.ProviderInputString(req.Input, "email")
		if err != nil {
			return nil, err
		}
		query.Set("method", "listGetContactDetails")
		query.Set("listID", listID)
		query.Set("email", email)
	default: // benchmark_email.get_contact_list_summary
		listID, err := providers.ProviderInputString(req.Input, "list_id")
		if err != nil {
			return nil, err
		}
		query.Set("method", "listGet")
		query.Set("listID", listID)
	}

	target := baseURL
	if encoded := query.Encode(); encoded != "" {
		separator := "?"
		if strings.Contains(target, "?") {
			separator = "&"
		}
		target += separator + encoded
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet,
		URL:    target,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	payload, parseErr := benchmarkEmailPayload(raw)
	if parseErr != nil {
		return nil, parseErr
	}
	if status < 200 || status >= 300 {
		return nil, benchmarkEmailStatusError(status, providers.ProviderRedactKey(benchmarkEmailErrorMessage(payload), secret))
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Benchmark Email returned a non-object JSON response.")
	}
	if statusText, _ := record["Status"].(string); statusText == "-1" {
		upstreamStatus := status
		if upstreamStatus < 400 {
			upstreamStatus = http.StatusBadRequest
		}
		return nil, benchmarkEmailStatusError(upstreamStatus, providers.ProviderRedactKey(benchmarkEmailErrorMessage(payload), secret))
	}

	return record, nil
}

func (e *benchmarkEmailExecutor) baseURL(credentials string) (string, error) {
	var credential benchmarkEmailCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Benchmark Email Connection credential must be JSON with a baseUrl.")
	}

	return e.normalizeBaseURL(credential.BaseURL)
}

func (e *benchmarkEmailExecutor) normalizeBaseURL(value string) (string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "baseUrl is required.")
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "baseUrl must be an absolute URL.")
	}
	if parsed.Scheme != "https" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "baseUrl must use https.")
	}
	if !e.AllowPrivateNetwork {
		if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
			return "", contract.Errorf(contract.ErrCredentialInvalid, "baseUrl must not target a private address.")
		}
	}
	parsed.RawQuery = ""
	parsed.Fragment = ""
	parsed.Path = strings.TrimRight(parsed.Path, "/")

	return strings.TrimRight(parsed.String(), "/"), nil
}

func benchmarkEmailMappedQuery(query url.Values, input map[string]any, mapping map[string]string) {
	for inputName, queryName := range mapping {
		if value := providers.ProviderOptionalString(input, inputName); value != "" {
			query.Set(queryName, value)
		}
	}
}

func benchmarkEmailPayload(raw []byte) (any, error) {
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Benchmark Email returned invalid JSON.")
	}

	return payload, nil
}

func benchmarkEmailErrorMessage(payload any) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	record, _ := payload.(map[string]any)
	for _, name := range []string{"error", "message", "Message", "Error", "StatusText", "ErrorMessage"} {
		if text, ok := record[name].(string); ok && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text)
		}
	}

	return ""
}

func benchmarkEmailStatusError(status int, message string) error {
	if strings.TrimSpace(message) == "" {
		message = "Benchmark Email request failed with status " + strconv.Itoa(status)
	}
	if status >= 400 && status < 500 && status != http.StatusTooManyRequests &&
		status != http.StatusUnauthorized && status != http.StatusForbidden {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}

	return providers.ProviderStatusError(status, message)
}

// benchmarkEmailProxy forwards caller requests to the account's Benchmark
// Email base URL with the token and JSON output query parameters.
type benchmarkEmailProxy struct {
	forward  *providers.HTTPProxyExecutor
	executor *benchmarkEmailExecutor
}

func NewBenchmarkEmailProxy() *benchmarkEmailProxy {
	return &benchmarkEmailProxy{
		forward:  &providers.HTTPProxyExecutor{MaxResponseBytes: contract.DefaultProxyMaxResponseBytes},
		executor: NewBenchmarkEmailExecutor(),
	}
}

func (p *benchmarkEmailProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "Benchmark Email")
	if err != nil {
		return nil, err
	}
	baseURL, err := p.executor.baseURL(req.Credentials)
	if err != nil {
		return nil, err
	}
	query := url.Values{}
	for name, values := range req.Query {
		for _, value := range values {
			query.Add(name, value)
		}
	}
	query.Set("token", apiKey)
	query.Set("output", "json")
	req.Query = query
	forwarded, err := json.Marshal(map[string]string{"baseUrl": baseURL})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Benchmark Email Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	response, err := p.forward.Proxy(ctx, req)
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}

	return response, nil
}
