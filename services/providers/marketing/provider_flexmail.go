package marketing

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const flexmailBaseURL = "https://api.flexmail.eu"

// flexmailSupportedLanguages mirrors the contact languages Flexmail accepts.
var flexmailSupportedLanguages = map[string]bool{
	"nl": true, "fr": true, "de": true, "it": true, "es": true, "ru": true,
	"da": true, "se": true, "zh": true, "pt": true, "pl": true, "en": true,
	"hu": true, "bg": true, "hr": true, "cs": true, "et": true, "fi": true,
	"el": true, "ga": true, "lv": true, "lt": true, "mt": true, "ro": true,
	"sk": true, "sl": true, "uk": true, "ca": true,
}

type flexmailCredential struct {
	AccountID           string `json:"accountId"`
	PersonalAccessToken string `json:"personalAccessToken"`
}

// flexmailExecutor implements the Flexmail contact, interest, subscription and
// account actions, the API-root identity query, and the Flexmail proxy.
type flexmailExecutor struct {
	client  *http.Client
	baseURL string
}

func NewFlexmailExecutor() *flexmailExecutor {
	return &flexmailExecutor{client: http.DefaultClient, baseURL: flexmailBaseURL}
}

func (e *flexmailExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	credential, err := readFlexmailCredential(req.Credentials)
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	// Contacts.
	case "flexmail.list_contacts":
		query := url.Values{}
		if email, ok := flexmailRawString(req.Input, "email"); ok {
			query.Set("email", email)
		}
		if err := flexmailSetPageQuery(query, req.Input); err != nil {
			return nil, err
		}

		return e.collection(ctx, credential, http.MethodGet, "/contacts", query)
	case "flexmail.create_contact":
		body := map[string]any{}
		flexmailCopy(body, req.Input, "email", "source", "custom_fields")
		if err := flexmailSetTrimmed(body, req.Input, "first_name", "first_name"); err != nil {
			return nil, err
		}
		if err := flexmailSetTrimmed(body, req.Input, "name", "name"); err != nil {
			return nil, err
		}
		if err := flexmailSetLanguage(body, req.Input); err != nil {
			return nil, err
		}

		return e.created(ctx, credential, http.MethodPost, "/contacts", body)
	case "flexmail.get_contact":
		id, err := flexmailPathID(req.Input, "id")
		if err != nil {
			return nil, err
		}

		return e.resource(ctx, credential, http.MethodGet, "/contacts/"+id)
	case "flexmail.update_contact":
		id, err := flexmailPathID(req.Input, "id")
		if err != nil {
			return nil, err
		}
		body := map[string]any{}
		flexmailCopy(body, req.Input, "custom_fields")
		if err := flexmailSetTrimmed(body, req.Input, "first_name", "first_name"); err != nil {
			return nil, err
		}
		if err := flexmailSetTrimmed(body, req.Input, "name", "name"); err != nil {
			return nil, err
		}
		if err := flexmailSetLanguage(body, req.Input); err != nil {
			return nil, err
		}

		return e.resourceBody(ctx, credential, http.MethodPatch, "/contacts/"+id, body)
	case "flexmail.unsubscribe_contact":
		id, err := flexmailPathID(req.Input, "id")
		if err != nil {
			return nil, err
		}

		return e.acknowledge(ctx, credential, http.MethodPost, "/contacts/"+id+"/unsubscribe")

	// Custom fields.
	case "flexmail.list_custom_fields":
		query := url.Values{}
		if value, ok := flexmailRawString(req.Input, "type"); ok {
			query.Set("type", value)
		}
		if value, present, err := flexmailTrimmed(req.Input, "language"); err != nil {
			return nil, err
		} else if present {
			query.Set("language", value)
		}

		return e.collection(ctx, credential, http.MethodGet, "/custom-fields", query)

	// Interests.
	case "flexmail.list_interests":
		query := url.Values{}
		if value, present, err := flexmailTrimmed(req.Input, "name"); err != nil {
			return nil, err
		} else if present {
			query.Set("name", value)
		}
		for _, key := range []string{"visibility", "order_by", "order_direction"} {
			if value, ok := flexmailRawString(req.Input, key); ok {
				query.Set(key, value)
			}
		}
		if err := flexmailSetPageQuery(query, req.Input); err != nil {
			return nil, err
		}

		return e.collection(ctx, credential, http.MethodGet, "/interests", query)
	case "flexmail.create_interest":
		name, err := flexmailRequireTrimmed(req.Input, "name")
		if err != nil {
			return nil, err
		}
		body := map[string]any{"name": name}
		flexmailCopy(body, req.Input, "visibility")
		if err := flexmailSetTrimmed(body, req.Input, "label", "label"); err != nil {
			return nil, err
		}
		if err := flexmailSetTrimmed(body, req.Input, "description", "description"); err != nil {
			return nil, err
		}

		return e.created(ctx, credential, http.MethodPost, "/interests", body)
	case "flexmail.get_interest":
		id, err := flexmailPathID(req.Input, "id")
		if err != nil {
			return nil, err
		}

		return e.resource(ctx, credential, http.MethodGet, "/interests/"+id)
	case "flexmail.update_interest":
		id, err := flexmailPathID(req.Input, "id")
		if err != nil {
			return nil, err
		}
		body := map[string]any{}
		if _, present := req.Input["name"]; present {
			name, err := flexmailRequireTrimmed(req.Input, "name")
			if err != nil {
				return nil, err
			}
			body["name"] = name
		}
		flexmailCopy(body, req.Input, "visibility")
		if err := flexmailSetTrimmed(body, req.Input, "label", "label"); err != nil {
			return nil, err
		}
		if err := flexmailSetTrimmed(body, req.Input, "description", "description"); err != nil {
			return nil, err
		}

		return e.resourceBody(ctx, credential, http.MethodPatch, "/interests/"+id, body)
	case "flexmail.delete_interest":
		id, err := flexmailPathID(req.Input, "id")
		if err != nil {
			return nil, err
		}

		return e.acknowledge(ctx, credential, http.MethodDelete, "/interests/"+id)

	// Contact interest subscriptions.
	case "flexmail.list_contact_interest_subscriptions":
		id, err := flexmailPathID(req.Input, "id")
		if err != nil {
			return nil, err
		}

		return e.collection(ctx, credential, http.MethodGet, "/contacts/"+id+"/interest-subscriptions", nil)
	case "flexmail.add_contact_interest_subscription":
		contactID, err := flexmailPathID(req.Input, "contactId")
		if err != nil {
			return nil, err
		}
		interestID, err := flexmailRequiredValue(req.Input, "interestId")
		if err != nil {
			return nil, err
		}

		return e.created(ctx, credential, http.MethodPost, "/contacts/"+contactID+"/interest-subscriptions", map[string]any{"interest_id": interestID})
	case "flexmail.remove_contact_interest_subscription":
		contactID, err := flexmailPathID(req.Input, "contactId")
		if err != nil {
			return nil, err
		}
		interestID, err := flexmailPathID(req.Input, "interestId")
		if err != nil {
			return nil, err
		}

		return e.acknowledge(ctx, credential, http.MethodDelete, "/contacts/"+contactID+"/interest-subscriptions/"+interestID)

	// Contact preferences.
	case "flexmail.list_contact_preferences":
		id, err := flexmailPathID(req.Input, "id")
		if err != nil {
			return nil, err
		}

		return e.collection(ctx, credential, http.MethodGet, "/contacts/"+id+"/preferences", nil)
	case "flexmail.add_contact_preference_subscription":
		contactID, err := flexmailRequiredValue(req.Input, "contactId")
		if err != nil {
			return nil, err
		}
		preferenceID, err := flexmailRequiredValue(req.Input, "preferenceId")
		if err != nil {
			return nil, err
		}

		return e.created(ctx, credential, http.MethodPost, "/contact-preference-subscriptions", map[string]any{
			"contact_id":    contactID,
			"preference_id": preferenceID,
		})
	case "flexmail.remove_contact_preference_subscription":
		id, err := flexmailRequireTrimmed(req.Input, "id")
		if err != nil {
			return nil, err
		}

		return e.acknowledge(ctx, credential, http.MethodDelete, "/contact-preference-subscriptions/"+url.PathEscape(id))

	// Contact sources.
	case "flexmail.list_contact_sources":
		id, err := flexmailPathID(req.Input, "id")
		if err != nil {
			return nil, err
		}

		return e.collection(ctx, credential, http.MethodGet, "/contacts/"+id+"/sources", nil)

	// Account resources and collections.
	case "flexmail.list_account_contact_languages":
		return e.resource(ctx, credential, http.MethodGet, "/account-contact-languages")
	case "flexmail.list_interest_labels":
		return e.collection(ctx, credential, http.MethodGet, "/interest-labels", nil)
	case "flexmail.list_preferences":
		return e.collection(ctx, credential, http.MethodGet, "/preferences", nil)
	case "flexmail.list_segments":
		return e.collection(ctx, credential, http.MethodGet, "/segments", nil)
	case "flexmail.list_sources":
		return e.collection(ctx, credential, http.MethodGet, "/sources", nil)
	case "flexmail.get_source":
		id, err := flexmailPathID(req.Input, "id")
		if err != nil {
			return nil, err
		}

		return e.resource(ctx, credential, http.MethodGet, "/sources/"+id)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

// QueryIdentity reads the API root to prove the Basic credential works,
// reporting the Flexmail account id.
func (e *flexmailExecutor) QueryIdentity(ctx context.Context, credential string) (string, error) {
	parsed, err := readFlexmailCredential(credential)
	if err != nil {
		return "", err
	}
	raw, _, _, err := e.call(ctx, parsed, http.MethodGet, "/", nil, nil, true)
	if err != nil {
		return "", err
	}
	if _, err := providers.ProviderJSONObject(raw, "Flexmail API root response"); err != nil {
		return "", err
	}

	return parsed.AccountID, nil
}

func (e *flexmailExecutor) collection(ctx context.Context, credential flexmailCredential, method, path string, query url.Values) (any, error) {
	raw, _, status, err := e.call(ctx, credential, method, path, query, nil, false)
	if err != nil {
		return nil, err
	}
	if status == http.StatusNoContent {
		return map[string]any{"items": []any{}, "payload": map[string]any{}}, nil
	}
	payload, err := flexmailJSONPayload(raw)
	if err != nil {
		return nil, err
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Flexmail collection response was not an object.")
	}
	items := []any{}
	if embedded, ok := record["_embedded"].(map[string]any); ok {
		if list, ok := embedded["item"].([]any); ok {
			items = list
		}
	}
	output := map[string]any{"items": items, "payload": record}
	for _, key := range []string{"total", "limit", "offset"} {
		if number, ok := record[key].(float64); ok && number == math.Trunc(number) {
			output[key] = number
		}
	}

	return output, nil
}

func (e *flexmailExecutor) resource(ctx context.Context, credential flexmailCredential, method, path string) (any, error) {
	return e.resourceBody(ctx, credential, method, path, nil)
}

func (e *flexmailExecutor) resourceBody(ctx context.Context, credential flexmailCredential, method, path string, body map[string]any) (any, error) {
	raw, _, status, err := e.call(ctx, credential, method, path, nil, body, false)
	if err != nil {
		return nil, err
	}
	if status == http.StatusNoContent {
		return map[string]any{"resource": map[string]any{}}, nil
	}
	value, err := flexmailJSONPayload(raw)
	if err != nil {
		return nil, err
	}
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Flexmail resource response was not an object.")
	}

	return map[string]any{"resource": record}, nil
}

