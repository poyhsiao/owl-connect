package comms

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const aircallAPIBaseURL = "https://api.aircall.io"

type aircallCredential struct {
	APIID  string
	APIKey string
}

// aircallExecutor implements the Aircall users, teams, numbers, contacts and
// calls actions, the /v1/ping identity query, and the Aircall proxy.
type aircallExecutor struct {
	client *http.Client
	apiURL string
}

func NewAircallExecutor() *aircallExecutor {
	return &aircallExecutor{client: http.DefaultClient, apiURL: aircallAPIBaseURL}
}

func (e *aircallExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	credential, err := readAircallCredential(req.Credentials)
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "aircall.list_users":
		return e.listResources(ctx, credential, "/v2/users", "users", req.Input)
	case "aircall.get_user":
		return e.getResource(ctx, credential, req.Input, "/v2/users", "user", nil)
	case "aircall.list_teams":
		return e.listResources(ctx, credential, "/v1/teams", "teams", req.Input)
	case "aircall.get_team":
		return e.getResource(ctx, credential, req.Input, "/v1/teams", "team", nil)
	case "aircall.list_numbers":
		return e.listResources(ctx, credential, "/v1/numbers", "numbers", req.Input)
	case "aircall.get_number":
		return e.getResource(ctx, credential, req.Input, "/v1/numbers", "number", nil)
	case "aircall.list_contacts":
		query, err := aircallPaginationQuery(req.Input)
		if err != nil {
			return nil, err
		}
		if order := providers.ProviderOptionalString(req.Input, "order"); strings.TrimSpace(order) != "" {
			query.Set("order", strings.TrimSpace(order))
		}

		return e.listResourcesWithQuery(ctx, credential, "/v1/contacts", "contacts", query)
	case "aircall.get_contact":
		return e.getResource(ctx, credential, req.Input, "/v1/contacts", "contact", nil)
	case "aircall.list_calls":
		query, err := aircallPaginationQuery(req.Input)
		if err != nil {
			return nil, err
		}
		aircallCallQuery(query, req.Input)

		return e.listResourcesWithQuery(ctx, credential, "/v1/calls", "calls", query)
	case "aircall.get_call":
		query := url.Values{}
		aircallCallQuery(query, req.Input)

		return e.getResource(ctx, credential, req.Input, "/v1/calls", "call", query)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

// QueryIdentity calls /v1/ping to prove the API ID and token work.
func (e *aircallExecutor) QueryIdentity(ctx context.Context, credentials string) (string, error) {
	credential, err := readAircallCredential(credentials)
	if err != nil {
		return "", err
	}
	if _, err := e.request(ctx, credential, "/v1/ping", nil, true); err != nil {
		return "", err
	}

	return "aircall:" + credential.APIID, nil
}

func readAircallCredential(credentials string) (aircallCredential, error) {
	apiKey, err := providers.ParseAPIKeyCredential(credentials, "Aircall")
	if err != nil {
		return aircallCredential{}, err
	}
	var extra struct {
		APIID string `json:"apiId"`
	}
	if err := json.Unmarshal([]byte(credentials), &extra); err != nil {
		return aircallCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Aircall Connection credential must be JSON with an apiKey.")
	}
	apiID := strings.TrimSpace(extra.APIID)
	if apiID == "" {
		return aircallCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Aircall Connection credential needs apiId.")
	}

	return aircallCredential{APIID: apiID, APIKey: apiKey}, nil
}

func aircallAuthorization(credential aircallCredential) string {
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(credential.APIID+":"+credential.APIKey))
}

func (e *aircallExecutor) listResources(ctx context.Context, credential aircallCredential, path, resourceName string, input map[string]any) (any, error) {
	query, err := aircallPaginationQuery(input)
	if err != nil {
		return nil, err
	}

	return e.listResourcesWithQuery(ctx, credential, path, resourceName, query)
}

func (e *aircallExecutor) listResourcesWithQuery(ctx context.Context, credential aircallCredential, path, resourceName string, query url.Values) (any, error) {
	payload, err := e.request(ctx, credential, path, query, false)
	if err != nil {
		return nil, err
	}
	record, err := aircallRecord(payload, "Aircall "+resourceName+" response")
	if err != nil {
		return nil, err
	}
	resources, ok := record[resourceName].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Aircall %s must be an array", resourceName)
	}
	pagination, err := aircallPagination(record["meta"])
	if err != nil {
		return nil, err
	}

	return map[string]any{resourceName: resources, "pagination": pagination, "raw": record}, nil
}

func (e *aircallExecutor) getResource(ctx context.Context, credential aircallCredential, input map[string]any, collectionPath, resourceName string, query url.Values) (any, error) {
	id, err := aircallRequiredID(input)
	if err != nil {
		return nil, err
	}
	payload, err := e.request(ctx, credential, collectionPath+"/"+strconv.Itoa(id), query, false)
	if err != nil {
		return nil, err
	}
	record, err := aircallRecord(payload, "Aircall "+resourceName+" response")
	if err != nil {
		return nil, err
	}
	var resource any
	if record[resourceName] != nil {
		resource, err = aircallRecord(record[resourceName], resourceName)
		if err != nil {
			return nil, err
		}
	}

	return map[string]any{resourceName: resource, "raw": record}, nil
}

