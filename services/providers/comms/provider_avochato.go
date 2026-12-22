package comms

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/credentials"
	"app/services/providers"
)

const avochatoBaseURL = "https://www.avochato.com"

type avochatoCredential struct {
	AuthID     string `json:"authId"`
	AuthSecret string `json:"authSecret"`
}

// avochatoExecutor implements the Avochato contact and message actions, the
// /v1/whoami identity query, and the Avochato proxy.
type avochatoExecutor struct {
	client  *http.Client
	baseURL string
}

func NewAvochatoExecutor() *avochatoExecutor {
	return &avochatoExecutor{client: http.DefaultClient, baseURL: avochatoBaseURL}
}

func (e *avochatoExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	credential, err := readAvochatoCredential(req.Credentials)
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "avochato.get_current_identity":
		payload, err := e.request(ctx, credential, "/v1/whoami", http.MethodGet, nil, nil, false)
		if err != nil {
			return nil, err
		}
		value := avochatoData(payload)
		return map[string]any{
			"account":   avochatoObject(value["account"]),
			"user":      avochatoObject(value["user"]),
			"origin":    avochatoOptionalString(value["origin"]),
			"createdAt": avochatoOptionalString(value["created_at"]),
		}, nil
	case "avochato.list_contacts":
		payload, err := e.request(ctx, credential, "/v1/contacts", http.MethodGet, map[string]any{
			"after_page": req.Input["afterPage"],
			"limit":      req.Input["limit"],
		}, nil, false)
		if err != nil {
			return nil, err
		}
		value := avochatoData(payload)
		return map[string]any{
			"contacts": avochatoList(value["contacts"]),
			"nextPage": avochatoOptionalString(value["next_page"]),
			"size":     avochatoOptionalInteger(value["size"]),
		}, nil
	case "avochato.get_contacts":
		ids, err := avochatoStringArray(req.Input["ids"])
		if err != nil {
			return nil, err
		}
		encoded := make([]string, 0, len(ids))
		for _, id := range ids {
			encoded = append(encoded, avochatoEncodeComponent(id))
		}
		payload, err := e.request(ctx, credential, "/v1/contacts/"+strings.Join(encoded, "%2C"), http.MethodGet, map[string]any{
			"page": req.Input["page"],
		}, nil, false)
		if err != nil {
			return nil, err
		}
		value := avochatoData(payload)
		return map[string]any{
			"contacts": avochatoList(value["contacts"]),
			"page":     avochatoOptionalInteger(value["page"]),
		}, nil
	case "avochato.upsert_contact":
		if _, err := providers.ProviderInputString(req.Input, "phone"); err != nil {
			return nil, err
		}
		contact := avochatoSnakeBody(req.Input)
		allowEmptyFields, hasAllowEmptyFields := contact["allow_empty_fields"]
		delete(contact, "allow_empty_fields")
		body := map[string]any{"contacts": []any{contact}}
		if hasAllowEmptyFields {
			body["allow_empty_fields"] = allowEmptyFields
		}
		payload, err := e.request(ctx, credential, "/v1/contacts", http.MethodPost, nil, body, false)
		if err != nil {
			return nil, err
		}
		value := avochatoData(payload)
		return map[string]any{"contact": avochatoObjectOr(value["contact"], value)}, nil
	case "avochato.list_messages":
		query := avochatoSnakeBody(req.Input)
		if value, ok := query["created_from"]; ok {
			query["created_at[from]"] = value
			delete(query, "created_from")
		}
		if value, ok := query["created_to"]; ok {
			query["created_at[to]"] = value
			delete(query, "created_to")
		}
		payload, err := e.request(ctx, credential, "/v1/messages", http.MethodGet, query, nil, false)
		if err != nil {
			return nil, err
		}
		value := avochatoData(payload)
		return map[string]any{
			"messages": avochatoList(value["messages"]),
			"page":     avochatoOptionalInteger(avochatoField(payload, "page")),
		}, nil
	case "avochato.get_message":
		eventID, err := providers.ProviderInputString(req.Input, "eventId")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, credential, "/v1/messages/"+avochatoEncodeComponent(eventID), http.MethodGet, nil, nil, false)
		if err != nil {
			return nil, err
		}
		value := avochatoData(payload)
		return map[string]any{"message": avochatoObjectOr(value["message"], value)}, nil
	case "avochato.send_message":
		if _, err := providers.ProviderInputString(req.Input, "phone"); err != nil {
			return nil, err
		}
		if _, err := providers.ProviderInputString(req.Input, "message"); err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, credential, "/v1/messages", http.MethodPost, nil, avochatoSnakeBody(req.Input), false)
		if err != nil {
			return nil, err
		}
		value := avochatoData(payload)
		return map[string]any{"message": avochatoObjectOr(value["message"], value)}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

