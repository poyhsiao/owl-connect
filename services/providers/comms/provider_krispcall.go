package comms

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

const (
	krispcallAPIBaseURL   = "https://api.krispcall.com"
	krispcallTokenBaseURL = "https://app-login.krispcall.com/api/login/oauth/access_token"
)

type krispcallCredential struct {
	ClientID     string `json:"clientId"`
	ClientSecret string `json:"clientSecret"`
}

// krispcallExecutor implements the KrispCall contact and workspace actions,
// the workspace identity query, and the KrispCall proxy.
type krispcallExecutor struct {
	client   *http.Client
	apiURL   string
	tokenURL string
}

func NewKrispcallExecutor() *krispcallExecutor {
	return &krispcallExecutor{client: http.DefaultClient, apiURL: krispcallAPIBaseURL, tokenURL: krispcallTokenBaseURL}
}

func (e *krispcallExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	credential, err := readKrispcallCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	token, err := e.accessToken(ctx, credential, false)
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "krispcall.get_workspace":
		payload, err := e.request(ctx, token, http.MethodGet, "/api/v1/workspace", nil, nil, "get workspace", false)
		if err != nil {
			return nil, err
		}
		workspace, err := krispcallResponseObject(payload.data, "KrispCall workspace response is missing data")
		if err != nil {
			return nil, err
		}
		return map[string]any{"workspace": krispcallWorkspace(workspace), "raw": payload.raw}, nil
	case "krispcall.list_contacts":
		payload, err := e.request(ctx, token, http.MethodGet, "/api/v1/contacts", krispcallListQuery(req.Input), nil, "list contacts", false)
		if err != nil {
			return nil, err
		}
		contacts, err := krispcallObjectList(payload.data, "KrispCall contact list response is missing data")
		if err != nil {
			return nil, err
		}
		return map[string]any{"contacts": krispcallMapAll(contacts, krispcallContact), "metadata": krispcallMetadata(payload.metadata), "raw": payload.raw}, nil
	case "krispcall.get_contact":
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, token, http.MethodGet, "/api/v1/contacts/"+url.PathEscape(id), nil, nil, "get contact", false)
		if err != nil {
			return nil, err
		}
		contact, err := krispcallResponseObject(payload.data, "KrispCall contact response is missing data")
		if err != nil {
			return nil, err
		}
		return map[string]any{"contact": krispcallContact(contact), "raw": payload.raw}, nil
	case "krispcall.create_contact":
		body, err := krispcallContactBody(req.Input, true)
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, token, http.MethodPost, "/api/v1/contacts", nil, body, "create contact", false)
		if err != nil {
			return nil, err
		}
		contact, err := krispcallResponseObject(payload.data, "KrispCall create contact response is missing data")
		if err != nil {
			return nil, err
		}
		return map[string]any{"contact": krispcallContact(contact), "raw": payload.raw}, nil
	case "krispcall.update_contact":
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		body, err := krispcallContactBody(req.Input, false)
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, token, http.MethodPut, "/api/v1/contacts/"+url.PathEscape(id), nil, body, "update contact", false)
		if err != nil {
			return nil, err
		}
		contact, err := krispcallResponseObject(payload.data, "KrispCall update contact response is missing data")
		if err != nil {
			return nil, err
		}
		return map[string]any{"contact": krispcallContact(contact), "raw": payload.raw}, nil
	case "krispcall.delete_contact":
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, token, http.MethodDelete, "/api/v1/contacts/"+url.PathEscape(id), nil, nil, "delete contact", false)
		if err != nil {
			return nil, err
		}
		return map[string]any{"result": payload.data, "raw": payload.raw}, nil
	case "krispcall.list_members":
		payload, err := e.request(ctx, token, http.MethodGet, "/api/v1/workspace/members", krispcallListQuery(req.Input), nil, "list members", false)
		if err != nil {
			return nil, err
		}
		members, err := krispcallObjectList(payload.data, "KrispCall member list response is missing data")
		if err != nil {
			return nil, err
		}
		return map[string]any{"members": krispcallMapAll(members, krispcallMember), "metadata": krispcallMetadata(payload.metadata), "raw": payload.raw}, nil
	case "krispcall.get_member":
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, token, http.MethodGet, "/api/v1/workspace/members/"+url.PathEscape(id), nil, nil, "get member", false)
		if err != nil {
			return nil, err
		}
		member, err := krispcallResponseObject(payload.data, "KrispCall member response is missing data")
		if err != nil {
			return nil, err
		}
		return map[string]any{"member": krispcallMember(member), "raw": payload.raw}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

