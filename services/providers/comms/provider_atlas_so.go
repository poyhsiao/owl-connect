package comms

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

const atlasSoAPIBaseURL = "https://api.atlas.so"

// atlasSoExecutor implements the Atlas.so account, customer and session actions.
type atlasSoExecutor struct {
	client  *http.Client
	baseURL string
}

func NewAtlasSoExecutor() *atlasSoExecutor {
	return &atlasSoExecutor{client: http.DefaultClient, baseURL: atlasSoAPIBaseURL}
}

func (e *atlasSoExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, err := providers.ResolveAPIKey(req.Credentials, "Atlas.so", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "atlas_so.list_accounts":
		query, err := atlasSoPaginationQuery(req.Input)
		if err != nil {
			return nil, err
		}
		return e.list(ctx, auth, "/v1/accounts", query, "accounts", "Atlas accounts list response")
	case "atlas_so.get_account":
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, http.MethodGet, "/v1/accounts/"+providers.JSEncode(id), nil, nil)
		if err != nil {
			return nil, err
		}
		account, err := atlasSoRequiredRecord(payload, "Atlas account response")
		if err != nil {
			return nil, err
		}
		return map[string]any{"account": account}, nil
	case "atlas_so.upsert_account":
		payload, err := e.request(ctx, auth, http.MethodPost, "/v1/accounts/upsert", nil, atlasSoAccountWriteBody(req.Input))
		if err != nil {
			return nil, err
		}
		account, err := atlasSoRequiredRecord(payload, "Atlas account upsert response")
		if err != nil {
			return nil, err
		}
		return map[string]any{"account": account}, nil
	case "atlas_so.list_customers":
		query, err := atlasSoPaginationQuery(req.Input)
		if err != nil {
			return nil, err
		}
		return e.list(ctx, auth, "/v1/customers", query, "customers", "Atlas customers list response")
	case "atlas_so.get_customer":
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, http.MethodGet, "/v1/customers/"+providers.JSEncode(id), nil, nil)
		if err != nil {
			return nil, err
		}
		customer, err := atlasSoRequiredRecord(payload, "Atlas customer response")
		if err != nil {
			return nil, err
		}
		return map[string]any{"customer": customer}, nil
	case "atlas_so.lookup_customer":
		payload, err := e.request(ctx, auth, http.MethodPost, "/v1/customers/lookup", nil, atlasSoCustomerLookupBody(req.Input))
		if err != nil {
			return nil, err
		}
		customer, err := atlasSoRequiredRecord(payload, "Atlas customer lookup response")
		if err != nil {
			return nil, err
		}
		return map[string]any{"customer": customer}, nil
	case "atlas_so.create_customer":
		payload, err := e.request(ctx, auth, http.MethodPost, "/v1/customers", nil, atlasSoCustomerWriteBody(req.Input))
		if err != nil {
			return nil, err
		}
		customer, err := atlasSoRequiredRecord(payload, "Atlas customer create response")
		if err != nil {
			return nil, err
		}
		return map[string]any{"customer": customer}, nil
	case "atlas_so.update_customer":
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, http.MethodPost, "/v1/customers/"+providers.JSEncode(id), nil, atlasSoCustomerWriteBody(req.Input))
		if err != nil {
			return nil, err
		}
		customer, err := atlasSoRequiredRecord(payload, "Atlas customer update response")
		if err != nil {
			return nil, err
		}
		return map[string]any{"customer": customer}, nil
	case "atlas_so.upsert_customer":
		payload, err := e.request(ctx, auth, http.MethodPost, "/v1/customers/upsert", nil, atlasSoCustomerUpsertBody(req.Input))
		if err != nil {
			return nil, err
		}
		customer, err := atlasSoRequiredRecord(payload, "Atlas customer upsert response")
		if err != nil {
			return nil, err
		}
		return map[string]any{"customer": customer}, nil
	case "atlas_so.list_sessions":
		query, err := atlasSoSessionsQuery(req.Input)
		if err != nil {
			return nil, err
		}
		return e.list(ctx, auth, "/v1/sessions", query, "sessions", "Atlas sessions list response")
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *atlasSoExecutor) list(ctx context.Context, auth providers.APIKeyAuth, path string, query url.Values, itemsKey, label string) (any, error) {
	payload, err := e.request(ctx, auth, http.MethodGet, path, query, nil)
	if err != nil {
		return nil, err
	}

	return atlasSoNormalizeList(payload, itemsKey, label)
}