// QueryIdentity reads /v1/whoami to prove the credential works and reports the
// Avochato account id.
func (e *avochatoExecutor) QueryIdentity(ctx context.Context, credential string) (string, error) {
	parsed, err := readAvochatoCredential(credential)
	if err != nil {
		return "", err
	}
	payload, err := e.request(ctx, parsed, "/v1/whoami", http.MethodGet, nil, nil, true)
	if err != nil {
		return "", err
	}
	account := avochatoObject(avochatoData(payload)["account"])
	if id, ok := credentials.ProviderIdentity(account, "id"); ok {
		return "avochato:" + id, nil
	}

	return "avochato:" + parsed.AuthID, nil
}

func readAvochatoCredential(credentials string) (avochatoCredential, error) {
	if strings.TrimSpace(credentials) == "" {
		return avochatoCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Avochato Connection credential is required.")
	}
	var credential avochatoCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return avochatoCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Avochato Connection credential must be a JSON object.")
	}
	credential.AuthID = strings.TrimSpace(credential.AuthID)
	credential.AuthSecret = strings.TrimSpace(credential.AuthSecret)
	if credential.AuthID == "" || credential.AuthSecret == "" {
		return avochatoCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Avochato Connection credential needs authId and authSecret.")
	}

	return credential, nil
}

// request sends one Avochato call. The credential travels in the query string
// for reads and in the JSON body for writes, mirroring the upstream executor.
func (e *avochatoExecutor) request(ctx context.Context, credential avochatoCredential, path, method string, query map[string]any, body map[string]any, validate bool) (any, error) {
	target, err := url.Parse(strings.TrimRight(e.baseURL, "/") + path)
	if err != nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "The Avochato request URL is invalid.")
	}

	call := providers.ProviderCall{Method: method, URL: target.String()}
	if method == http.MethodGet {
		values := target.Query()
		values.Set("auth_id", credential.AuthID)
		values.Set("auth_secret", credential.AuthSecret)
		for name, value := range query {
			if value != nil {
				values.Set(name, avochatoQueryValue(value))
			}
		}
		target.RawQuery = values.Encode()
		call.URL = target.String()
	} else {
		payload := make(map[string]any, len(body)+2)
		for name, value := range body {
			payload[name] = value
		}
		payload["auth_id"] = credential.AuthID
		payload["auth_secret"] = credential.AuthSecret
		call.Body = payload
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, credential.AuthSecret)
	}
	if status < 200 || status >= 300 {
		message := avochatoErrorMessage(raw)
		if message == "" {
			message = fmt.Sprintf("Avochato request failed with HTTP %d", status)
		}
		if validate && (status == http.StatusUnauthorized || status == http.StatusForbidden) {
			return nil, contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
		}

		return nil, providers.ProviderStatusError(status, message)
	}

	return avochatoJSON(raw)
}

func avochatoJSON(raw []byte) (any, error) {
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return nil, nil
	}
	var payload any
	if err := json.Unmarshal([]byte(text), &payload); err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Avochato returned invalid JSON.")
	}

	return payload, nil
}

func avochatoErrorMessage(raw []byte) string {
	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return ""
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, field := range []string{"message", "error"} {
		if text, ok := record[field].(string); ok && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text)
		}
	}

	return ""
}

// avochatoData unwraps the optional data envelope Avochato returns.
func avochatoData(payload any) map[string]any {
	if record, ok := payload.(map[string]any); ok {
		if data, ok := record["data"].(map[string]any); ok {
			return data
		}

		return record
	}

	return map[string]any{}
}

func avochatoField(payload any, name string) any {
	record, _ := payload.(map[string]any)

	return record[name]
}

func avochatoObject(value any) map[string]any {
	if record, ok := value.(map[string]any); ok {
		return record
	}

	return map[string]any{}
}

func avochatoObjectOr(value, fallback any) any {
	if record, ok := value.(map[string]any); ok {
		return record
	}

	return fallback
}

func avochatoList(value any) []any {
	if list, ok := value.([]any); ok {
		return list
	}

	return []any{}
}

func avochatoOptionalString(value any) any {
	if text, ok := value.(string); ok {
		if trimmed := strings.TrimSpace(text); trimmed != "" {
			return trimmed
		}
	}

	return nil
}

func avochatoOptionalInteger(value any) any {
	switch number := value.(type) {
	case float64:
		if number == math.Trunc(number) {
			return int64(number)
		}
	case int:
		return int64(number)
	case int64:
		return number
	}

	return nil
}

