package security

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

var certnRegionBaseURLs = map[string]string{
	"ca":      "https://api.ca.certn.co",
	"uk":      "https://api.uk.certn.co",
	"au":      "https://api.au.certn.co",
	"sandbox": "https://api.sandbox.certn.co",
}

const certnValidationPath = "/api/public/cases/"

var certnProxyReadPrefixes = []string{
	"/api/public/cases/",
	"/api/public/users/",
	"/api/public/groups/",
	"/api/public/packages/",
	"/api/public/events/",
	"/api/public/tags/",
	"/api/public/questionnaires/",
}

type certnCredential struct {
	APIKey string `json:"apiKey"`
	Region string `json:"region"`
}

// certnExecutor implements the Certn case, user, group, package, event, tag
// and questionnaire read actions.
type certnExecutor struct {
	client *http.Client
	// baseURL overrides the region endpoint in tests.
	baseURL string
}

func NewCertnExecutor() *certnExecutor {
	return &certnExecutor{client: http.DefaultClient}
}

func (e *certnExecutor) regionBaseURL(region string) string {
	return certnRegionBaseURL(region, e.baseURL)
}

func certnRegionBaseURL(region, override string) string {
	if override != "" {
		return override
	}

	return certnRegionBaseURLs[region]
}

func (e *certnExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	credential, err := readCertnCredential(req.Credentials)
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "certn.list_cases":
		query := certnPaginationQuery(req.Input)
		certnSetParam(query, "email_address", req.Input["emailAddress"])
		certnSetRepeated(query, "group", req.Input["groupIds"])
		certnSetRepeated(query, "overall_status", req.Input["overallStatuses"])
		certnSetRepeated(query, "tag", req.Input["tags"])
		certnSetRepeated(query, "check_type", req.Input["checkTypes"])

		return e.list(ctx, credential, "/api/public/cases/", query, "cases")
	case "certn.get_case":
		return e.get(ctx, credential, "/api/public/cases/", "case", req.Input)
	case "certn.list_users":
		query := certnPaginationQuery(req.Input)
		certnSetParam(query, "email", req.Input["email"])
		certnSetParam(query, "full_name", req.Input["fullName"])
		certnSetRepeated(query, "group", req.Input["groupIds"])
		certnSetParam(query, "id", req.Input["id"])
		certnSetParam(query, "is_active", req.Input["isActive"])
		certnSetRepeated(query, "role", req.Input["roles"])

		return e.list(ctx, credential, "/api/public/users/", query, "users")
	case "certn.get_user":
		return e.get(ctx, credential, "/api/public/users/", "user", req.Input)
	case "certn.list_groups":
		query := certnPaginationQuery(req.Input)
		certnSetParam(query, "id", req.Input["id"])
		certnSetParam(query, "is_active", req.Input["isActive"])
		certnSetParam(query, "name", req.Input["name"])
		certnSetParam(query, "parent_id", req.Input["parentId"])

		return e.list(ctx, credential, "/api/public/groups/", query, "groups")
	case "certn.get_group":
		return e.get(ctx, credential, "/api/public/groups/", "group", req.Input)
	case "certn.list_packages":
		query := certnPaginationQuery(req.Input)
		certnSetParam(query, "is_active", req.Input["isActive"])
		certnSetRepeated(query, "permissible_purposes", req.Input["permissiblePurposes"])

		return e.list(ctx, credential, "/api/public/packages/", query, "packages")
	case "certn.list_events":
		query := url.Values{}
		certnSetParam(query, "page", req.Input["page"])
		certnSetParam(query, "last_processed_event_id", req.Input["lastProcessedEventId"])

		return e.list(ctx, credential, "/api/public/events/", query, "events")
	case "certn.list_tags":
		query := certnPaginationQuery(req.Input)
		certnSetParam(query, "id", req.Input["id"])
		certnSetParam(query, "is_active", req.Input["isActive"])
		certnSetParam(query, "name", req.Input["name"])

		return e.list(ctx, credential, "/api/public/tags/", query, "tags")
	case "certn.list_questionnaires":
		return e.list(ctx, credential, "/api/public/questionnaires/", certnPaginationQuery(req.Input), "questionnaires")
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

// QueryIdentity lists one case to prove the API key and region work.
func (e *certnExecutor) QueryIdentity(ctx context.Context, credentials string) (string, error) {
	credential, err := readCertnCredential(credentials)
	if err != nil {
		return "", err
	}
	query := url.Values{"page": {"1"}, "page_size": {"1"}}
	payload, status, err := e.call(ctx, credential, certnValidationPath, query)
	if err != nil {
		return "", err
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "%s", providers.ProviderRedactKey(certnErrorMessage(payload, status), credential.APIKey))
	}
	if status < 200 || status >= 300 {
		return "", providers.ProviderStatusError(certnWireStatus(status), providers.ProviderRedactKey(certnErrorMessage(payload, status), credential.APIKey))
	}

	return "certn:" + credential.Region, nil
}