func (e *aircallExecutor) request(ctx context.Context, credential aircallCredential, path string, query url.Values, validate bool) (any, error) {
	target := strings.TrimRight(e.apiURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"authorization": aircallAuthorization(credential)},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, credential.APIKey)
	}
	payload := aircallPayload(raw)
	if status < 200 || status >= 300 {
		message := aircallErrorMessage(payload)
		if message == "" {
			message = fmt.Sprintf("Aircall request failed with status %d", status)
		}
		message = providers.ProviderRedactKey(message, credential.APIKey)
		switch {
		case status == http.StatusTooManyRequests:
			return nil, providers.ProviderStatusError(status, message)
		case validate && (status == http.StatusBadRequest || status == http.StatusUnauthorized || status == http.StatusPaymentRequired || status == http.StatusForbidden):
			return nil, contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
		case status == http.StatusUnauthorized || status == http.StatusForbidden:
			return nil, providers.ProviderStatusError(status, message)
		case status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusMethodNotAllowed || status == http.StatusUnprocessableEntity:
			return nil, providers.ProviderStatusError(http.StatusBadRequest, message)
		default:
			return nil, providers.ProviderStatusError(status, message)
		}
	}

	return payload, nil
}

func aircallPayload(raw []byte) any {
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return nil
	}
	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return string(raw)
	}

	return payload
}

func aircallErrorMessage(payload any) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, field := range []string{"message", "error", "troubleshoot"} {
		if text, ok := record[field].(string); ok && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text)
		}
	}

	return ""
}

func aircallRecord(value any, label string) (map[string]any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s must be an object", label)
	}

	return record, nil
}

func aircallRequiredInteger(value any, label string) (int64, error) {
	number, ok := value.(float64)
	if !ok || number != math.Trunc(number) {
		return 0, contract.Errorf(contract.ErrProviderRequest, "%s is missing", label)
	}

	return int64(number), nil
}

func aircallNullableTrimmedString(value any) any {
	if value == nil {
		return nil
	}
	if text, ok := value.(string); ok {
		if trimmed := strings.TrimSpace(text); trimmed != "" {
			return trimmed
		}
	}

	return nil
}

func aircallPagination(value any) (map[string]any, error) {
	meta, err := aircallRecord(value, "Aircall meta")
	if err != nil {
		return nil, err
	}
	pagination := map[string]any{
		"nextPageLink":     aircallNullableTrimmedString(meta["next_page_link"]),
		"previousPageLink": aircallNullableTrimmedString(meta["previous_page_link"]),
		"raw":              meta,
	}
	for field, key := range map[string]string{"count": "count", "total": "total", "currentPage": "current_page", "perPage": "per_page"} {
		number, err := aircallRequiredInteger(meta[key], "meta."+key)
		if err != nil {
			return nil, err
		}
		pagination[field] = number
	}

	return pagination, nil
}

func aircallPaginationQuery(input map[string]any) (url.Values, error) {
	query := url.Values{}
	for field, name := range map[string]string{"page": "page", "perPage": "per_page"} {
		value, ok, err := aircallOptionalInteger(input, field)
		if err != nil {
			return nil, err
		}
		if ok {
			query.Set(name, strconv.Itoa(value))
		}
	}

	return query, nil
}

// aircallOptionalInteger mirrors optionalIntegerLike: numbers and numeric
// strings are accepted, blank values are absent.
func aircallOptionalInteger(input map[string]any, name string) (int, bool, error) {
	value, ok := input[name]
	if !ok || value == nil {
		return 0, false, nil
	}
	switch typed := value.(type) {
	case float64:
		if typed != math.Trunc(typed) {
			return 0, false, contract.Errorf(contract.ErrInvalidInput, "%s must be an integer.", name)
		}

		return int(typed), true, nil
	case int:
		return typed, true, nil
	case string:
		text := strings.TrimSpace(typed)
		if text == "" {
			return 0, false, nil
		}
		parsed, err := strconv.Atoi(text)
		if err != nil {
			return 0, false, contract.Errorf(contract.ErrInvalidInput, "%s must be an integer.", name)
		}

		return parsed, true, nil
	default:
		return 0, false, contract.Errorf(contract.ErrInvalidInput, "%s must be an integer.", name)
	}
}

func aircallRequiredID(input map[string]any) (int, error) {
	value, ok, err := providers.ProviderOptionalInt(input, "id")
	if err != nil {
		return 0, err
	}
	if !ok || value <= 0 {
		return 0, contract.Errorf(contract.ErrInvalidInput, "id must be a positive integer")
	}

	return value, nil
}

func aircallCallQuery(query url.Values, input map[string]any) {
	for field, name := range map[string]string{"from": "from", "to": "to", "order": "order"} {
		if text := strings.TrimSpace(providers.ProviderOptionalString(input, field)); text != "" {
			query.Set(name, text)
		}
	}
	for field, name := range map[string]string{
		"fetchContact": "fetch_contact", "fetchShortUrls": "fetch_short_urls", "fetchCallTimeline": "fetch_call_timeline",
	} {
		if value, ok := input[field].(bool); ok {
			query.Set(name, strconv.FormatBool(value))
		}
	}
}

type aircallProxy struct {
	executor *aircallExecutor
}

func NewAircallProxy() *aircallProxy {
	return &aircallProxy{executor: NewAircallExecutor()}
}

// Proxy forwards a caller request to Aircall with Basic auth built from the
// API ID and API token.
func (p *aircallProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	credential, err := readAircallCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": p.executor.apiURL, "apiKey": credential.APIKey})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Aircall Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)
	forward := &providers.HTTPProxyExecutor{
		MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
		Authorize: func(string) (string, string) {
			return "Authorization", aircallAuthorization(credential)
		},
	}

	return forward.Proxy(ctx, req)
}