// QueryIdentity exchanges the client credentials and reads the workspace.
func (e *krispcallExecutor) QueryIdentity(ctx context.Context, credential string) (string, error) {
	parsed, err := readKrispcallCredential(credential)
	if err != nil {
		return "", err
	}
	token, err := e.accessToken(ctx, parsed, true)
	if err != nil {
		return "", err
	}
	payload, err := e.request(ctx, token, http.MethodGet, "/api/v1/workspace", nil, nil, "get workspace", true)
	if err != nil {
		return "", err
	}
	workspace, err := krispcallResponseObject(payload.data, "KrispCall workspace response is missing data")
	if err != nil {
		return "", err
	}
	normalized := krispcallWorkspace(workspace)
	if id, ok := normalized["id"].(string); ok && id != "" {
		return "krispcall:" + id, nil
	}

	return "krispcall:" + parsed.ClientID, nil
}

func readKrispcallCredential(credentials string) (krispcallCredential, error) {
	if strings.TrimSpace(credentials) == "" {
		return krispcallCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The KrispCall Connection credential is required.")
	}
	var credential krispcallCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return krispcallCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The KrispCall Connection credential must be a JSON object.")
	}
	credential.ClientID = strings.TrimSpace(credential.ClientID)
	credential.ClientSecret = strings.TrimSpace(credential.ClientSecret)
	if credential.ClientID == "" || credential.ClientSecret == "" {
		return krispcallCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The KrispCall Connection credential needs clientId and clientSecret.")
	}

	return credential, nil
}

func (e *krispcallExecutor) accessToken(ctx context.Context, credential krispcallCredential, validate bool) (string, error) {
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodPost,
		URL:    e.tokenURL,
		Form: url.Values{
			"grant_type":    {"client_credentials"},
			"client_id":     {credential.ClientID},
			"client_secret": {credential.ClientSecret},
		},
		Headers: map[string]string{"accept": "application/json"},
	})
	if err != nil {
		return "", err
	}
	if status < 200 || status >= 300 {
		return "", krispcallError(status, krispcallPayload(raw), "access token exchange", validate)
	}
	record, ok := krispcallPayload(raw).(map[string]any)
	if !ok {
		return "", contract.Errorf(contract.ErrProviderRequest, "KrispCall access token response must be an object.")
	}
	token, _ := record["access_token"].(string)
	if token == "" {
		return "", contract.Errorf(contract.ErrProviderRequest, "KrispCall access token is missing.")
	}

	return token, nil
}

type krispcallEnvelope struct {
	data     any
	metadata map[string]any
	raw      map[string]any
}

func (e *krispcallExecutor) request(ctx context.Context, token, method, path string, query url.Values, body map[string]any, operation string, validate bool) (krispcallEnvelope, error) {
	target := e.apiURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: map[string]string{"accept": "application/json", "authorization": "JWT " + token},
	})
	if err != nil {
		return krispcallEnvelope{}, err
	}
	payload := krispcallPayload(raw)
	if status < 200 || status >= 300 {
		return krispcallEnvelope{}, krispcallError(status, payload, operation, validate)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return krispcallEnvelope{}, contract.Errorf(contract.ErrProviderRequest, "KrispCall %s response is missing data", operation)
	}
	data, ok := record["data"]
	if !ok {
		return krispcallEnvelope{}, contract.Errorf(contract.ErrProviderRequest, "KrispCall %s response is missing data", operation)
	}
	metadata, _ := record["metadata"].(map[string]any)

	return krispcallEnvelope{data: data, metadata: metadata, raw: record}, nil
}

func krispcallPayload(raw []byte) any {
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return nil
	}
	var payload any
	if err := json.Unmarshal([]byte(text), &payload); err != nil {
		return text
	}

	return payload
}

func krispcallError(status int, payload any, operation string, validate bool) error {
	message := krispcallErrorMessage(payload)
	if message == "" {
		message = "KrispCall " + operation + " failed."
	}
	if validate && (status == http.StatusUnauthorized || status == http.StatusForbidden) {
		return contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
	}
	if status < 400 {
		status = http.StatusBadGateway
	}

	return providers.ProviderStatusError(status, message)
}

func krispcallErrorMessage(payload any) string {
	if text, ok := payload.(string); ok {
		return strings.TrimSpace(text)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, field := range []string{"detail", "message", "error"} {
		if text, ok := record[field].(string); ok && text != "" {
			return text
		}
	}

	return ""
}

func krispcallResponseObject(value any, message string) (map[string]any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s", message)
	}

	return record, nil
}

func krispcallObjectList(value any, message string) ([]map[string]any, error) {
	array, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s", message)
	}
	out := make([]map[string]any, 0, len(array))
	for _, item := range array {
		record, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "%s", message)
		}
		out = append(out, record)
	}

	return out, nil
}

func krispcallMapAll(values []map[string]any, normalize func(map[string]any) map[string]any) []any {
	out := make([]any, 0, len(values))
	for _, value := range values {
		out = append(out, normalize(value))
	}

	return out
}

func krispcallWorkspace(input map[string]any) map[string]any {
	return map[string]any{
		"id":          krispcallNullableString(input["id"]),
		"title":       krispcallNullableString(input["title"]),
		"name":        krispcallNullableString(input["name"]),
		"status":      krispcallNullableString(input["status"]),
		"kycVerified": krispcallOptionalBoolean(input["kyc_verified"]),
		"raw":         input,
	}
}