func (e *atlasSoExecutor) request(ctx context.Context, auth providers.APIKeyAuth, method, path string, query url.Values, body map[string]any) (any, error) {
	target := e.baseURL + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, auth.HeaderValue)
	}

	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := atlasSoErrorMessage(payload)
		if message == "" {
			message = fmt.Sprintf("Atlas.so request failed with status %d", status)
		}
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(message, auth.HeaderValue))
	}
	if parseErr != nil {
		return nil, parseErr
	}

	return payload, nil
}

func atlasSoErrorMessage(payload any) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return text
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"message", "error"} {
		if message, ok := record[key].(string); ok && strings.TrimSpace(message) != "" {
			return message
		}
	}
	if detail, ok := record["detail"].(string); ok && strings.TrimSpace(detail) != "" {
		return detail
	}
	if details, ok := record["detail"].([]any); ok {
		var messages []string
		for _, item := range details {
			record, ok := item.(map[string]any)
			if !ok {
				continue
			}
			if message, ok := record["msg"].(string); ok && strings.TrimSpace(message) != "" {
				messages = append(messages, message)
			}
		}
		if len(messages) > 0 {
			return strings.Join(messages, "; ")
		}
	}

	return ""
}

func atlasSoNormalizeList(payload any, itemsKey, label string) (map[string]any, error) {
	record, err := atlasSoRequiredRecord(payload, label)
	if err != nil {
		return nil, err
	}
	items, err := atlasSoObjectArray(record["data"], label+" data")
	if err != nil {
		return nil, err
	}
	total, err := atlasSoNullableInteger(record["total"], label+" total")
	if err != nil {
		return nil, err
	}
	cursor, err := atlasSoNullableInteger(record["cursor"], label+" cursor")
	if err != nil {
		return nil, err
	}
	limit, err := atlasSoNullableInteger(record["limit"], label+" limit")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		itemsKey: items,
		"total":  total,
		"cursor": cursor,
		"limit":  limit,
		"raw":    record,
	}, nil
}

func atlasSoRequiredRecord(payload any, label string) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s must be an object.", label)
	}

	return record, nil
}

func atlasSoObjectArray(value any, label string) ([]any, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s must be an array.", label)
	}
	out := make([]any, 0, len(items))
	for index, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "%s[%d] must be an object.", label, index)
		}
		out = append(out, record)
	}

	return out, nil
}

func atlasSoNullableInteger(value any, label string) (any, error) {
	if value == nil {
		return nil, nil
	}
	number, ok := value.(float64)
	if !ok || number != float64(int64(number)) {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s must be an integer or null.", label)
	}

	return int64(number), nil
}

func atlasSoPaginationQuery(input map[string]any) (url.Values, error) {
	values := url.Values{}
	if cursor, ok, err := providers.ProviderOptionalInt(input, "cursor"); err != nil {
		return nil, err
	} else if ok {
		values.Set("cursor", strconv.Itoa(cursor))
	}
	if limit, ok, err := providers.ProviderOptionalInt(input, "limit"); err != nil {
		return nil, err
	} else if ok {
		values.Set("limit", strconv.Itoa(limit))
	}

	return values, nil
}

func atlasSoSessionsQuery(input map[string]any) (url.Values, error) {
	values, err := atlasSoPaginationQuery(input)
	if err != nil {
		return nil, err
	}
	for _, field := range []string{"externalId", "email", "pageUrl", "startedBefore", "startedAfter"} {
		value, ok := input[field]
		if !ok || value == nil {
			continue
		}
		if text, ok := value.(string); ok {
			values.Set(field, text)
		}
	}

	return values, nil
}