func readCertnCredential(credentials string) (certnCredential, error) {
	_, apiKey, err := providers.ResolveAPIKeySecret(credentials, "Certn", providers.APIKeyHeader("Authorization", "Api-Key "))
	if err != nil {
		return certnCredential{}, err
	}
	var stored struct {
		Region string `json:"region"`
	}
	if err := json.Unmarshal([]byte(credentials), &stored); err != nil {
		return certnCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Certn Connection credential must be a JSON object.")
	}
	region := strings.ToLower(strings.TrimSpace(stored.Region))
	if _, ok := certnRegionBaseURLs[region]; !ok {
		return certnCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "region must be one of ca, uk, au, or sandbox")
	}

	return certnCredential{APIKey: apiKey, Region: region}, nil
}

func (e *certnExecutor) get(ctx context.Context, credential certnCredential, path, field string, input map[string]any) (any, error) {
	id, err := providers.ProviderInputString(input, "id")
	if err != nil {
		return nil, err
	}
	payload, err := e.request(ctx, credential, path+url.PathEscape(strings.TrimSpace(id))+"/", nil)
	if err != nil {
		return nil, err
	}

	return map[string]any{field: certnObjectOrNil(payload)}, nil
}

func (e *certnExecutor) list(ctx context.Context, credential certnCredential, path string, query url.Values, field string) (any, error) {
	payload, err := e.request(ctx, credential, path, query)
	if err != nil {
		return nil, err
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Certn paginated response must be an object.")
	}
	results, ok := record["results"].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Certn paginated response results must be an array.")
	}

	return map[string]any{field: results, "pagination": certnPagination(record)}, nil
}

func (e *certnExecutor) request(ctx context.Context, credential certnCredential, path string, query url.Values) (any, error) {
	payload, status, err := e.call(ctx, credential, path, query)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderRedactKey(certnErrorMessage(payload, status), credential.APIKey)
		return nil, providers.ProviderStatusError(certnWireStatus(status), message)
	}

	return payload, nil
}

func (e *certnExecutor) call(ctx context.Context, credential certnCredential, path string, query url.Values) (any, int, error) {
	target := e.regionBaseURL(credential.Region) + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"authorization": "Api-Key " + credential.APIKey},
	})
	if err != nil {
		return nil, 0, providers.ProviderRedactError(err, credential.APIKey)
	}

	return certnPayload(raw), status, nil
}

// certnWireStatus matches the reference mapping: malformed-request statuses
// collapse to invalid input, everything else keeps its status.
func certnWireStatus(status int) int {
	switch status {
	case http.StatusBadRequest, http.StatusNotFound, http.StatusMethodNotAllowed,
		http.StatusNotAcceptable, http.StatusUnsupportedMediaType, http.StatusUnprocessableEntity:
		return http.StatusBadRequest
	default:
		return status
	}
}

// certnPayload tolerates empty and non-JSON bodies, like the reference.
func certnPayload(raw []byte) any {
	text := string(raw)
	if strings.TrimSpace(text) == "" {
		return nil
	}
	var value any
	if json.Unmarshal(raw, &value) == nil {
		return value
	}

	return text
}

