package marketing

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const mauticMaxResponseBytes = 10 * 1024 * 1024

type mauticCredential struct {
	BaseURL  string `json:"baseUrl"`
	Username string `json:"username"`
	Password string `json:"password"`
}

// mauticExecutor implements the Mautic contact and segment actions, the user
// identity query, and the Mautic proxy.
type mauticExecutor struct {
	client              *http.Client
	AllowPrivateNetwork bool
}

func NewMauticExecutor() *mauticExecutor {
	return &mauticExecutor{client: http.DefaultClient, AllowPrivateNetwork: providers.AllowPrivateNetwork()}
}

func (e *mauticExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	credential, err := e.readCredential(req.Credentials)
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "mautic.list_contacts":
		payload, err := e.request(ctx, credential, "contacts", http.MethodGet, mauticListQuery(req.Input), nil, false)
		if err != nil {
			return nil, err
		}
		contacts, err := mauticEntityCollection(mauticObjectValue(payload, "contacts"), "contacts")
		if err != nil {
			return nil, err
		}
		return map[string]any{"contacts": contacts, "total": mauticCollectionTotal(payload, len(contacts))}, nil
	case "mautic.get_contact":
		contactID, err := mauticEntityID(req.Input["contactId"], "contactId")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, credential, "contacts/"+contactID, http.MethodGet, nil, nil, false)
		if err != nil {
			return nil, err
		}
		contact, err := mauticResponseObject(mauticObjectValue(payload, "contact"), "contact")
		return map[string]any{"contact": contact}, err
	case "mautic.create_contact":
		fields, err := mauticInputFields(req.Input["fields"])
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, credential, "contacts/new", http.MethodPost, nil, fields, false)
		if err != nil {
			return nil, err
		}
		contact, err := mauticResponseObject(mauticObjectValue(payload, "contact"), "contact")
		return map[string]any{"contact": contact}, err
	case "mautic.update_contact":
		contactID, err := mauticEntityID(req.Input["contactId"], "contactId")
		if err != nil {
			return nil, err
		}
		fields, err := mauticInputFields(req.Input["fields"])
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, credential, "contacts/"+contactID+"/edit", http.MethodPatch, nil, fields, false)
		if err != nil {
			return nil, err
		}
		contact, err := mauticResponseObject(mauticObjectValue(payload, "contact"), "contact")
		return map[string]any{"contact": contact}, err
	case "mautic.delete_contact":
		contactID, err := mauticEntityID(req.Input["contactId"], "contactId")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, credential, "contacts/"+contactID+"/delete", http.MethodDelete, nil, nil, false)
		if err != nil {
			return nil, err
		}
		contact, err := mauticResponseObject(mauticObjectValue(payload, "contact"), "contact")
		return map[string]any{"contact": contact}, err
	case "mautic.list_segments":
		payload, err := e.request(ctx, credential, "segments", http.MethodGet, mauticListQuery(req.Input), nil, false)
		if err != nil {
			return nil, err
		}
		segments, err := mauticEntityCollection(mauticObjectValue(payload, "lists"), "segments")
		if err != nil {
			return nil, err
		}
		return map[string]any{"segments": segments, "total": mauticCollectionTotal(payload, len(segments))}, nil
	case "mautic.add_contact_to_segment", "mautic.remove_contact_from_segment":
		operation := "add"
		if req.ActionID == "mautic.remove_contact_from_segment" {
			operation = "remove"
		}
		segmentID, err := mauticEntityID(req.Input["segmentId"], "segmentId")
		if err != nil {
			return nil, err
		}
		contactID, err := mauticEntityID(req.Input["contactId"], "contactId")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, credential, "segments/"+segmentID+"/contact/"+contactID+"/"+operation, http.MethodPost, nil, nil, false)
		if err != nil {
			return nil, err
		}
		if !mauticSuccess(payload["success"]) {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Mautic did not confirm the segment membership %s operation.", operation)
		}
		return map[string]any{"success": true, "segmentId": segmentID, "contactId": contactID}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

