package marketing

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const chatarminBaseURL = "https://api.chatarmin.com/api/public"

var chatarminListQueryKeys = []string{"page", "limit", "search", "groupBy", "startDate", "endDate"}

// chatarminExecutor implements the Chatarmin contact, message, campaign,
// flow, voucher pool and webhook actions.
type chatarminExecutor struct {
	client  *http.Client
	baseURL string
}

func NewChatarminExecutor() *chatarminExecutor {
	return &chatarminExecutor{client: http.DefaultClient, baseURL: chatarminBaseURL}
}

func (e *chatarminExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Chatarmin", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "chatarmin.list_contacts":
		return e.listRecords(ctx, "/contacts", req.Input, chatarminListQueryKeys, auth, secret)
	case "chatarmin.get_contact":
		return e.readResource(ctx, "/contacts/{id}", "contact", req.Input, "contactId", auth, secret)
	case "chatarmin.create_contact":
		return e.writeResource(ctx, http.MethodPut, "/contacts", "contact", req.Input, chatarminContactBody, auth, secret)
	case "chatarmin.update_contact":
		return e.writeResource(ctx, http.MethodPost, "/contacts/{id}", "contact", req.Input, chatarminContactBody, auth, secret)
	case "chatarmin.delete_contact":
		return e.deleteResource(ctx, "/contacts/{id}", req.Input, "contactId", auth, secret)
	case "chatarmin.send_message":
		return e.writeResource(ctx, http.MethodPost, "/messages/send", "message", req.Input, func(input map[string]any) map[string]any {
			return chatarminPickBody(input, []string{
				"phone", "email", "contactId", "type", "text", "mediaUrl", "caption", "fileName",
				"templateName", "language", "components",
			})
		}, auth, secret)
	case "chatarmin.list_campaigns":
		return e.listRecords(ctx, "/campaigns", req.Input, chatarminListQueryKeys, auth, secret)
	case "chatarmin.get_campaign":
		return e.readResource(ctx, "/campaigns/{id}", "campaign", req.Input, "campaignId", auth, secret)
	case "chatarmin.list_flows":
		return e.listRecords(ctx, "/flows", req.Input, chatarminListQueryKeys, auth, secret)
	case "chatarmin.get_flow":
		return e.readResource(ctx, "/flows/{id}", "flow", req.Input, "flowId", auth, secret)
	case "chatarmin.get_flow_analytics":
		return e.listRecords(ctx, "/flows/analytics/{id}", req.Input, []string{"page", "limit", "start", "end"}, auth, secret,
			chatarminPath("flowId", req.Input))
	case "chatarmin.get_flow_contact_analytics":
		return e.flowContactAnalytics(ctx, req.Input, auth, secret)
	case "chatarmin.list_voucher_pools":
		return e.listRecords(ctx, "/voucher-pools", req.Input, chatarminListQueryKeys, auth, secret)
	case "chatarmin.get_voucher_pool":
		return e.readResource(ctx, "/voucher-pools/{id}", "voucherPool", req.Input, "poolId", auth, secret)
	case "chatarmin.create_voucher_pool":
		return e.writeResource(ctx, http.MethodPost, "/voucher-pools", "voucherPool", req.Input, chatarminVoucherPoolBody, auth, secret)
	case "chatarmin.update_voucher_pool":
		return e.writeResource(ctx, http.MethodPut, "/voucher-pools/{id}", "voucherPool", req.Input, chatarminVoucherPoolBody, auth, secret)
	case "chatarmin.add_or_replace_voucher_codes":
		return e.addOrReplaceVoucherCodes(ctx, req.Input, auth, secret)
	case "chatarmin.remove_voucher_code":
		return e.removeVoucherCode(ctx, req.Input, auth, secret)
	case "chatarmin.delete_voucher_pool":
		return e.deleteResource(ctx, "/voucher-pools/{id}", req.Input, "poolId", auth, secret)
	case "chatarmin.list_webhooks":
		payload, err := e.request(ctx, http.MethodGet, "/webhooks", nil, nil, auth, secret)
		if err != nil {
			return nil, err
		}
		return map[string]any{"webhooks": chatarminArray(payload)}, nil
	case "chatarmin.create_webhook":
		return e.writeResource(ctx, http.MethodPut, "/webhooks", "webhook", req.Input, func(input map[string]any) map[string]any {
			return chatarminPickBody(input, []string{"url", "topic"})
		}, auth, secret)
	case "chatarmin.update_webhook":
		return e.writeResource(ctx, http.MethodPost, "/webhooks/{id}", "webhook", req.Input, func(input map[string]any) map[string]any {
			return chatarminPickBody(input, []string{"url", "topic"})
		}, auth, secret, chatarminPath("webhookId", req.Input))
	case "chatarmin.delete_webhook":
		return e.deleteResource(ctx, "/webhooks/{id}", req.Input, "webhookId", auth, secret)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

// chatarminPathSegment reads a required path identifier when the template is
// resolved.
type chatarminPathSegment func() (string, error)

func chatarminPath(field string, input map[string]any) chatarminPathSegment {
	return func() (string, error) {
		value, err := providers.ProviderInputString(input, field)
		if err != nil {
			return "", err
		}

		return url.PathEscape(value), nil
	}
}

func (e *chatarminExecutor) listRecords(ctx context.Context, path string, input map[string]any, queryKeys []string, auth providers.APIKeyAuth, secret string, fill ...chatarminPathSegment) (any, error) {
	resolved, err := chatarminResolvePath(path, fill)
	if err != nil {
		return nil, err
	}
	payload, err := e.request(ctx, http.MethodGet, resolved, chatarminPickQuery(input, queryKeys), nil, auth, secret)
	if err != nil {
		return nil, err
	}
	record, err := chatarminObject(payload)
	if err != nil {
		return nil, err
	}
	pagination, _ := record["pagination"].(map[string]any)

	return map[string]any{"data": chatarminArray(record["data"]), "pagination": pagination}, nil
}

func (e *chatarminExecutor) readResource(ctx context.Context, path, field string, input map[string]any, idField string, auth providers.APIKeyAuth, secret string) (any, error) {
	resolved, err := chatarminResolvePath(path, []chatarminPathSegment{chatarminPath(idField, input)})
	if err != nil {
		return nil, err
	}
	payload, err := e.request(ctx, http.MethodGet, resolved, nil, nil, auth, secret)
	if err != nil {
		return nil, err
	}
	record, err := chatarminObject(payload)
	if err != nil {
		return nil, err
	}

	return map[string]any{field: record}, nil
}

func (e *chatarminExecutor) writeResource(ctx context.Context, method, path, field string, input map[string]any, pick func(map[string]any) map[string]any, auth providers.APIKeyAuth, secret string, fill ...chatarminPathSegment) (any, error) {
	resolved, err := chatarminResolvePath(path, fill)
	if err != nil {
		return nil, err
	}
	payload, err := e.request(ctx, method, resolved, nil, pick(input), auth, secret)
	if err != nil {
		return nil, err
	}
	record, err := chatarminObject(payload)
	if err != nil {
		return nil, err
	}

	return map[string]any{field: record}, nil
}

func (e *chatarminExecutor) deleteResource(ctx context.Context, path string, input map[string]any, idField string, auth providers.APIKeyAuth, secret string) (any, error) {
	var segments []chatarminPathSegment
	if idField != "" {
		segments = append(segments, chatarminPath(idField, input))
	}
	resolved, err := chatarminResolvePath(path, segments)
	if err != nil {
		return nil, err
	}
	if _, err := e.request(ctx, http.MethodDelete, resolved, nil, nil, auth, secret); err != nil {
		return nil, err
	}

	return map[string]any{"success": true}, nil
}

func (e *chatarminExecutor) flowContactAnalytics(ctx context.Context, input map[string]any, auth providers.APIKeyAuth, secret string) (any, error) {
	flowID, err := providers.ProviderInputString(input, "flowId")
	if err != nil {
		return nil, err
	}
	payload, err := e.request(ctx, http.MethodPost, "/flows/analyticsv2/"+url.PathEscape(flowID), nil, chatarminPickBody(input, []string{"contactIds", "start", "end"}), auth, secret)
	if err != nil {
		return nil, err
	}
	record, err := chatarminObject(payload)
	if err != nil {
		return nil, err
	}
	data, _ := record["data"].(map[string]any)
	if data == nil {
		data = map[string]any{}
	}

	return map[string]any{"data": data}, nil
}

func (e *chatarminExecutor) addOrReplaceVoucherCodes(ctx context.Context, input map[string]any, auth providers.APIKeyAuth, secret string) (any, error) {
	poolID, err := providers.ProviderInputString(input, "poolId")
	if err != nil {
		return nil, err
	}
	payload, err := e.request(ctx, http.MethodPost, "/voucher-pools/"+url.PathEscape(poolID)+"/vouchers", nil, chatarminPickBody(input, []string{"codes", "replaceCode"}), auth, secret)
	if err != nil {
		return nil, err
	}
	record, err := chatarminObject(payload)
	if err != nil {
		return nil, err
	}

	return map[string]any{"added": chatarminArray(record["added"]), "raw": record}, nil
}

func (e *chatarminExecutor) removeVoucherCode(ctx context.Context, input map[string]any, auth providers.APIKeyAuth, secret string) (any, error) {
	poolID, err := providers.ProviderInputString(input, "poolId")
	if err != nil {
		return nil, err
	}
	code, err := providers.ProviderInputString(input, "code")
	if err != nil {
		return nil, err
	}

	return e.deleteResource(ctx, "/voucher-pools/"+url.PathEscape(poolID)+"/vouchers/"+url.PathEscape(code), map[string]any{}, "", auth, secret)
}

func (e *chatarminExecutor) request(ctx context.Context, method, path string, query url.Values, body map[string]any, auth providers.APIKeyAuth, secret string) (any, error) {
	target := strings.TrimRight(e.baseURL, "/") + "/" + strings.TrimLeft(path, "/")
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{auth.HeaderName: auth.HeaderValue, "accept": "application/json"}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	call := providers.ProviderCall{Method: method, URL: target, Headers: headers}
	if body != nil {
		call.Body = body
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := chatarminPayload(raw)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(chatarminErrorMessage(payload), secret))
	}

	return payload, nil
}

