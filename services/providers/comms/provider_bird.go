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

const birdAPIBaseURL = "https://api.bird.com"

// birdExecutor implements the Bird channel, message and contact actions, the
// /workspaces identity query, and the Bird proxy.
type birdExecutor struct {
	client  *http.Client
	baseURL string
}

func NewBirdExecutor() *birdExecutor {
	return &birdExecutor{client: http.DefaultClient, baseURL: birdAPIBaseURL}
}

func (e *birdExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "bird.list_channels", "bird.get_channel", "bird.get_message", "bird.list_message_interactions",
		"bird.send_message", "bird.send_batch_messages", "bird.list_contacts", "bird.get_contact",
		"bird.search_contact_by_identifier", "bird.create_contact", "bird.update_contact", "bird.delete_contact":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Bird", providers.APIKeyHeader("Authorization", "AccessKey "))
	if err != nil {
		return nil, err
	}
	authorization := auth.HeaderValue

	switch req.ActionID {
	case "bird.list_channels":
		workspaceID, err := providers.ProviderInputString(req.Input, "workspaceId")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, authorization, secret, http.MethodGet,
			"/workspaces/"+providers.JSEncode(workspaceID)+"/channels", birdListChannelsQuery(req.Input), nil, false)
		if err != nil {
			return nil, err
		}
		response, err := birdResponseObject(payload, "list_channels")
		if err != nil {
			return nil, err
		}
		channels, err := birdResponseArray(response, "results")
		if err != nil {
			return nil, err
		}

		return map[string]any{
			"channels":      channels,
			"nextPageToken": birdOptionalString(response["nextPageToken"]),
			"raw":           response,
		}, nil

	case "bird.get_channel":
		workspaceID, channelID, err := birdWorkspaceChannel(req.Input)
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, authorization, secret, http.MethodGet,
			"/workspaces/"+providers.JSEncode(workspaceID)+"/channels/"+providers.JSEncode(channelID), nil, nil, false)
		if err != nil {
			return nil, err
		}
		channel, err := birdResponseObject(payload, "get_channel")
		if err != nil {
			return nil, err
		}

		return map[string]any{"channel": channel}, nil

	case "bird.get_message":
		workspaceID, channelID, messageID, err := birdWorkspaceChannelMessage(req.Input)
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, authorization, secret, http.MethodGet,
			birdMessagePath(workspaceID, channelID, messageID), nil, nil, false)
		if err != nil {
			return nil, err
		}
		message, err := birdResponseObject(payload, "get_message")
		if err != nil {
			return nil, err
		}

		return map[string]any{"message": message}, nil

	case "bird.list_message_interactions":
		workspaceID, channelID, messageID, err := birdWorkspaceChannelMessage(req.Input)
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, authorization, secret, http.MethodGet,
			birdMessagePath(workspaceID, channelID, messageID)+"/interactions", nil, nil, false)
		if err != nil {
			return nil, err
		}
		response, err := birdResponseObject(payload, "list_message_interactions")
		if err != nil {
			return nil, err
		}
		interactions, err := birdResponseArray(response, "results")
		if err != nil {
			return nil, err
		}

		return map[string]any{"interactions": interactions, "raw": response}, nil

	case "bird.send_message":
		workspaceID, channelID, err := birdWorkspaceChannel(req.Input)
		if err != nil {
			return nil, err
		}
		message, err := birdInputObject(req.Input, "message")
		if err != nil {
			return nil, err
		}
		if err := birdValidateMessage(message); err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, authorization, secret, http.MethodPost,
			"/workspaces/"+providers.JSEncode(workspaceID)+"/channels/"+providers.JSEncode(channelID)+"/messages", nil, message, false)
		if err != nil {
			return nil, err
		}
		response, err := birdResponseObject(payload, "send_message")
		if err != nil {
			return nil, err
		}

		return map[string]any{"messageId": birdOptionalString(response["id"]), "message": response}, nil

	case "bird.send_batch_messages":
		workspaceID, channelID, err := birdWorkspaceChannel(req.Input)
		if err != nil {
			return nil, err
		}
		messages, err := birdInputObjectArray(req.Input, "messages")
		if err != nil {
			return nil, err
		}
		for _, message := range messages {
			if err := birdValidateMessage(message); err != nil {
				return nil, err
			}
		}
		payload, err := e.request(ctx, authorization, secret, http.MethodPost,
			"/workspaces/"+providers.JSEncode(workspaceID)+"/channels/"+providers.JSEncode(channelID)+"/batch/messages",
			nil, map[string]any{"messageRequests": messages}, false)
		if err != nil {
			return nil, err
		}
		response, err := birdResponseObject(payload, "send_batch_messages")
		if err != nil {
			return nil, err
		}

		return map[string]any{
			"batchId":    birdOptionalString(response["id"]),
			"messageIds": birdMessageIDs(response["messages"]),
			"raw":        response,
		}, nil

	case "bird.list_contacts":
		workspaceID, err := providers.ProviderInputString(req.Input, "workspaceId")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, authorization, secret, http.MethodGet,
			"/workspaces/"+providers.JSEncode(workspaceID)+"/contacts", nil, nil, false)
		if err != nil {
			return nil, err
		}
		response, err := birdResponseObject(payload, "list_contacts")
		if err != nil {
			return nil, err
		}
		contacts, err := birdResponseArray(response, "results")
		if err != nil {
			return nil, err
		}

		return map[string]any{"contacts": contacts, "raw": response}, nil

	case "bird.get_contact":
		workspaceID, contactID, err := birdWorkspaceContact(req.Input)
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		birdSetQuery(query, "attribute", req.Input["attribute"])
		payload, err := e.request(ctx, authorization, secret, http.MethodGet,
			"/workspaces/"+providers.JSEncode(workspaceID)+"/contacts/"+providers.JSEncode(contactID), query, nil, false)
		if err != nil {
			return nil, err
		}
		contact, err := birdResponseObject(payload, "get_contact")
		if err != nil {
			return nil, err
		}

		return map[string]any{"contact": contact}, nil

	case "bird.search_contact_by_identifier":
		workspaceID, err := providers.ProviderInputString(req.Input, "workspaceId")
		if err != nil {
			return nil, err
		}
		identifier, err := birdInputObject(req.Input, "identifier")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, authorization, secret, http.MethodPost,
			"/workspaces/"+providers.JSEncode(workspaceID)+"/contacts/search", nil,
			map[string]any{"identifier": identifier}, false)
		if err != nil {
			return nil, err
		}
		response, err := birdResponseObject(payload, "search_contact_by_identifier")
		if err != nil {
			return nil, err
		}
		contacts, err := birdResponseArray(response, "results")
		if err != nil {
			return nil, err
		}

		return map[string]any{"contacts": contacts, "raw": response}, nil

	case "bird.create_contact":
		workspaceID, err := providers.ProviderInputString(req.Input, "workspaceId")
		if err != nil {
			return nil, err
		}
		contact, err := birdInputObject(req.Input, "contact")
		if err != nil {
			return nil, err
		}
		if err := birdValidateNonEmpty(contact, "contact"); err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, authorization, secret, http.MethodPost,
			"/workspaces/"+providers.JSEncode(workspaceID)+"/contacts", nil, contact, false)
		if err != nil {
			return nil, err
		}
		created, err := birdResponseObject(payload, "create_contact")
		if err != nil {
			return nil, err
		}

		return map[string]any{"contact": created}, nil

	case "bird.update_contact":
		workspaceID, contactID, err := birdWorkspaceContact(req.Input)
		if err != nil {
			return nil, err
		}
		patch, err := birdInputObject(req.Input, "patch")
		if err != nil {
			return nil, err
		}
		if err := birdValidateNonEmpty(patch, "patch"); err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, authorization, secret, http.MethodPatch,
			"/workspaces/"+providers.JSEncode(workspaceID)+"/contacts/"+providers.JSEncode(contactID), nil, patch, false)
		if err != nil {
			return nil, err
		}
		updated, err := birdResponseObject(payload, "update_contact")
		if err != nil {
			return nil, err
		}

		return map[string]any{"contact": updated}, nil

	case "bird.delete_contact":
		workspaceID, contactID, err := birdWorkspaceContact(req.Input)
		if err != nil {
			return nil, err
		}
		_, err = e.request(ctx, authorization, secret, http.MethodDelete,
			"/workspaces/"+providers.JSEncode(workspaceID)+"/contacts/"+providers.JSEncode(contactID), nil, nil, false)
		if err != nil {
			return nil, err
		}

		return map[string]any{"contactId": contactID, "deleted": true}, nil
	}

	return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
}

