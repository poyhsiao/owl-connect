package productivity

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	centralStationCRMSuffix = ".centralstationcrm.net"
	centralStationCRMPath   = "/api"
)

// centralStationCRMCredential is the api_key credential plus the account
// subdomain that selects the tenant host.
type centralStationCRMCredential struct {
	APIKey  string `json:"apiKey"`
	Account string `json:"account"`
}

// centralStationCRMExecutor implements the CentralStationCRM person, company
// and deal actions.
type centralStationCRMExecutor struct {
	client  *http.Client
	baseURL string
}

func NewCentralStationCRMExecutor() *centralStationCRMExecutor {
	return &centralStationCRMExecutor{client: http.DefaultClient}
}

func (e *centralStationCRMExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, baseURL, err := centralStationCRMAuth(req.Credentials)
	if err != nil {
		return nil, err
	}
	if e.baseURL != "" {
		baseURL = e.baseURL
	}

	switch req.ActionID {
	case "central_station_crm.get_user":
		return e.getUser(ctx, baseURL, auth)
	case "central_station_crm.list_people":
		return e.listRecords(ctx, baseURL, auth, req.Input, "/people", "people", "person", centralStationCRMListQueryKeys, centralStationCRMPerson)
	case "central_station_crm.search_people":
		return e.listRecords(ctx, baseURL, auth, req.Input, "/people/search", "people", "person", []string{"email", "phone", "page", "perpage", "name", "first_name", "includes", "methods"}, centralStationCRMPerson)
	case "central_station_crm.get_person":
		return e.getRecord(ctx, baseURL, auth, req.Input, "/people", "person", centralStationCRMPerson)
	case "central_station_crm.create_person":
		return e.writeRecord(ctx, baseURL, auth, req.Input, http.MethodPost, "/people", "person", centralStationCRMPerson, false)
	case "central_station_crm.update_person":
		return e.writeRecord(ctx, baseURL, auth, req.Input, http.MethodPut, "/people", "person", centralStationCRMPerson, true)
	case "central_station_crm.delete_person":
		return e.deleteRecord(ctx, baseURL, auth, req.Input, "/people")
	case "central_station_crm.list_companies":
		return e.listRecords(ctx, baseURL, auth, req.Input, "/companies", "companies", "company", centralStationCRMListQueryKeys, centralStationCRMCompany)
	case "central_station_crm.search_companies":
		return e.listRecords(ctx, baseURL, auth, req.Input, "/companies/search", "companies", "company", []string{"name", "page", "perpage", "includes", "methods"}, centralStationCRMCompany)
	case "central_station_crm.get_company":
		return e.getRecord(ctx, baseURL, auth, req.Input, "/companies", "company", centralStationCRMCompany)
	case "central_station_crm.create_company":
		return e.writeRecord(ctx, baseURL, auth, req.Input, http.MethodPost, "/companies", "company", centralStationCRMCompany, false)
	case "central_station_crm.update_company":
		return e.writeRecord(ctx, baseURL, auth, req.Input, http.MethodPut, "/companies", "company", centralStationCRMCompany, true)
	case "central_station_crm.delete_company":
		return e.deleteRecord(ctx, baseURL, auth, req.Input, "/companies")
	case "central_station_crm.list_deals":
		return e.listRecords(ctx, baseURL, auth, req.Input, "/deals", "deals", "deal", centralStationCRMListQueryKeys, centralStationCRMDeal)
	case "central_station_crm.search_deals":
		return e.listRecords(ctx, baseURL, auth, req.Input, "/deals/search", "deals", "deal", []string{"name", "page", "perpage", "includes", "methods"}, centralStationCRMDeal)
	case "central_station_crm.get_deal":
		return e.getRecord(ctx, baseURL, auth, req.Input, "/deals", "deal", centralStationCRMDeal)
	case "central_station_crm.create_deal":
		return e.writeRecord(ctx, baseURL, auth, req.Input, http.MethodPost, "/deals", "deal", centralStationCRMDeal, false)
	case "central_station_crm.update_deal":
		return e.writeRecord(ctx, baseURL, auth, req.Input, http.MethodPut, "/deals", "deal", centralStationCRMDeal, true)
	case "central_station_crm.delete_deal":
		return e.deleteRecord(ctx, baseURL, auth, req.Input, "/deals")
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

var centralStationCRMListQueryKeys = []string{"page", "perpage", "order", "includes", "methods", "tag_id", "tag_name"}

func (e *centralStationCRMExecutor) getUser(ctx context.Context, baseURL string, auth providers.APIKeyAuth) (any, error) {
	payload, err := e.request(ctx, baseURL, auth, "/user", http.MethodGet, nil, nil)
	if err != nil {
		return nil, err
	}
	record, err := centralStationCRMRecord(payload, "CentralStationCRM user response")
	if err != nil {
		return nil, err
	}

	return map[string]any{"user": centralStationCRMUser(record), "raw": record}, nil
}

func (e *centralStationCRMExecutor) listRecords(ctx context.Context, baseURL string, auth providers.APIKeyAuth, input map[string]any, path, collection, entity string, queryKeys []string, normalize func(map[string]any) map[string]any) (any, error) {
	page, hasPage, err := providers.ProviderOptionalInt(input, "page")
	if err != nil {
		return nil, err
	}
	perpage, hasPerpage, err := providers.ProviderOptionalInt(input, "perpage")
	if err != nil {
		return nil, err
	}
	query, err := centralStationCRMQuery(input, queryKeys)
	if err != nil {
		return nil, err
	}
	payload, err := e.request(ctx, baseURL, auth, path, http.MethodGet, query, nil)
	if err != nil {
		return nil, err
	}
	raw, ok := payload.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "CentralStationCRM %s response must be an array.", collection)
	}
	items := make([]any, 0, len(raw))
	for index, item := range raw {
		wrapped, err := centralStationCRMWrapped(item, entity, fmt.Sprintf("item %d", index+1))
		if err != nil {
			return nil, err
		}
		items = append(items, normalize(wrapped))
	}

	out := map[string]any{collection: items}
	if hasPage {
		out["page"] = page
	} else {
		out["page"] = nil
	}
	if hasPerpage {
		out["perpage"] = perpage
	} else {
		out["perpage"] = nil
	}
	out["raw"] = raw

	return out, nil
}

