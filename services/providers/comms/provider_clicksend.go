package comms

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

const clickSendAPIBaseURL = "https://rest.clicksend.com/v3"

// clickSendExecutor implements the ClickSend account, SMS, contact list and
// contact actions.
type clickSendExecutor struct {
	client  *http.Client
	baseURL string
}

func NewClickSendExecutor() *clickSendExecutor {
	return &clickSendExecutor{client: http.DefaultClient, baseURL: clickSendAPIBaseURL}
}

type clickSendCredential struct {
	APIKey   string `json:"apiKey"`
	Username string `json:"username"`
}

func clickSendResolveCredential(credentials string) (clickSendCredential, error) {
	apiKey, err := providers.ParseAPIKeyCredential(credentials, "ClickSend")
	if err != nil {
		return clickSendCredential{}, err
	}
	var credential clickSendCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return clickSendCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The ClickSend Connection credential must be JSON with an apiKey.")
	}
	username := strings.TrimSpace(credential.Username)
	if username == "" {
		return clickSendCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The ClickSend Connection credential needs a username.")
	}

	return clickSendCredential{APIKey: apiKey, Username: username}, nil
}

func (c clickSendCredential) authorization() string {
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(c.Username+":"+c.APIKey))
}

// redactionSecrets lists the credential forms that may appear in upstream
// errors or echoed responses, longest form first so nested replacements do not
// hide the complete header value.
func (c clickSendCredential) redactionSecrets() []string {
	authorization := c.authorization()

	return []string{authorization, strings.TrimPrefix(authorization, "Basic "), c.APIKey}
}

func (c clickSendCredential) redactError(err error) error {
	for _, secret := range c.redactionSecrets() {
		err = providers.ProviderRedactError(err, secret)
	}

	return err
}

func (c clickSendCredential) redact(message string) string {
	for _, secret := range c.redactionSecrets() {
		message = providers.ProviderRedactKey(message, secret)
	}

	return message
}

func (e *clickSendExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "clicksend.get_account", "clicksend.send_sms", "clicksend.calculate_sms_price",
		"clicksend.list_contact_lists", "clicksend.create_contact_list", "clicksend.get_contact_list",
		"clicksend.update_contact_list", "clicksend.delete_contact_list", "clicksend.list_contacts",
		"clicksend.create_contact", "clicksend.get_contact", "clicksend.update_contact",
		"clicksend.delete_contact":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	credential, err := clickSendResolveCredential(req.Credentials)
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "clicksend.get_account":
		return e.request(ctx, credential, http.MethodGet, "/account", nil, nil)
	case "clicksend.send_sms":
		return e.request(ctx, credential, http.MethodPost, "/sms/send", nil, clickSendSMSBody(req.Input))
	case "clicksend.calculate_sms_price":
		return e.request(ctx, credential, http.MethodPost, "/sms/price", nil, clickSendSMSBody(req.Input))
	case "clicksend.list_contact_lists":
		query, err := clickSendPaginationQuery(req.Input)
		if err != nil {
			return nil, err
		}
		return e.request(ctx, credential, http.MethodGet, "/lists", query, nil)
	case "clicksend.create_contact_list":
		listName, err := providers.ProviderInputString(req.Input, "list_name")
		if err != nil {
			return nil, err
		}
		return e.request(ctx, credential, http.MethodPost, "/lists", nil, map[string]any{"list_name": listName})
	case "clicksend.get_contact_list":
		listID, err := clickSendInputPositiveInteger(req.Input, "list_id")
		if err != nil {
			return nil, err
		}
		return e.request(ctx, credential, http.MethodGet, "/lists/"+strconv.Itoa(listID), nil, nil)
	case "clicksend.update_contact_list":
		listID, err := clickSendInputPositiveInteger(req.Input, "list_id")
		if err != nil {
			return nil, err
		}
		listName, err := providers.ProviderInputString(req.Input, "list_name")
		if err != nil {
			return nil, err
		}
		return e.request(ctx, credential, http.MethodPut, "/lists/"+strconv.Itoa(listID), nil, map[string]any{"list_name": listName})
	case "clicksend.delete_contact_list":
		listID, err := clickSendInputPositiveInteger(req.Input, "list_id")
		if err != nil {
			return nil, err
		}
		return e.request(ctx, credential, http.MethodDelete, "/lists/"+strconv.Itoa(listID), nil, nil)
	case "clicksend.list_contacts":
		listID, err := clickSendInputPositiveInteger(req.Input, "list_id")
		if err != nil {
			return nil, err
		}
		query, err := clickSendPaginationQuery(req.Input)
		if err != nil {
			return nil, err
		}
		return e.request(ctx, credential, http.MethodGet, "/lists/"+strconv.Itoa(listID)+"/contacts", query, nil)
	case "clicksend.create_contact":
		listID, err := clickSendInputPositiveInteger(req.Input, "list_id")
		if err != nil {
			return nil, err
		}
		contact, err := clickSendContactBody(req.Input)
		if err != nil {
			return nil, err
		}
		return e.request(ctx, credential, http.MethodPost, "/lists/"+strconv.Itoa(listID)+"/contacts", nil, contact)
	case "clicksend.get_contact":
		listID, contactID, err := clickSendContactIDs(req.Input)
		if err != nil {
			return nil, err
		}
		return e.request(ctx, credential, http.MethodGet, "/lists/"+strconv.Itoa(listID)+"/contacts/"+strconv.Itoa(contactID), nil, nil)
	case "clicksend.update_contact":
		listID, contactID, err := clickSendContactIDs(req.Input)
		if err != nil {
			return nil, err
		}
		contact, err := clickSendContactBody(req.Input)
		if err != nil {
			return nil, err
		}
		return e.request(ctx, credential, http.MethodPut, "/lists/"+strconv.Itoa(listID)+"/contacts/"+strconv.Itoa(contactID), nil, contact)
	default: // clicksend.delete_contact
		listID, contactID, err := clickSendContactIDs(req.Input)
		if err != nil {
			return nil, err
		}
		return e.request(ctx, credential, http.MethodDelete, "/lists/"+strconv.Itoa(listID)+"/contacts/"+strconv.Itoa(contactID), nil, nil)
	}
}