// QueryIdentity lists one workspace to prove the access key works and reports
// the first workspace id.
func (e *birdExecutor) QueryIdentity(ctx context.Context, credentials string) (string, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(credentials, "Bird", providers.APIKeyHeader("Authorization", "AccessKey "))
	if err != nil {
		return "", err
	}
	payload, err := e.request(ctx, auth.HeaderValue, secret, http.MethodGet, "/workspaces", url.Values{"limit": {"1"}}, nil, true)
	if err != nil {
		return "", err
	}
	response, err := birdResponseObject(payload, "validate_credential")
	if err != nil {
		return "", err
	}
	workspaces, _ := response["results"].([]any)
	if len(workspaces) > 0 {
		if workspace, ok := workspaces[0].(map[string]any); ok {
			if id := strings.TrimSpace(providers.ProviderOptionalString(workspace, "id")); id != "" {
				return "bird:" + id, nil
			}
		}
	}

	return "bird:access_key", nil
}

func (e *birdExecutor) request(ctx context.Context, authorization, secret, method, path string, query url.Values, body any, validate bool) (any, error) {
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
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
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := birdPayload(raw)
	if parseErr != nil {
		return nil, providers.ProviderRedactError(parseErr, secret)
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderRedactKey(birdErrorMessage(payload, status), secret)
		if validate && (status == http.StatusUnauthorized || status == http.StatusForbidden) {
			return nil, contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
		}

		return nil, providers.ProviderStatusError(birdErrorStatus(status), message)
	}

	return payload, nil
}