func (e *flexmailExecutor) created(ctx context.Context, credential flexmailCredential, method, path string, body map[string]any) (any, error) {
	_, header, _, err := e.call(ctx, credential, method, path, nil, body, false)
	if err != nil {
		return nil, err
	}
	output := map[string]any{}
	location := header.Get("Location")
	if location != "" {
		output["location"] = location
		if id, ok := flexmailCreatedID(location); ok {
			output["id"] = id
		}
	}

	return output, nil
}

func (e *flexmailExecutor) acknowledge(ctx context.Context, credential flexmailCredential, method, path string) (any, error) {
	if _, _, _, err := e.call(ctx, credential, method, path, nil, nil, false); err != nil {
		return nil, err
	}

	return map[string]any{"ok": true}, nil
}

// call performs one Flexmail request. validate switches 401/403 to a
// credential error, matching the upstream credential-validation phase.
func (e *flexmailExecutor) call(ctx context.Context, credential flexmailCredential, method, path string, query url.Values, body map[string]any, validate bool) ([]byte, http.Header, int, error) {
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	var header http.Header
	call := providers.ProviderCall{
		Method: method,
		URL:    target,
		Headers: map[string]string{
			"accept":        "application/hal+json, application/json",
			"authorization": flexmailAuthorization(credential),
		},
		ResponseHeader: &header,
	}
	if body != nil {
		call.Body = body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, nil, 0, providers.ProviderRedactError(err, credential.PersonalAccessToken)
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderRedactKey(flexmailErrorMessage(raw, status), credential.PersonalAccessToken)
		if validate && (status == http.StatusUnauthorized || status == http.StatusForbidden) {
			return nil, nil, status, contract.Errorf(contract.ErrCredentialInvalid, "Flexmail rejected the credential: %s", message)
		}

		return nil, nil, status, providers.ProviderStatusError(status, message)
	}

	return raw, header, status, nil
}