func certnErrorMessage(payload any, status int) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	if record, ok := payload.(map[string]any); ok {
		for _, field := range []string{"detail", "message", "error", "title"} {
			if text, ok := record[field].(string); ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
		}
		switch errors := record["errors"].(type) {
		case string:
			if strings.TrimSpace(errors) != "" {
				return strings.TrimSpace(errors)
			}
		case []any:
			for _, item := range errors {
				if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
					return strings.TrimSpace(text)
				}
				if itemRecord, ok := item.(map[string]any); ok {
					for _, field := range []string{"detail", "code"} {
						if text, ok := itemRecord[field].(string); ok && strings.TrimSpace(text) != "" {
							return strings.TrimSpace(text)
						}
					}
				}
			}
		}
	}
	if text := http.StatusText(status); text != "" {
		return text
	}

	return "Certn request failed"
}

func certnPaginationQuery(input map[string]any) url.Values {
	query := url.Values{}
	certnSetParam(query, "page", input["page"])
	certnSetParam(query, "page_size", input["pageSize"])

	return query
}

func certnSetParam(query url.Values, key string, value any) {
	if value == nil {
		return
	}
	text := certnParamValue(value)
	if text == "" {
		return
	}
	query.Add(key, text)
}

func certnSetRepeated(query url.Values, key string, value any) {
	array, ok := value.([]any)
	if !ok {
		return
	}
	for _, item := range array {
		certnSetParam(query, key, item)
	}
}

func certnParamValue(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case bool:
		return strconv.FormatBool(typed)
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case int:
		return strconv.Itoa(typed)
	case int64:
		return strconv.FormatInt(typed, 10)
	default:
		return fmt.Sprint(typed)
	}
}

func certnPagination(record map[string]any) map[string]any {
	if pagination, ok := record["pagination"].(map[string]any); ok {
		return pagination
	}
	out := map[string]any{}
	for _, key := range []string{"count", "next", "previous"} {
		if value, ok := record[key]; ok {
			out[key] = value
		}
	}

	return out
}

// certnProxy forwards caller requests to the credential's Certn region with
// the connection's API key, reusing the bounded generic proxy.
type certnProxy struct {
	// baseURL overrides the region endpoint in tests.
	baseURL string
}

func NewCertnProxy() *certnProxy {
	return &certnProxy{}
}

func (p *certnProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	method := req.Method
	if method == "" {
		method = http.MethodGet
	}
	if !strings.EqualFold(method, http.MethodGet) {
		return nil, contract.Errorf(contract.ErrInvalidInput, "The Certn proxy only supports GET requests.")
	}
	endpoint, err := contract.NormalizeProxyEndpoint(req.Path)
	if err != nil {
		return nil, err
	}
	if !certnProxyEndpointAllowed(endpoint) {
		return nil, contract.Errorf(contract.ErrInvalidInput, "The Certn proxy only supports curated read endpoints under /api/public/.")
	}
	credential, err := readCertnCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{
		"baseUrl": certnRegionBaseURL(credential.Region, p.baseURL),
		"apiKey":  credential.APIKey,
	})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Certn Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)
	forward := &providers.HTTPProxyExecutor{
		MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
		Authorize: func(apiKey string) (string, string) {
			return "authorization", "Api-Key " + apiKey
		},
	}

	response, err := forward.Proxy(ctx, req)
	if err != nil {
		return nil, providers.ProviderRedactError(err, credential.APIKey)
	}

	return response, nil
}

func certnProxyEndpointAllowed(endpoint string) bool {
	lower := strings.ToLower(endpoint)
	if strings.ContainsAny(endpoint, "?#") ||
		strings.Contains(lower, "%2f") || strings.Contains(lower, "%2e") || strings.Contains(lower, "%5c") {
		return false
	}
	for _, prefix := range certnProxyReadPrefixes {
		if strings.HasPrefix(endpoint, prefix) {
			return true
		}
	}

	return false
}

func certnObjectOrNil(value any) map[string]any {
	record, ok := value.(map[string]any)
	if !ok {
		return nil
	}

	return record
}