func birdPayload(raw []byte) (any, error) {
	if len(strings.TrimSpace(string(raw))) == 0 {
		return nil, nil
	}
	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Bird returned invalid JSON.")
	}

	return payload, nil
}

func birdErrorMessage(payload any, status int) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	if record, ok := payload.(map[string]any); ok {
		for _, field := range []string{"message", "error", "code"} {
			if text, ok := record[field].(string); ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
		}
	}

	return fmt.Sprintf("Bird request failed with status %d", status)
}

// birdErrorStatus mirrors the reference mapping: 400, 404, 422, 401, 403 and
// 5xx keep their status, anything else becomes a bad gateway.
func birdErrorStatus(status int) int {
	switch {
	case status == http.StatusBadRequest, status == http.StatusNotFound, status == http.StatusUnprocessableEntity,
		status == http.StatusUnauthorized, status == http.StatusForbidden, status >= 500:
		return status
	default:
		return http.StatusBadGateway
	}
}

func birdResponseObject(payload any, action string) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Bird %s returned no object.", action)
	}

	return record, nil
}

func birdResponseArray(response map[string]any, field string) ([]any, error) {
	value, ok := response[field].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Bird response missing %s array.", field)
	}
	items := make([]any, 0, len(value))
	for _, item := range value {
		record, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Bird %s item is not an object.", field)
		}
		items = append(items, record)
	}

	return items, nil
}

func birdInputObject(input map[string]any, field string) (map[string]any, error) {
	record, ok := input[field].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an object.", field)
	}

	return record, nil
}

func birdInputObjectArray(input map[string]any, field string) ([]map[string]any, error) {
	value, ok := input[field].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an array.", field)
	}
	items := make([]map[string]any, 0, len(value))
	for _, item := range value {
		record, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s item must be an object.", field)
		}
		items = append(items, record)
	}

	return items, nil
}