func readFlexmailCredential(credentials string) (flexmailCredential, error) {
	if strings.TrimSpace(credentials) == "" {
		return flexmailCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Flexmail Connection credential is required.")
	}
	var credential flexmailCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return flexmailCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Flexmail Connection credential must be a JSON object.")
	}
	credential.AccountID = strings.TrimSpace(credential.AccountID)
	credential.PersonalAccessToken = strings.TrimSpace(credential.PersonalAccessToken)
	if credential.AccountID == "" {
		return flexmailCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "accountId is required.")
	}
	if credential.PersonalAccessToken == "" {
		return flexmailCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "personalAccessToken is required.")
	}

	return credential, nil
}

func flexmailAuthorization(credential flexmailCredential) string {
	encoded := base64.StdEncoding.EncodeToString([]byte(credential.AccountID + ":" + credential.PersonalAccessToken))

	return "Basic " + encoded
}

func flexmailJSONPayload(raw []byte) (any, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return map[string]any{}, nil
	}
	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Flexmail returned invalid JSON.")
	}

	return payload, nil
}

func flexmailErrorMessage(raw []byte, status int) string {
	var record map[string]any
	if err := json.Unmarshal(raw, &record); err == nil {
		if detail, ok := record["detail"].(string); ok && detail != "" {
			return detail
		}
		if title, ok := record["title"].(string); ok && title != "" {
			return title
		}
	}

	return "Flexmail request failed with HTTP " + strconv.Itoa(status) + "."
}