// QueryIdentity reads the current user to prove the credential works.
func (e *mauticExecutor) QueryIdentity(ctx context.Context, credential string) (string, error) {
	parsed, err := e.readCredential(credential)
	if err != nil {
		return "", err
	}
	payload, err := e.request(ctx, parsed, "users/self", http.MethodGet, nil, nil, true)
	if err != nil {
		return "", err
	}
	user, _ := payload["user"].(map[string]any)
	if user == nil {
		user = payload
	}
	id := ""
	switch value := user["id"].(type) {
	case float64:
		if value == float64(int64(value)) {
			id = strconv.FormatInt(int64(value), 10)
		}
	case string:
		id = value
	}
	if id == "" {
		id = parsed.Username
	}

	return "mautic:" + parsed.BaseURL + ":" + id, nil
}

func (e *mauticExecutor) readCredential(credentials string) (mauticCredential, error) {
	if strings.TrimSpace(credentials) == "" {
		return mauticCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Mautic Connection credential is required.")
	}
	var credential mauticCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return mauticCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Mautic Connection credential must be a JSON object.")
	}
	baseURL, err := e.normalizeBaseURL(credential.BaseURL)
	if err != nil {
		return mauticCredential{}, err
	}
	credential.BaseURL = baseURL
	credential.Username = strings.TrimSpace(credential.Username)
	if credential.Username == "" || credential.Password == "" {
		return mauticCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Mautic Connection credential needs username and password.")
	}

	return credential, nil
}

// normalizeBaseURL returns the Mautic API root, always ending in /api/.
func (e *mauticExecutor) normalizeBaseURL(value string) (string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Mautic Connection credential needs baseUrl.")
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Mautic Connection baseUrl must be an absolute URL.")
	}
	if parsed.Scheme != "https" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Mautic Connection baseUrl must use https because Mautic Basic Auth sends reusable credentials.")
	}
	if parsed.User != nil {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Mautic Connection baseUrl must not include credentials.")
	}
	if !e.AllowPrivateNetwork {
		if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
			return "", contract.Errorf(contract.ErrCredentialInvalid, "The Mautic Connection baseUrl must not target a private address.")
		}
	}
	path := strings.TrimRight(parsed.Path, "/")
	if !strings.HasSuffix(path, "/api") {
		path += "/api"
	}

	return parsed.Scheme + "://" + parsed.Host + path + "/", nil
}

func (e *mauticExecutor) request(ctx context.Context, credential mauticCredential, path, method string, query url.Values, body map[string]any, validate bool) (map[string]any, error) {
	target := credential.BaseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method,
		URL:    target,
		Body:   body,
		Headers: map[string]string{
			"accept":        "application/json",
			"authorization": "Basic " + base64.StdEncoding.EncodeToString([]byte(credential.Username+":"+credential.Password)),
		},
	})
	if err != nil {
		return nil, err
	}
	payload, parseErr := mauticPayload(raw)
	if status < 200 || status >= 300 {
		return nil, mauticError(status, payload, validate)
	}
	if parseErr != nil {
		return nil, parseErr
	}

	return payload, nil
}

func mauticPayload(raw []byte) (map[string]any, error) {
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Mautic returned an empty response.")
	}
	var payload any
	if err := json.Unmarshal([]byte(text), &payload); err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Mautic returned invalid JSON.")
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Mautic returned a non-object JSON response.")
	}

	return record, nil
}