func (e *centralStationCRMExecutor) getRecord(ctx context.Context, baseURL string, auth providers.APIKeyAuth, input map[string]any, path, entity string, normalize func(map[string]any) map[string]any) (any, error) {
	id, err := centralStationCRMRequiredID(input)
	if err != nil {
		return nil, err
	}
	query, err := centralStationCRMQuery(input, []string{"includes", "methods"})
	if err != nil {
		return nil, err
	}
	payload, err := e.request(ctx, baseURL, auth, fmt.Sprintf("%s/%d", path, id), http.MethodGet, query, nil)
	if err != nil {
		return nil, err
	}
	record, err := centralStationCRMRecord(payload, "CentralStationCRM "+entity+" response")
	if err != nil {
		return nil, err
	}
	wrapped, err := centralStationCRMWrapped(record, entity, entity)
	if err != nil {
		return nil, err
	}

	return map[string]any{entity: normalize(wrapped), "raw": record}, nil
}

func (e *centralStationCRMExecutor) writeRecord(ctx context.Context, baseURL string, auth providers.APIKeyAuth, input map[string]any, method, path, entity string, normalize func(map[string]any) map[string]any, withID bool) (any, error) {
	if withID {
		id, err := centralStationCRMRequiredID(input)
		if err != nil {
			return nil, err
		}
		path = fmt.Sprintf("%s/%d", path, id)
	}
	payloadValue, ok := input[entity].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an object.", entity)
	}
	query, err := centralStationCRMQuery(input, []string{"includes", "methods", "no_log"})
	if err != nil {
		return nil, err
	}
	body := map[string]any{entity: payloadValue}
	payload, err := e.request(ctx, baseURL, auth, path, method, query, body)
	if err != nil {
		return nil, err
	}
	record, err := centralStationCRMRecord(payload, "CentralStationCRM "+entity+" response")
	if err != nil {
		return nil, err
	}
	wrapped, err := centralStationCRMWrapped(record, entity, entity)
	if err != nil {
		return nil, err
	}

	return map[string]any{entity: normalize(wrapped), "raw": record}, nil
}

func (e *centralStationCRMExecutor) deleteRecord(ctx context.Context, baseURL string, auth providers.APIKeyAuth, input map[string]any, path string) (any, error) {
	id, err := centralStationCRMRequiredID(input)
	if err != nil {
		return nil, err
	}
	query, err := centralStationCRMQuery(input, []string{"no_log"})
	if err != nil {
		return nil, err
	}
	payload, err := e.request(ctx, baseURL, auth, fmt.Sprintf("%s/%d", path, id), http.MethodDelete, query, nil)
	if err != nil {
		return nil, err
	}
	raw, _ := payload.(map[string]any)
	if raw == nil {
		raw = map[string]any{}
	}

	return map[string]any{"deleted": true, "id": id, "raw": raw}, nil
}