// flexmailCreatedID extracts the trailing id segment of a Location header,
// as an integer when it is numeric.
func flexmailCreatedID(location string) (any, bool) {
	segments := strings.Split(location, "/")
	for index := len(segments) - 1; index >= 0; index-- {
		segment := segments[index]
		if segment == "" {
			continue
		}
		if number, err := strconv.ParseFloat(segment, 64); err == nil && number == math.Trunc(number) && !math.IsInf(number, 0) {
			return int64(number), true
		}

		return segment, true
	}

	return nil, false
}

// flexmailPathID formats a path id the way the upstream executor does
// (String(value) then encodeURIComponent) and rejects a missing id.
func flexmailPathID(input map[string]any, name string) (string, error) {
	switch value := input[name].(type) {
	case string:
		trimmed := strings.TrimSpace(value)
		if trimmed == "" {
			return "", contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
		}

		return url.PathEscape(trimmed), nil
	case float64:
		if value != math.Trunc(value) {
			return "", contract.Errorf(contract.ErrInvalidInput, "%s must be an integer.", name)
		}

		return strconv.FormatFloat(value, 'f', -1, 64), nil
	case int:
		return strconv.Itoa(value), nil
	default:
		return "", contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
	}
}

func flexmailRequiredValue(input map[string]any, name string) (any, error) {
	value, ok := input[name]
	if !ok || value == nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
	}
	if text, ok := value.(string); ok && strings.TrimSpace(text) == "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
	}

	return value, nil
}