func atlasSoAccountWriteBody(input map[string]any) map[string]any {
	body := map[string]any{}
	atlasSoSetStringOrNull(body, input, "name")
	atlasSoSetStringOrNull(body, input, "email")
	atlasSoSetStringOrNull(body, input, "website")
	atlasSoSetStringOrNull(body, input, "externalId")
	atlasSoSetObjectOrNull(body, input, "customFields")
	atlasSoSetStringOrNull(body, input, "primaryContactId")
	atlasSoSetStringOrNull(body, input, "accountManagerId")
	atlasSoSetStringOrNull(body, input, "secondaryAccountManagerId")

	return body
}

func atlasSoCustomerWriteBody(input map[string]any) map[string]any {
	body := map[string]any{}
	atlasSoSetStringOrNull(body, input, "firstName")
	atlasSoSetStringOrNull(body, input, "lastName")
	atlasSoSetStringOrNull(body, input, "email")
	atlasSoSetStringOrNull(body, input, "phoneNumber")
	atlasSoSetStringOrNull(body, input, "externalUserId")
	atlasSoSetObjectOrNull(body, input, "customFields")
	if senders, ok := atlasSoDefaultSenders(input); ok {
		body["defaultSenders"] = senders
	}

	return body
}

func atlasSoCustomerUpsertBody(input map[string]any) map[string]any {
	body := map[string]any{}
	atlasSoSetStringOrNull(body, input, "id")
	atlasSoSetStringOrNull(body, input, "userId")
	atlasSoSetStringOrNull(body, input, "firstName")
	atlasSoSetStringOrNull(body, input, "lastName")
	atlasSoSetStringOrNull(body, input, "email")
	atlasSoSetStringOrNull(body, input, "phoneNumber")
	atlasSoSetObjectOrNull(body, input, "customFields")
	atlasSoSetObjectOrNull(body, input, "account")
	atlasSoSetStringArrayOrNull(body, input, "alternatePhoneNumbers")
	atlasSoSetStringArrayOrNull(body, input, "alternateEmails")

	return body
}

func atlasSoCustomerLookupBody(input map[string]any) map[string]any {
	body := map[string]any{}
	atlasSoSetStringOrNull(body, input, "id")
	atlasSoSetStringOrNull(body, input, "email")
	atlasSoSetStringOrNull(body, input, "phoneNumber")
	atlasSoSetStringOrNull(body, input, "userId")

	return body
}

func atlasSoDefaultSenders(input map[string]any) (any, bool) {
	value, ok := input["defaultSenders"]
	if !ok {
		return nil, false
	}
	if value == nil {
		return nil, true
	}
	record, ok := value.(map[string]any)
	if !ok {
		return nil, false
	}
	senders := map[string]any{}
	atlasSoSetStringOrNull(senders, record, "sms")
	atlasSoSetStringOrNull(senders, record, "email")

	return senders, true
}

func atlasSoSetStringOrNull(body, input map[string]any, name string) {
	value, ok := input[name]
	if !ok {
		return
	}
	if value == nil {
		body[name] = nil
		return
	}
	if text, ok := value.(string); ok {
		body[name] = text
	}
}

func atlasSoSetObjectOrNull(body, input map[string]any, name string) {
	value, ok := input[name]
	if !ok {
		return
	}
	if value == nil {
		body[name] = nil
		return
	}
	if record, ok := value.(map[string]any); ok {
		body[name] = record
	}
}

func atlasSoSetStringArrayOrNull(body, input map[string]any, name string) {
	value, ok := input[name]
	if !ok {
		return
	}
	if value == nil {
		body[name] = nil
		return
	}
	items, ok := value.([]any)
	if !ok {
		return
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		text, ok := item.(string)
		if !ok {
			return
		}
		out = append(out, text)
	}
	body[name] = out
}

type atlasSoProxy struct {
	forward *providers.HTTPProxyExecutor
}

func NewAtlasSoProxy() *atlasSoProxy {
	return &atlasSoProxy{forward: &providers.HTTPProxyExecutor{
		MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
		Authorize: func(apiKey string) (string, string) {
			return "Authorization", "Bearer " + apiKey
		},
	}}
}

// Proxy forwards caller requests to the Atlas.so API with Bearer auth.
func (p *atlasSoProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "Atlas.so")
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": atlasSoAPIBaseURL, "apiKey": apiKey})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Atlas.so Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return p.forward.Proxy(ctx, req)
}
