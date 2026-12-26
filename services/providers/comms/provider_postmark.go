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

const postmarkAPIBaseURL = "https://api.postmarkapp.com"

type postmarkExecutor struct {
	client  *http.Client
	baseURL string
}

func NewPostmarkExecutor() *postmarkExecutor {
	return &postmarkExecutor{client: http.DefaultClient, baseURL: postmarkAPIBaseURL}
}

func (e *postmarkExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Postmark", providers.APIKeyHeader("x-postmark-server-token", ""))
	if err != nil {
		return nil, err
	}
	var method, path string
	var query url.Values
	var body any
	notFoundAsInvalidInput := false
	switch req.ActionID {
	case "postmark.get_server":
		method, path = http.MethodGet, "/server"
	case "postmark.send_email":
		for _, key := range []string{"From", "To", "Subject"} {
			if _, err := providers.ProviderInputString(req.Input, key); err != nil {
				return nil, err
			}
		}
		method, path, body = http.MethodPost, "/email", postmarkCompact(req.Input)
	case "postmark.send_email_with_template":
		for _, key := range []string{"From", "To"} {
			if _, err := providers.ProviderInputString(req.Input, key); err != nil {
				return nil, err
			}
		}
		if _, ok := req.Input["TemplateModel"]; !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "TemplateModel is required.")
		}
		method, path, body = http.MethodPost, "/email/withTemplate", postmarkCompact(req.Input)
	case "postmark.send_batch_with_templates":
		method, path = http.MethodPost, "/email/batchWithTemplates"
		if req.Input["Messages"] == nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Messages is required.")
		}
		body = map[string]any{"Messages": req.Input["Messages"]}
	case "postmark.search_outbound_messages":
		method, path = http.MethodGet, "/messages/outbound"
		query = postmarkSearchQuery(req.Input)
	case "postmark.get_outbound_message_details":
		id, err := providers.ProviderInputString(req.Input, "messageId")
		if err != nil {
			return nil, err
		}
		method, path, notFoundAsInvalidInput = http.MethodGet, "/messages/outbound/"+providers.JSEncode(id)+"/details", true
	case "postmark.get_bounces":
		method, path = http.MethodGet, "/bounces"
		query = postmarkCompactQuery(req.Input, []string{"count", "offset", "type", "inactive", "emailFilter", "messageID", "mailboxHash", "tag", "todate", "fromdate"})
	case "postmark.list_templates":
		method, path = http.MethodGet, "/templates"
		query = postmarkCompactQuery(req.Input, []string{"count", "offset", "TemplateType", "LayoutTemplate"})
	case "postmark.get_template":
		id, err := postmarkPathString(req.Input, "templateIdOrAlias")
		if err != nil {
			return nil, err
		}
		method, path, notFoundAsInvalidInput = http.MethodGet, "/templates/"+providers.JSEncode(id), true
	case "postmark.create_template":
		if _, err := providers.ProviderInputString(req.Input, "Name"); err != nil {
			return nil, err
		}
		method, path, body = http.MethodPost, "/templates", postmarkCompact(req.Input)
	case "postmark.edit_template":
		id, err := postmarkPathString(req.Input, "templateIdOrAlias")
		if err != nil {
			return nil, err
		}
		fields := postmarkCompact(req.Input)
		delete(fields, "templateIdOrAlias")
		method, path, body, notFoundAsInvalidInput = http.MethodPut, "/templates/"+providers.JSEncode(id), fields, true
	case "postmark.validate_template":
		if _, ok := req.Input["TestRenderModel"]; !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "TestRenderModel is required.")
		}
		method, path, body = http.MethodPost, "/templates/validate", postmarkCompact(req.Input)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{"accept": "application/json", "x-postmark-server-token": auth.HeaderValue, "user-agent": providers.ProviderUserAgent}
	if body != nil {
		headers["Content-Type"] = "application/json"
	}
	call := providers.ProviderCall{Method: method, URL: target, Headers: headers, Body: body}
	raw, status, err := providers.ProviderRESTCall(ctx, e.client, call, "Postmark", secret, notFoundAsInvalidInput)
	if err != nil {
		return nil, err
	}
	// Postmark uses 422 for provider-side failures on some ErrorCodes; keep
	// those as provider_error/502 while 422 validation errors stay invalid_input.
	if status == http.StatusUnprocessableEntity {
		var object map[string]any
		if _ = json.Unmarshal(raw, &object); object != nil {
			if code, ok, _ := providers.ProviderOptionalInt(object, "ErrorCode"); ok && (code == 405 || code == 412 || code == 413) {
				return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, providers.ProviderErrorMessage(object)), secret)
			}
		}
	}
	return providers.ProviderJSONValue(raw)
}

func postmarkCompact(input map[string]any) map[string]any {
	return providers.ProviderCompactMap(input)
}

func postmarkCompactQuery(input map[string]any, keys []string) url.Values {
	query := url.Values{}
	for _, key := range keys {
		if value := input[key]; value != nil {
			query.Set(key, providers.ProviderQueryString(value))
		}
	}
	return query
}

func postmarkSearchQuery(input map[string]any) url.Values {
	query := postmarkCompactQuery(input, []string{"count", "offset", "recipient", "fromemail", "tag", "status", "todate", "fromdate", "subject", "messagestream"})
	if metadata, ok, _ := providers.ProviderOptionalObject(input, "metadata"); ok {
		for key, value := range metadata {
			if text := providers.ProviderStringOrEmpty(value); text != "" {
				query.Set("metadata_"+key, text)
			}
		}
	}
	return query
}

func postmarkPathString(input map[string]any, name string) (string, error) {
	if value, ok, _ := providers.ProviderOptionalInt(input, name); ok && value > 0 {
		return strconv.Itoa(value), nil
	}
	text, err := providers.ProviderInputString(input, name)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(text), nil
}