func chatarminResolvePath(path string, segments []chatarminPathSegment) (string, error) {
	for _, segment := range segments {
		value, err := segment()
		if err != nil {
			return "", err
		}
		path = strings.Replace(path, "{id}", value, 1)
	}

	return path, nil
}

func chatarminPayload(raw []byte) (any, error) {
	if strings.TrimSpace(string(raw)) == "" {
		return nil, nil
	}
	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Chatarmin returned malformed JSON.")
	}

	return payload, nil
}

func chatarminObject(payload any) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Chatarmin returned an invalid payload.")
	}

	return record, nil
}

// chatarminArray keeps a JSON array and turns anything else into an empty one.
func chatarminArray(value any) []any {
	if items, ok := value.([]any); ok {
		return items
	}

	return []any{}
}

func chatarminErrorMessage(payload any) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return text
	}
	record, _ := payload.(map[string]any)
	for _, key := range []string{"message", "error", "detail"} {
		if text, ok := record[key].(string); ok && text != "" {
			return text
		}
	}
	if errors, ok := record["errors"].([]any); ok {
		for _, item := range errors {
			if text, ok := item.(string); ok && text != "" {
				return text
			}
		}
	}

	return "Chatarmin request failed"
}

func chatarminContactBody(input map[string]any) map[string]any {
	return chatarminPickBody(input, []string{"phone", "email", "firstname", "lastname", "consent", "externalId", "properties"})
}