func flexmailRawString(input map[string]any, name string) (string, bool) {
	value, ok := input[name].(string)

	return value, ok
}

// flexmailTrimmed mirrors the upstream trimOptionalString cast: a present
// non-string value is an input error, and a string is trimmed.
func flexmailTrimmed(input map[string]any, name string) (string, bool, error) {
	value, ok := input[name]
	if !ok {
		return "", false, nil
	}
	text, ok := value.(string)
	if !ok {
		return "", false, contract.Errorf(contract.ErrInvalidInput, "%s must be a string.", name)
	}

	return strings.TrimSpace(text), true, nil
}

func flexmailRequireTrimmed(input map[string]any, name string) (string, error) {
	text, present, err := flexmailTrimmed(input, name)
	if err != nil {
		return "", err
	}
	if !present || text == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
	}

	return text, nil
}

func flexmailSetTrimmed(body, input map[string]any, inputName, bodyName string) error {
	text, present, err := flexmailTrimmed(input, inputName)
	if err != nil {
		return err
	}
	if present {
		body[bodyName] = text
	}

	return nil
}

func flexmailSetLanguage(body, input map[string]any) error {
	language, present, err := flexmailTrimmed(input, "language")
	if err != nil {
		return err
	}
	if !present {
		return nil
	}
	if !flexmailSupportedLanguages[language] {
		return contract.Errorf(contract.ErrInvalidInput, "language must be one of the Flexmail supported contact languages.")
	}
	body["language"] = language

	return nil
}

func flexmailSetPageQuery(query url.Values, input map[string]any) error {
	for _, key := range []string{"limit", "offset"} {
		value, present, err := providers.ProviderOptionalInt(input, key)
		if err != nil {
			return err
		}
		if present {
			query.Set(key, strconv.Itoa(value))
		}
	}

	return nil
}

func flexmailCopy(body, input map[string]any, names ...string) {
	for _, name := range names {
		if value, ok := input[name]; ok {
			body[name] = value
		}
	}
}

// flexmailProxy forwards caller requests to the Flexmail API with the Basic
// credential applied, reusing the bounded generic proxy.
type flexmailProxy struct {
	executor *flexmailExecutor
	forward  *providers.HTTPProxyExecutor
}

func NewFlexmailProxy() *flexmailProxy {
	return &flexmailProxy{
		executor: NewFlexmailExecutor(),
		forward:  &providers.HTTPProxyExecutor{MaxResponseBytes: contract.DefaultProxyMaxResponseBytes},
	}
}

func (p *flexmailProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	credential, err := readFlexmailCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": p.executor.baseURL})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Flexmail Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	authorization := flexmailAuthorization(credential)
	executor := *p.forward
	executor.Headers = func(string) map[string]string {
		return map[string]string{
			"accept":        "application/hal+json, application/json",
			"authorization": authorization,
			"user-agent":    providers.ProviderUserAgent,
		}
	}

	return executor.Proxy(ctx, req)
}