func (e *centralStationCRMExecutor) request(ctx context.Context, baseURL string, auth providers.APIKeyAuth, path, method string, query url.Values, body map[string]any) (any, error) {
	target := strings.TrimRight(baseURL, "/") + "/" + strings.TrimLeft(path, "/")
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	call := providers.ProviderCall{
		Method: method,
		URL:    target,
		Headers: map[string]string{
			auth.HeaderName: auth.HeaderValue,
		},
	}
	if body != nil {
		call.Body = body
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, auth.HeaderValue)
	}
	payload := centralStationCRMPayload(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(centralStationCRMErrorMessage(payload), auth.HeaderValue))
	}

	return payload, nil
}

func centralStationCRMAuth(credentials string) (providers.APIKeyAuth, string, error) {
	auth, _, err := providers.ResolveAPIKeySecret(credentials, "CentralStationCRM", providers.APIKeyHeader("x-apikey", ""))
	if err != nil {
		return providers.APIKeyAuth{}, "", err
	}
	var credential centralStationCRMCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return providers.APIKeyAuth{}, "", contract.Errorf(contract.ErrCredentialInvalid, "The CentralStationCRM Connection credential must be JSON with an apiKey and account.")
	}
	baseURL, err := centralStationCRMBaseURL(credential.Account)
	if err != nil {
		return providers.APIKeyAuth{}, "", err
	}

	return auth, baseURL, nil
}

func centralStationCRMBaseURL(account string) (string, error) {
	subdomain, err := centralStationCRMSubdomain(account)
	if err != nil {
		return "", err
	}

	return "https://" + subdomain + centralStationCRMSuffix + centralStationCRMPath, nil
}

// centralStationCRMSubdomain accepts a bare subdomain or a full
// https://{account}.centralstationcrm.net URL.
func centralStationCRMSubdomain(account string) (string, error) {
	value := strings.TrimSpace(account)
	if value == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "account is required")
	}
	if subdomain := centralStationCRMParseAccountURL(value); subdomain != "" {
		return subdomain, nil
	}
	lowered := strings.ToLower(value)
	if centralStationCRMSafeSubdomain(lowered) {
		return lowered, nil
	}

	return "", contract.Errorf(contract.ErrCredentialInvalid, "account must be a CentralStationCRM account subdomain or URL")
}

func centralStationCRMParseAccountURL(value string) string {
	candidate := ""
	if strings.Contains(value, "://") {
		candidate = value
	} else if strings.Contains(value, ".") {
		candidate = "https://" + value
	}
	if candidate == "" {
		return ""
	}
	parsed, err := url.Parse(candidate)
	if err != nil {
		return ""
	}
	host := strings.ToLower(parsed.Hostname())
	if !strings.HasSuffix(host, centralStationCRMSuffix) {
		return ""
	}
	subdomain := strings.TrimSuffix(host, centralStationCRMSuffix)
	if !centralStationCRMSafeSubdomain(subdomain) {
		return ""
	}

	return subdomain
}

func centralStationCRMSafeSubdomain(value string) bool {
	if value == "" || strings.ContainsAny(value, "./?") {
		return false
	}
	for _, char := range value {
		if (char < 'a' || char > 'z') && (char < '0' || char > '9') && char != '-' {
			return false
		}
	}

	return true
}

func centralStationCRMRequiredID(input map[string]any) (int, error) {
	id, ok, err := providers.ProviderOptionalInt(input, "id")
	if err != nil {
		return 0, err
	}
	if !ok || id <= 0 {
		return 0, contract.Errorf(contract.ErrInvalidInput, "id must be a positive integer.")
	}

	return id, nil
}

func centralStationCRMQuery(input map[string]any, keys []string) (url.Values, error) {
	query := url.Values{}
	for _, key := range keys {
		value, present := input[key]
		if !present || value == nil {
			continue
		}
		switch typed := value.(type) {
		case string:
			if typed == "" {
				continue
			}
			query.Set(key, typed)
		case bool:
			query.Set(key, fmt.Sprintf("%t", typed))
		case float64:
			if typed == math.Trunc(typed) {
				query.Set(key, fmt.Sprintf("%d", int64(typed)))
			} else {
				query.Set(key, fmt.Sprintf("%v", typed))
			}
		default:
			query.Set(key, fmt.Sprintf("%v", typed))
		}
	}

	return query, nil
}