func chatarminVoucherPoolBody(input map[string]any) map[string]any {
	return chatarminPickBody(input, []string{"poolName", "vouchers", "reuseCodes", "reminder", "emptyOptions"})
}

func chatarminPickBody(input map[string]any, keys []string) map[string]any {
	body := map[string]any{}
	for _, key := range keys {
		if value, ok := input[key]; ok && value != nil {
			body[key] = value
		}
	}

	return body
}

func chatarminPickQuery(input map[string]any, keys []string) url.Values {
	query := url.Values{}
	for _, key := range keys {
		if text := providers.ProviderStringValue(input[key]); text != "" {
			query.Set(key, text)
		}
	}

	return query
}

// chatarminProxy forwards caller requests to the Chatarmin API with the
// connection's API key.
type chatarminProxy struct {
	forward *providers.HTTPProxyExecutor
	baseURL string
}

func NewChatarminProxy() *chatarminProxy {
	forward := providers.NewHTTPProxyExecutor()
	forward.Authorize = func(apiKey string) (string, string) {
		return "Authorization", "Bearer " + apiKey
	}
	forward.Headers = func(string) map[string]string {
		return map[string]string{"accept": "application/json"}
	}

	return &chatarminProxy{forward: forward, baseURL: chatarminBaseURL}
}

func (p *chatarminProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "Chatarmin")
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": p.baseURL, "apiKey": apiKey})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Chatarmin Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return p.forward.Proxy(ctx, req)
}
