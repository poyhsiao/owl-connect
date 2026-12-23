package productivity

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const breezeAPIPathPrefix = "/api"

var breezeSubdomainPattern = regexp.MustCompile(`^[a-z0-9-]+$`)

type breezeCredential struct {
	APIKey    string `json:"apiKey"`
	Subdomain string `json:"subdomain"`
	BaseURL   string `json:"baseUrl"`
}

// breezeExecutor implements the Breeze church management read actions.
type breezeExecutor struct {
	client  *http.Client
	baseURL string
}

func NewBreezeExecutor() *breezeExecutor {
	return &breezeExecutor{client: http.DefaultClient}
}

func (e *breezeExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Breeze", providers.APIKeyHeader("Api-key", ""))
	if err != nil {
		return nil, err
	}
	credential, err := breezeReadCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	baseURL, _, err := breezeResolveBaseURL(credential, req.Input["subdomain"])
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "breeze.list_people":
		query := url.Values{}
		breezeSetDetails(query, req.Input["details"])
		for inputKey, queryKey := range map[string]string{"limit": "limit", "offset": "offset"} {
			value, ok, err := providers.ProviderOptionalInt(req.Input, inputKey)
			if err != nil {
				return nil, err
			}
			if ok {
				query.Set(queryKey, strconv.Itoa(value))
			}
		}
		if filter, ok := req.Input["filter_json"].(map[string]any); ok && len(filter) > 0 {
			encoded, err := json.Marshal(filter)
			if err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "filter_json must be a JSON object.")
			}
			query.Set("filter_json", string(encoded))
		}
		people, err := e.requestArray(ctx, auth, secret, baseURL, "/people", query, false)
		if err != nil {
			return nil, err
		}
		return map[string]any{"people": people}, nil
	case "breeze.get_person":
		personID, err := breezePositiveInt(req.Input, "person_id")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		breezeSetDetails(query, req.Input["details"])
		person, err := e.requestObject(ctx, auth, secret, baseURL, "/people/"+strconv.Itoa(personID), query, false)
		if err != nil {
			return nil, err
		}
		return map[string]any{"person": person}, nil
	case "breeze.list_profile_fields":
		sections, err := e.requestArray(ctx, auth, secret, baseURL, "/profile", nil, false)
		if err != nil {
			return nil, err
		}
		return map[string]any{"sections": sections}, nil
	case "breeze.list_tags":
		query := url.Values{}
		folderID, ok, err := providers.ProviderOptionalInt(req.Input, "folder_id")
		if err != nil {
			return nil, err
		}
		if ok {
			query.Set("folder_id", strconv.Itoa(folderID))
		}
		tags, err := e.requestArray(ctx, auth, secret, baseURL, "/tags/list_tags", query, false)
		if err != nil {
			return nil, err
		}
		return map[string]any{"tags": tags}, nil
	case "breeze.list_tag_folders":
		folders, err := e.requestArray(ctx, auth, secret, baseURL, "/tags/list_folders", nil, false)
		if err != nil {
			return nil, err
		}
		return map[string]any{"folders": folders}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

// QueryIdentity reads the profile sections to prove the API key and subdomain.
func (e *breezeExecutor) QueryIdentity(ctx context.Context, credentialValue string) (string, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(credentialValue, "Breeze", providers.APIKeyHeader("Api-key", ""))
	if err != nil {
		return "", err
	}
	credential, err := breezeReadCredential(credentialValue)
	if err != nil {
		return "", err
	}
	baseURL, subdomain, err := breezeResolveBaseURL(credential, nil)
	if err != nil {
		return "", err
	}
	if _, err := e.requestArray(ctx, auth, secret, baseURL, "/profile", nil, true); err != nil {
		return "", err
	}

	return "breeze:" + subdomain, nil
}

func (e *breezeExecutor) requestArray(
	ctx context.Context,
	auth providers.APIKeyAuth,
	secret, baseURL, path string,
	query url.Values,
	validate bool,
) ([]any, error) {
	payload, err := e.request(ctx, auth, secret, baseURL, path, query, validate)
	if err != nil {
		return nil, err
	}
	items, ok := payload.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Breeze response must be an array.")
	}
	records := make([]any, 0, len(items))
	for index, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Breeze response item at index %d must be an object.", index)
		}
		records = append(records, record)
	}

	return records, nil
}

func (e *breezeExecutor) requestObject(
	ctx context.Context,
	auth providers.APIKeyAuth,
	secret, baseURL, path string,
	query url.Values,
	validate bool,
) (map[string]any, error) {
	payload, err := e.request(ctx, auth, secret, baseURL, path, query, validate)
	if err != nil {
		return nil, err
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Breeze response must be an object.")
	}

	return record, nil
}