func mauticError(status int, payload map[string]any, validate bool) error {
	message := mauticErrorMessage(payload)
	if message == "" {
		message = "Mautic request failed with HTTP " + strconv.Itoa(status) + "."
	}
	if validate && (status == http.StatusUnauthorized || status == http.StatusForbidden) {
		return contract.Errorf(contract.ErrCredentialInvalid, "Mautic username or password is invalid, Basic Auth is disabled, or the user cannot access the API.")
	}
	if status == http.StatusUnauthorized {
		return providers.ProviderStatusError(status, message)
	}
	if status == http.StatusForbidden {
		return providers.ProviderStatusError(status, "The connected Mautic user does not have permission to perform this action")
	}
	if validate && status >= 400 && status < 500 {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	if status == http.StatusNotFound {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}

func mauticErrorMessage(payload map[string]any) string {
	if payload == nil {
		return ""
	}
	for _, field := range []string{"message", "error"} {
		if text, ok := payload[field].(string); ok && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text)
		}
	}
	if errors, ok := payload["errors"].([]any); ok {
		for _, item := range errors {
			record, _ := item.(map[string]any)
			if text, ok := record["message"].(string); ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
		}
	}

	return ""
}

func mauticObjectValue(payload map[string]any, key string) any {
	value, ok := payload[key]
	if !ok {
		return nil
	}

	return value
}

func mauticResponseObject(value any, label string) (map[string]any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Mautic returned invalid %s data.", label)
	}

	return record, nil
}

func mauticEntityCollection(value any, label string) ([]any, error) {
	var items []any
	if array, ok := value.([]any); ok {
		items = array
	} else {
		record, ok := value.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Mautic returned invalid %s data.", label)
		}
		items = make([]any, 0, len(record))
		for _, item := range record {
			items = append(items, item)
		}
	}
	out := make([]any, 0, len(items))
	for _, item := range items {
		if _, ok := item.(map[string]any); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Mautic returned invalid %s data.", label)
		}
		out = append(out, item)
	}

	return out, nil
}

func mauticCollectionTotal(payload map[string]any, fallback int) int {
	if number, ok := payload["total"].(float64); ok && number == float64(int64(number)) && number >= 0 {
		return int(number)
	}

	return fallback
}

func mauticEntityID(value any, field string) (string, error) {
	number, ok := value.(float64)
	if !ok || number < 1 || number != float64(int64(number)) {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", field)
	}

	return strconv.FormatInt(int64(number), 10), nil
}

func mauticInputFields(value any) (map[string]any, error) {
	fields, ok := value.(map[string]any)
	if !ok || len(fields) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "fields must contain at least one contact field.")
	}

	return fields, nil
}

func mauticListQuery(input map[string]any) url.Values {
	query := url.Values{}
	for field, name := range map[string]string{
		"search": "search", "start": "start", "limit": "limit",
		"orderBy": "orderBy", "orderByDir": "orderByDir",
	} {
		switch value := input[field].(type) {
		case string:
			query.Set(name, value)
		case float64:
			query.Set(name, strconv.FormatFloat(value, 'f', -1, 64))
		}
	}
	if published, ok := input["publishedOnly"].(bool); ok && published {
		query.Set("published", "1")
	}

	return query
}

func mauticSuccess(value any) bool {
	switch typed := value.(type) {
	case bool:
		return typed
	case float64:
		return typed == 1
	case string:
		return typed == "1"
	default:
		return false
	}
}

// mauticProxy forwards caller requests to the Mautic API with Basic auth,
// reusing the bounded generic proxy.
type mauticProxy struct {
	executor *mauticExecutor
	forward  *providers.HTTPProxyExecutor
}

func NewMauticProxy() *mauticProxy {
	return &mauticProxy{
		executor: NewMauticExecutor(),
		forward: &providers.HTTPProxyExecutor{
			MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
			Authorize: func(apiKey string) (string, string) {
				return "Authorization", "Basic " + apiKey
			},
		},
	}
}

func (p *mauticProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	credential, err := p.executor.readCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{
		"baseUrl": credential.BaseURL,
		"apiKey":  base64.StdEncoding.EncodeToString([]byte(credential.Username + ":" + credential.Password)),
	})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Mautic Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return p.forward.Proxy(ctx, req)
}