// avochatoSnakeBody renames the camelCase action inputs to Avochato's
// snake_case field names, dropping unset values.
func avochatoSnakeBody(input map[string]any) map[string]any {
	names := map[string]string{
		"otherPhone":       "other_phone",
		"optedOut":         "opted_out",
		"doubleOptedIn":    "double_opted_in",
		"allowEmptyFields": "allow_empty_fields",
		"userId":           "user_id",
		"stuckNumber":      "stuck_number",
		"markAddressed":    "mark_addressed",
		"statusCallback":   "status_callback",
		"sendAsUserId":     "send_as_user_id",
		"sendAsUserEmail":  "send_as_user_email",
		"createdFrom":      "created_from",
		"createdTo":        "created_to",
	}
	output := make(map[string]any, len(input))
	for key, value := range input {
		if value == nil {
			continue
		}
		name := names[key]
		if name == "" {
			name = key
		}
		output[name] = value
	}

	return output
}

// avochatoQueryValue mirrors JavaScript String() for the scalar query values.
func avochatoQueryValue(value any) string {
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
	case json.Number:
		return typed.String()
	default:
		return fmt.Sprint(typed)
	}
}

func avochatoStringArray(value any) ([]string, error) {
	array, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "ids must be an array of strings.")
	}
	ids := make([]string, 0, len(array))
	for _, item := range array {
		text, ok := item.(string)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "ids must be an array of strings.")
		}
		if strings.TrimSpace(text) == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "ids must contain non-empty identifiers.")
		}
		ids = append(ids, text)
	}
	if len(ids) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "ids must contain at least one identifier.")
	}

	return ids, nil
}

// avochatoEncodeComponent mirrors JavaScript encodeURIComponent, which the
// reference uses for path segments.
func avochatoEncodeComponent(value string) string {
	var builder strings.Builder
	for index := 0; index < len(value); index++ {
		character := value[index]
		if (character >= 'A' && character <= 'Z') || (character >= 'a' && character <= 'z') ||
			(character >= '0' && character <= '9') || strings.ContainsRune("-_.!~*'()", rune(character)) {
			builder.WriteByte(character)

			continue
		}
		fmt.Fprintf(&builder, "%%%02X", character)
	}

	return builder.String()
}

type avochatoProxy struct {
	executor *avochatoExecutor
}

func NewAvochatoProxy() *avochatoProxy {
	return &avochatoProxy{executor: NewAvochatoExecutor()}
}

// Proxy forwards a caller request to Avochato, adding the credential to the
// query string for reads and to the JSON body for writes.
func (p *avochatoProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	credential, err := readAvochatoCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	endpoint, err := providers.NormalizeProxyEndpoint(req.Path)
	if err != nil {
		return nil, err
	}
	target, err := url.Parse(strings.TrimRight(p.executor.baseURL, "/") + endpoint)
	if err != nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "The proxy endpoint is invalid.")
	}
	query := target.Query()
	for name, values := range req.Query {
		for _, value := range values {
			query.Add(name, value)
		}
	}
	headers := providers.ProxyRequestHeaders(req.Headers)
	method := strings.ToUpper(strings.TrimSpace(req.Method))
	if method == "" {
		method = http.MethodGet
	}

	call := providers.ProviderCall{Method: method, Headers: headers}
	if method == http.MethodGet || method == http.MethodHead {
		query.Set("auth_id", credential.AuthID)
		query.Set("auth_secret", credential.AuthSecret)
	} else {
		payload := map[string]any{}
		if len(req.Body) > 0 {
			var body any
			if err := json.Unmarshal(req.Body, &body); err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "Avochato proxy auth requires a JSON object body")
			}
			record, ok := body.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "Avochato proxy auth requires a JSON object body")
			}
			payload = record
		}
		payload["auth_id"] = credential.AuthID
		payload["auth_secret"] = credential.AuthSecret
		call.Body = payload
		headers["content-type"] = "application/json"
	}
	target.RawQuery = query.Encode()
	call.URL = target.String()

	var responseHeader http.Header
	call.ResponseHeader = &responseHeader
	raw, status, err := providers.DoProviderCall(ctx, p.executor.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, credential.AuthSecret)
	}
	raw = bytes.ReplaceAll(raw, []byte(credential.AuthSecret), []byte("[redacted]"))
	raw = bytes.ReplaceAll(raw, []byte(credential.AuthID), []byte("[redacted]"))

	return &contract.ProxyResponse{
		Status:      status,
		ContentType: responseHeader.Get("Content-Type"),
		Body:        raw,
	}, nil
}
