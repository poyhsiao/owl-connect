package marketing

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const mailersendBaseURL = "https://api.mailersend.com"

type mailersendExecutor struct {
	client  *http.Client
	baseURL string
}

func NewMailersendExecutor() *mailersendExecutor {
	return &mailersendExecutor{client: http.DefaultClient, baseURL: mailersendBaseURL}
}

func (e *mailersendExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "MailerSend", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	call := providers.ProviderCall{
		Headers: map[string]string{"Authorization": auth.HeaderValue},
	}
	var query url.Values
	switch req.ActionID {
	case "mailersend.send_email":
		if strings.TrimSpace(providers.ProviderOptionalString(req.Input, "text")) == "" &&
			strings.TrimSpace(providers.ProviderOptionalString(req.Input, "html")) == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "text or html is required.")
		}
		call.Method, call.URL, call.Body = http.MethodPost, e.baseURL+"/v1/email", req.Input
		call.ResponseHeader = &http.Header{}
	case "mailersend.list_messages":
		call.Method, call.URL = http.MethodGet, e.baseURL+"/v1/messages"
		query = url.Values{}
		setOptionalQuery(query, req.Input, map[string]string{
			"dateFrom": "date_from", "dateTo": "date_to", "status": "status", "domainId": "domain_id",
			"page": "page", "limit": "limit",
		})
	case "mailersend.get_message":
		id, err := providers.ProviderInputString(req.Input, "message_id")
		if err != nil {
			return nil, err
		}
		call.Method, call.URL = http.MethodGet, e.baseURL+"/v1/messages/"+providers.JSEncode(id)
	case "mailersend.list_domains":
		call.Method, call.URL = http.MethodGet, e.baseURL+"/v1/domains"
		query = url.Values{}
		setOptionalQuery(query, req.Input, map[string]string{"page": "page", "limit": "limit", "name": "name"})
	case "mailersend.get_domain":
		id, err := providers.ProviderInputString(req.Input, "domain_id")
		if err != nil {
			return nil, err
		}
		call.Method, call.URL = http.MethodGet, e.baseURL+"/v1/domains/"+providers.JSEncode(id)
	case "mailersend.list_domain_recipients":
		id, err := providers.ProviderInputString(req.Input, "domain_id")
		if err != nil {
			return nil, err
		}
		call.Method, call.URL = http.MethodGet, e.baseURL+"/v1/domains/"+providers.JSEncode(id)+"/recipients"
		query = url.Values{}
		setOptionalQuery(query, req.Input, map[string]string{"page": "page", "limit": "limit"})
	case "mailersend.get_domain_dns_records":
		id, err := providers.ProviderInputString(req.Input, "domain_id")
		if err != nil {
			return nil, err
		}
		call.Method, call.URL = http.MethodGet, e.baseURL+"/v1/domains/"+providers.JSEncode(id)+"/dns-records"
	case "mailersend.get_domain_verification_status":
		id, err := providers.ProviderInputString(req.Input, "domain_id")
		if err != nil {
			return nil, err
		}
		call.Method, call.URL = http.MethodGet, e.baseURL+"/v1/domains/"+providers.JSEncode(id)+"/verify"
	case "mailersend.list_templates":
		call.Method, call.URL = http.MethodGet, e.baseURL+"/v1/templates"
		query = url.Values{}
		setOptionalQuery(query, req.Input, map[string]string{"page": "page", "limit": "limit"})
	case "mailersend.get_template":
		id, err := providers.ProviderInputString(req.Input, "template_id")
		if err != nil {
			return nil, err
		}
		call.Method, call.URL = http.MethodGet, e.baseURL+"/v1/templates/"+providers.JSEncode(id)
	case "mailersend.list_sender_identities":
		call.Method, call.URL = http.MethodGet, e.baseURL+"/v1/identities"
		query = url.Values{}
		setOptionalQuery(query, req.Input, map[string]string{"page": "page", "limit": "limit", "domain_id": "domain_id"})
	case "mailersend.get_sender_identity":
		id, err := providers.ProviderInputString(req.Input, "identity_id")
		if err != nil {
			return nil, err
		}
		call.Method, call.URL = http.MethodGet, e.baseURL+"/v1/identities/"+providers.JSEncode(id)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if len(query) > 0 {
		call.URL += "?" + query.Encode()
	}

	raw, _, err := providers.ProviderRESTCall(ctx, e.client, call, "MailerSend", secret, false)
	if err != nil {
		return nil, err
	}
	if req.ActionID == "mailersend.send_email" {
		payload, err := providers.ProviderJSONValue(raw)
		if err != nil {
			return nil, providers.ProviderRedactError(err, secret)
		}
		record, _ := payload.(map[string]any)
		if record == nil {
			record = map[string]any{}
		}
		message, _ := record["message"].(string)
		if message == "" {
			message = "Accepted"
		}
		return map[string]any{"message": message, "message_id": call.ResponseHeader.Get("x-message-id"), "raw": payload}, nil
	}

	return providers.ProviderJSONObject(raw, "MailerSend response")
}
