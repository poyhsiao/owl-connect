package comms

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const portedenAPIBaseURL = "https://api.porteden.com"

type portedenExecutor struct {
	client  *http.Client
	baseURL string
}

func NewPortedenExecutor() *portedenExecutor {
	return &portedenExecutor{client: http.DefaultClient, baseURL: portedenAPIBaseURL}
}

var portedenRequired = map[string][]string{
	"porteden.delete_email":  {"emailId"},
	"porteden.forward_email": {"emailId", "to"},
	"porteden.get_email":     {"emailId"},
	"porteden.get_thread":    {"threadId"},
	"porteden.modify_email":  {"emailId"},
	"porteden.reply_email":   {"emailId", "body"},
	"porteden.send_email":    {"to", "subject", "body"},
}

func (e *portedenExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "PortEden", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	for _, field := range portedenRequired[req.ActionID] {
		if err := portedenRequireString(req.Input, field); err != nil {
			return nil, err
		}
	}

	data := make(map[string]any, len(req.Input))
	for key, value := range req.Input {
		data[key] = value
	}
	emailID := providers.ProviderQueryString(data["emailId"])
	threadID := providers.ProviderQueryString(data["threadId"])
	delete(data, "emailId")
	delete(data, "threadId")

	path := "/api/access/email/messages"
	method := http.MethodGet
	switch req.ActionID {
	case "porteden.get_email":
		path += "/" + providers.JSEncode(emailID)
	case "porteden.get_thread":
		path = "/api/access/email/threads/" + providers.JSEncode(threadID)
	case "porteden.send_email":
		path += "/send"
		method = http.MethodPost
	case "porteden.reply_email":
		path += "/" + providers.JSEncode(emailID) + "/reply"
		method = http.MethodPost
	case "porteden.forward_email":
		path += "/" + providers.JSEncode(emailID) + "/forward"
		method = http.MethodPost
	case "porteden.modify_email":
		path += "/" + providers.JSEncode(emailID)
		method = http.MethodPatch
	case "porteden.delete_email":
		path += "/" + providers.JSEncode(emailID)
		method = http.MethodDelete
	case "porteden.search_emails":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	var body any
	if method == http.MethodPost || method == http.MethodPatch {
		if len(data) > 0 {
			body = data
		}
	} else if method == http.MethodGet {
		query := url.Values{}
		for key, value := range data {
			if value != nil {
				query.Set(key, providers.ProviderQueryString(value))
			}
		}
		if len(query) > 0 {
			path += "?" + query.Encode()
		}
	}
	headers := map[string]string{"Authorization": auth.HeaderValue, "accept": "application/json"}
	if body != nil {
		headers["Content-Type"] = "application/json"
	}
	call := providers.ProviderCall{Method: method, URL: e.baseURL + path, Headers: headers, Body: body}
	raw, status, err := providers.ProviderRESTCall(ctx, e.client, call, "PortEden", secret, false)
	if err != nil {
		return nil, err
	}
	if status == http.StatusNoContent && (method == http.MethodPatch || method == http.MethodDelete) {
		return map[string]any{"success": true}, nil
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	record, ok := value.(map[string]any)
	if !ok {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "PortEden response must be an object")
	}
	if success, ok := record["success"].(bool); ok && !success {
		parts := []string{}
		for _, key := range []string{"code", "error", "message", "errorMessage"} {
			if text, ok := record[key].(string); ok && text != "" {
				parts = append(parts, text)
			}
		}
		message := strings.Join(parts, ": ")
		if message == "" {
			message = "PortEden request failed"
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, message), secret)
	}
	return record, nil
}

func portedenRequireString(input map[string]any, name string) error {
	value, ok := input[name].(string)
	if !ok || strings.TrimSpace(value) == "" {
		return contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
	}
	return nil
}