func krispcallContact(input map[string]any) map[string]any {
	return map[string]any{
		"id":             krispcallNullableString(input["id"]),
		"contact":        krispcallNullableString(input["contact"]),
		"name":           krispcallNullableString(input["name"]),
		"email":          krispcallNullableString(input["email"]),
		"company":        krispcallNullableString(input["company"]),
		"address":        krispcallNullableString(input["address"]),
		"country":        krispcallNullableString(input["country"]),
		"status":         krispcallNullableString(input["status"]),
		"visibility":     krispcallNullableString(input["visibility"]),
		"blocked":        krispcallOptionalBoolean(input["blocked"]),
		"favourite":      krispcallOptionalBoolean(input["favourite"]),
		"secondaryPhone": krispcallStringList(input["secondary_phone"]),
		"secondaryEmail": krispcallStringList(input["secondary_email"]),
		"tags":           krispcallStringList(input["tags"]),
		"raw":            input,
	}
}

func krispcallMember(input map[string]any) map[string]any {
	workspace, _ := input["workspace"].(map[string]any)
	if workspace == nil {
		workspace = map[string]any{}
	}

	return map[string]any{
		"id":          krispcallNullableString(input["id"]),
		"email":       krispcallNullableString(input["email"]),
		"firstName":   krispcallNullableString(input["first_name"]),
		"lastName":    krispcallNullableString(input["last_name"]),
		"dateOfBirth": krispcallNullableString(input["date_of_birth"]),
		"gender":      krispcallNullableString(input["gender"]),
		"workspace":   workspace,
		"raw":         input,
	}
}

func krispcallMetadata(input map[string]any) any {
	if input == nil {
		return nil
	}

	return map[string]any{
		"size":       krispcallNullableInteger(input["size"]),
		"page":       krispcallNullableInteger(input["page"]),
		"totalCount": krispcallNullableInteger(input["total_count"]),
		"raw":        input,
	}
}

func krispcallNullableString(value any) any {
	if text, ok := value.(string); ok && text != "" {
		return text
	}
	switch typed := value.(type) {
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(typed)
	}

	return nil
}

func krispcallNullableInteger(value any) any {
	if number, ok := value.(float64); ok && number == float64(int64(number)) {
		return int64(number)
	}

	return nil
}

func krispcallOptionalBoolean(value any) any {
	if flag, ok := value.(bool); ok {
		return flag
	}

	return nil
}

func krispcallStringList(value any) []any {
	array, ok := value.([]any)
	if !ok {
		return []any{}
	}
	out := make([]any, 0, len(array))
	for _, item := range array {
		if text, ok := item.(string); ok {
			out = append(out, text)
		}
	}

	return out
}

func krispcallOptionalStringList(value any) any {
	if _, ok := value.([]any); !ok {
		return nil
	}

	return krispcallStringList(value)
}

func krispcallContactBody(input map[string]any, requireContact bool) (map[string]any, error) {
	body := map[string]any{}
	if requireContact {
		contact, err := providers.ProviderInputString(input, "contact")
		if err != nil {
			return nil, err
		}
		body["contact"] = contact
	} else if contact, ok := input["contact"].(string); ok {
		body["contact"] = contact
	}
	for field, name := range map[string]string{
		"country": "country", "name": "name", "email": "email", "company": "company", "address": "address",
	} {
		if text, ok := input[field].(string); ok {
			body[name] = text
		}
	}
	for field, name := range map[string]string{
		"tags": "tags", "secondaryPhone": "secondary_phone", "secondaryEmail": "secondary_email",
	} {
		if value := krispcallOptionalStringList(input[field]); value != nil {
			body[name] = value
		}
	}

	return body, nil
}

func krispcallListQuery(input map[string]any) url.Values {
	query := url.Values{}
	for field, name := range map[string]string{"page": "page", "size": "size"} {
		if number, ok, err := providers.ProviderOptionalInt(input, field); err == nil && ok {
			query.Set(name, strconv.Itoa(number))
		}
	}

	return query
}

// krispcallProxy forwards caller requests to the KrispCall API with a freshly
// minted JWT, reusing the bounded generic proxy.
type krispcallProxy struct {
	executor *krispcallExecutor
	forward  *providers.HTTPProxyExecutor
}

func NewKrispcallProxy() *krispcallProxy {
	return &krispcallProxy{
		executor: NewKrispcallExecutor(),
		forward: &providers.HTTPProxyExecutor{
			MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
			Authorize: func(apiKey string) (string, string) {
				return "Authorization", "JWT " + apiKey
			},
		},
	}
}

func (p *krispcallProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	credential, err := readKrispcallCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	token, err := p.executor.accessToken(ctx, credential, false)
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": p.executor.apiURL, "apiKey": token})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The KrispCall Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return p.forward.Proxy(ctx, req)
}