func (e *clickSendExecutor) request(ctx context.Context, credential clickSendCredential, method, path string, query url.Values, body map[string]any) (map[string]any, error) {
	target := strings.TrimRight(e.baseURL, "/") + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	authorization := credential.authorization()
	call := providers.ProviderCall{
		Method:  method,
		URL:     target,
		Headers: map[string]string{"authorization": authorization},
	}
	if body != nil {
		call.Body = body
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, credential.redactError(err)
	}
	payload := clickSendPayload(raw)
	if status < 200 || status >= 300 {
		message := clickSendErrorMessage(payload)
		if message == "" {
			message = http.StatusText(status)
		}
		if message == "" {
			message = "ClickSend request failed"
		}
		return nil, providers.ProviderStatusError(status, credential.redact(message))
	}

	return clickSendEnvelope(payload), nil
}

func clickSendPayload(raw []byte) any {
	if strings.TrimSpace(string(raw)) == "" {
		return nil
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return string(raw)
	}

	return value
}

func clickSendEnvelope(payload any) map[string]any {
	record, ok := payload.(map[string]any)
	if !ok {
		return map[string]any{"data": payload, "raw": map[string]any{}}
	}
	out := map[string]any{"raw": record}
	if code := clickSendOptionalString(record["response_code"]); code != "" {
		out["responseCode"] = code
	}
	if message := clickSendOptionalString(record["response_msg"]); message != "" {
		out["responseMessage"] = message
	}
	if data, ok := record["data"]; ok {
		out["data"] = data
	}

	return out
}

func clickSendErrorMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text)
		}
		return ""
	}
	for _, key := range []string{"response_msg", "message", "error"} {
		if text := clickSendOptionalString(record[key]); text != "" {
			return text
		}
	}

	return ""
}

func clickSendOptionalString(value any) string {
	switch typed := value.(type) {
	case string:
		return strings.TrimSpace(typed)
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	}

	return ""
}

func clickSendSMSBody(input map[string]any) map[string]any {
	body := map[string]any{}
	if messages, ok := input["messages"]; ok {
		body["messages"] = messages
	}
	if shorten, ok := input["shorten_urls"]; ok {
		body["shorten_urls"] = shorten
	}

	return body
}

func clickSendPaginationQuery(input map[string]any) (url.Values, error) {
	query := url.Values{}
	for _, field := range []string{"page", "limit"} {
		value, ok, err := providers.ProviderOptionalInt(input, field)
		if err != nil {
			return nil, err
		}
		if ok {
			query.Set(field, strconv.Itoa(value))
		}
	}

	return query, nil
}

func clickSendInputPositiveInteger(input map[string]any, field string) (int, error) {
	value, ok, err := providers.ProviderOptionalInt(input, field)
	if err != nil {
		return 0, err
	}
	if !ok || value <= 0 {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", field)
	}

	return value, nil
}

func clickSendContactIDs(input map[string]any) (int, int, error) {
	listID, err := clickSendInputPositiveInteger(input, "list_id")
	if err != nil {
		return 0, 0, err
	}
	contactID, err := clickSendInputPositiveInteger(input, "contact_id")

	return listID, contactID, err
}

func clickSendContactBody(input map[string]any) (map[string]any, error) {
	contact, ok := input["contact"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "contact must be an object.")
	}

	return contact, nil
}

type clickSendProxy struct {
	forward *providers.HTTPProxyExecutor
	baseURL string
}

func NewClickSendProxy() *clickSendProxy {
	return &clickSendProxy{
		forward: &providers.HTTPProxyExecutor{MaxResponseBytes: contract.DefaultProxyMaxResponseBytes},
		baseURL: clickSendAPIBaseURL,
	}
}

// Proxy forwards caller requests to the ClickSend API with Basic auth built
// from the API username and key.
func (p *clickSendProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	credential, err := clickSendResolveCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	authorization := credential.authorization()
	forward := *p.forward
	forward.Headers = func(string) map[string]string {
		return map[string]string{"authorization": authorization}
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": p.baseURL, "apiKey": credential.APIKey})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The ClickSend Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	response, err := forward.Proxy(ctx, req)
	if err != nil {
		return nil, credential.redactError(err)
	}
	if response != nil {
		response.Body = []byte(credential.redact(string(response.Body)))
	}

	return response, nil
}