func (e *breezeExecutor) request(
	ctx context.Context,
	auth providers.APIKeyAuth,
	secret, baseURL, path string,
	query url.Values,
	validate bool,
) (any, error) {
	if e.baseURL != "" {
		baseURL = e.baseURL
	}
	target := strings.TrimRight(baseURL, "/") + breezeAPIPathPrefix + path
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
	var payload any
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &payload); err != nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Breeze returned invalid JSON.")
		}
	}
	if status < 200 || status >= 300 {
		return nil, breezeStatusError(status, payload, validate)
	}

	return payload, nil
}

func breezeStatusError(status int, payload any, validate bool) error {
	message := breezeErrorMessage(payload)
	if message == "" {
		message = fmt.Sprintf("Breeze request failed with %d", status)
	}
	switch {
	case status == http.StatusTooManyRequests:
		return providers.ProviderStatusError(status, message)
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		if validate {
			return contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
		}
		return providers.ProviderStatusError(status, message)
	default:
		return providers.ProviderStatusError(status, message)
	}
}

func breezeErrorMessage(payload any) string {
	if text, ok := payload.(string); ok {
		return strings.TrimSpace(text)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"message", "error", "errors"} {
		if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text)
		}
	}

	return ""
}

func breezeReadCredential(credentials string) (breezeCredential, error) {
	var credential breezeCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return breezeCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Breeze Connection credential must be JSON with an apiKey.")
	}

	return credential, nil
}

func breezeResolveBaseURL(credential breezeCredential, override any) (string, string, error) {
	if inputSubdomain, ok := override.(string); ok && strings.TrimSpace(inputSubdomain) != "" {
		subdomain, err := breezeNormalizeSubdomain(inputSubdomain)
		if err != nil {
			return "", "", contract.Errorf(contract.ErrInvalidInput, "%s", err.Error())
		}
		return breezeBuildBaseURL(subdomain), subdomain, nil
	}
	subdomain, err := breezeNormalizeSubdomain(credential.Subdomain)
	if err != nil {
		return "", "", err
	}
	if baseURL := breezeNormalizeBaseURL(credential.BaseURL); baseURL != "" {
		return baseURL, subdomain, nil
	}

	return breezeBuildBaseURL(subdomain), subdomain, nil
}

func breezeBuildBaseURL(subdomain string) string {
	return "https://" + subdomain + ".breezechms.com"
}

func breezeNormalizeBaseURL(value string) string {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return ""
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Scheme != "https" || !strings.HasSuffix(parsed.Hostname(), ".breezechms.com") {
		return ""
	}

	return parsed.Scheme + "://" + parsed.Hostname()
}

func breezeNormalizeSubdomain(value string) (string, error) {
	candidate := strings.TrimSpace(value)
	if candidate == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Breeze Connection needs a subdomain.")
	}
	if strings.HasPrefix(candidate, "http://") || strings.HasPrefix(candidate, "https://") {
		parsed, err := url.Parse(candidate)
		if err != nil {
			return "", contract.Errorf(contract.ErrCredentialInvalid, "The Breeze Connection subdomain must be a valid Breeze subdomain.")
		}
		candidate = parsed.Hostname()
	}
	candidate = strings.ToLower(strings.TrimRight(candidate, "/"))
	candidate = strings.TrimSuffix(candidate, ".breezechms.com")
	if candidate == "" || !breezeSubdomainPattern.MatchString(candidate) {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Breeze Connection subdomain must be a valid Breeze subdomain.")
	}

	return candidate, nil
}

func breezeSetDetails(query url.Values, value any) {
	if details, ok := value.(bool); ok {
		if details {
			query.Set("details", "1")
		} else {
			query.Set("details", "0")
		}
	}
}

func breezePositiveInt(input map[string]any, name string) (int, error) {
	value, ok, err := providers.ProviderOptionalInt(input, name)
	if err != nil {
		return 0, err
	}
	if !ok || value <= 0 {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", name)
	}

	return value, nil
}

type breezeProxy struct {
	forward *providers.HTTPProxyExecutor
}

func NewBreezeProxy() *breezeProxy {
	return &breezeProxy{forward: &providers.HTTPProxyExecutor{
		MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
		Authorize: func(apiKey string) (string, string) {
			return "Api-key", apiKey
		},
		Headers: func(string) map[string]string {
			return map[string]string{"accept": "application/json"}
		},
	}}
}

func (p *breezeProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	credential, err := breezeReadCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	baseURL, _, err := breezeResolveBaseURL(credential, nil)
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": baseURL, "apiKey": credential.APIKey})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Breeze Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)
	response, err := p.forward.Proxy(ctx, req)
	if err != nil {
		return nil, providers.ProviderRedactError(err, credential.APIKey)
	}

	return response, nil
}