func centralStationCRMPayload(raw []byte) any {
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return map[string]any{}
	}
	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return text
	}

	return payload
}

func centralStationCRMErrorMessage(payload any) string {
	switch value := payload.(type) {
	case string:
		if text := strings.TrimSpace(value); text != "" {
			return text
		}
	case []any:
		messages := make([]string, 0, len(value))
		for _, item := range value {
			if text, ok := item.(string); ok {
				messages = append(messages, text)
			}
		}
		if len(messages) > 0 {
			return strings.Join(messages, "; ")
		}
	case map[string]any:
		for _, key := range []string{"error", "message", "error_description"} {
			if text, ok := value[key].(string); ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
		}
	}

	return "CentralStationCRM request failed"
}

func centralStationCRMRecord(payload any, label string) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s must be an object.", label)
	}

	return record, nil
}

func centralStationCRMWrapped(payload any, entity, label string) (map[string]any, error) {
	record, err := centralStationCRMRecord(payload, "CentralStationCRM "+label+" response")
	if err != nil {
		return nil, err
	}
	wrapped, ok := record[entity].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "CentralStationCRM %s response must include %s.", label, entity)
	}

	return wrapped, nil
}

func centralStationCRMUser(record map[string]any) map[string]any {
	out := centralStationCRMFields(record, []string{"first", "last", "name", "login", "current_account", "timezone"}, nil)
	out["raw"] = record
	if id, ok := centralStationCRMInteger(record["id"]); ok {
		out["id"] = id
	}

	return out
}

func centralStationCRMPerson(record map[string]any) map[string]any {
	out := centralStationCRMFields(record,
		[]string{"first_name", "name", "background", "salutation", "title", "country_code", "created_at", "updated_at"},
		[]string{"account_id", "user_id", "group_id"})
	out["raw"] = record
	if id, ok := centralStationCRMInteger(record["id"]); ok {
		out["id"] = id
	}

	return out
}

func centralStationCRMCompany(record map[string]any) map[string]any {
	out := centralStationCRMFields(record,
		[]string{"name", "background", "created_at", "updated_at"},
		[]string{"account_id", "user_id", "group_id"})
	out["raw"] = record
	if id, ok := centralStationCRMInteger(record["id"]); ok {
		out["id"] = id
	}

	return out
}

func centralStationCRMDeal(record map[string]any) map[string]any {
	out := centralStationCRMFields(record,
		[]string{
			"name", "value", "value_type", "value_sum", "value_count", "current_state", "target_date",
			"finished_at", "currency", "background", "created_at", "updated_at",
		},
		[]string{"account_id", "company_id", "user_id", "group_id", "deal_type_id", "deal_type_stage_id", "probability"})
	out["raw"] = record
	if id, ok := centralStationCRMInteger(record["id"]); ok {
		out["id"] = id
	}

	return out
}

// centralStationCRMFields copies present fields, keeping an explicit null and
// dropping values of the wrong type.
func centralStationCRMFields(record map[string]any, strings_, integers []string) map[string]any {
	out := map[string]any{}
	for _, field := range strings_ {
		value, present := record[field]
		if !present {
			continue
		}
		if value == nil {
			out[field] = nil
			continue
		}
		if text, ok := value.(string); ok {
			out[field] = text
		}
	}
	for _, field := range integers {
		value, present := record[field]
		if !present {
			continue
		}
		if value == nil {
			out[field] = nil
			continue
		}
		if number, ok := centralStationCRMInteger(value); ok {
			out[field] = number
		}
	}

	return out
}

func centralStationCRMInteger(value any) (int64, bool) {
	number, ok := value.(float64)
	if !ok || number != math.Trunc(number) {
		return 0, false
	}

	return int64(number), true
}

// centralStationCRMProxy forwards caller requests to the tenant API host
// selected by the connection's account.
type centralStationCRMProxy struct {
	forward *providers.HTTPProxyExecutor
}

func NewCentralStationCRMProxy() *centralStationCRMProxy {
	forward := providers.NewHTTPProxyExecutor()
	forward.Authorize = func(apiKey string) (string, string) { return "x-apikey", apiKey }

	return &centralStationCRMProxy{forward: forward}
}

func (p *centralStationCRMProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	auth, baseURL, err := centralStationCRMAuth(req.Credentials)
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": baseURL, "apiKey": auth.HeaderValue})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The CentralStationCRM Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	response, err := p.forward.Proxy(ctx, req)
	if err != nil {
		return nil, providers.ProviderRedactError(err, auth.HeaderValue)
	}

	return response, nil
}