func birdValidateMessage(message map[string]any) error {
	if _, ok := message["body"].(map[string]any); ok {
		return nil
	}
	if _, ok := message["template"].(map[string]any); ok {
		return nil
	}

	return contract.Errorf(contract.ErrInvalidInput, "message must include body or template.")
}

func birdValidateNonEmpty(value map[string]any, field string) error {
	if len(value) == 0 {
		return contract.Errorf(contract.ErrInvalidInput, "%s must include at least one field.", field)
	}

	return nil
}

func birdWorkspaceChannel(input map[string]any) (string, string, error) {
	workspaceID, err := providers.ProviderInputString(input, "workspaceId")
	if err != nil {
		return "", "", err
	}
	channelID, err := providers.ProviderInputString(input, "channelId")
	if err != nil {
		return "", "", err
	}

	return workspaceID, channelID, nil
}

func birdWorkspaceContact(input map[string]any) (string, string, error) {
	workspaceID, err := providers.ProviderInputString(input, "workspaceId")
	if err != nil {
		return "", "", err
	}
	contactID, err := providers.ProviderInputString(input, "contactId")
	if err != nil {
		return "", "", err
	}

	return workspaceID, contactID, nil
}

func birdWorkspaceChannelMessage(input map[string]any) (string, string, string, error) {
	workspaceID, channelID, err := birdWorkspaceChannel(input)
	if err != nil {
		return "", "", "", err
	}
	messageID, err := providers.ProviderInputString(input, "messageId")
	if err != nil {
		return "", "", "", err
	}

	return workspaceID, channelID, messageID, nil
}

func birdMessagePath(workspaceID, channelID, messageID string) string {
	return "/workspaces/" + providers.JSEncode(workspaceID) + "/channels/" + providers.JSEncode(channelID) +
		"/messages/" + providers.JSEncode(messageID)
}

func birdListChannelsQuery(input map[string]any) url.Values {
	query := url.Values{}
	for _, field := range []string{"limit", "pageToken", "reverse", "platform", "conferencial", "onlyMyChannels", "useCaseType", "suite"} {
		birdSetQuery(query, field, input[field])
	}
	birdSetQuery(query, "status", input["platformStatus"])
	birdSetArrayQuery(query, "channelIds", input["channelIds"])
	birdSetArrayQuery(query, "resourceOwnerId", input["resourceOwnerIds"])
	birdSetArrayQuery(query, "resourceOwnerIdentifier", input["resourceOwnerIdentifiers"])

	return query
}

func birdSetQuery(query url.Values, name string, value any) {
	if value == nil {
		return
	}
	text := birdQueryValue(value)
	if text != "" {
		query.Set(name, text)
	}
}

func birdSetArrayQuery(query url.Values, name string, value any) {
	items, ok := value.([]any)
	if !ok || len(items) == 0 {
		return
	}
	parts := make([]string, 0, len(items))
	for _, item := range items {
		parts = append(parts, birdQueryValue(item))
	}
	query.Set(name, strings.Join(parts, ","))
}

// birdQueryValue mirrors JavaScript String() for scalar query values.
func birdQueryValue(value any) string {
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
		return fmt.Sprint(value)
	}
}

func birdOptionalString(value any) any {
	if text, ok := value.(string); ok && strings.TrimSpace(text) != "" {
		return text
	}

	return nil
}

func birdMessageIDs(value any) []any {
	items, ok := value.([]any)
	if !ok {
		return []any{}
	}
	ids := make([]any, 0, len(items))
	for _, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if id, ok := record["id"].(string); ok && id != "" {
			ids = append(ids, id)
		}
	}

	return ids
}

type birdProxy struct {
	executor *birdExecutor
}

func NewBirdProxy() *birdProxy {
	return &birdProxy{executor: NewBirdExecutor()}
}

// Proxy forwards caller requests to Bird with the access key scheme.
func (p *birdProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "Bird")
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": p.executor.baseURL, "apiKey": apiKey})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Bird Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)
	forward := &providers.HTTPProxyExecutor{
		MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
		Authorize: func(apiKey string) (string, string) {
			return "Authorization", "AccessKey " + apiKey
		},
	}

	return forward.Proxy(ctx, req)
}
