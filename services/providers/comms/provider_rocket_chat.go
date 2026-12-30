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

type rocketChatCredential struct {
	BaseURL    string `json:"baseUrl"`
	UserID     string `json:"userId"`
	AuthToken  string `json:"authToken"`
	apiBaseURL string
}

// rocketChatExecutor implements the Rocket.Chat message and room actions, the
// /me identity query, and the Rocket.Chat proxy.
type rocketChatExecutor struct {
	client *http.Client
}

func NewRocketChatExecutor() *rocketChatExecutor {
	return &rocketChatExecutor{client: http.DefaultClient}
}

func (e *rocketChatExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	credential, err := e.readCredential(ctx, req.Credentials)
	if err != nil {
		return nil, err
	}
	method, path, query, body, err := rocketChatActionRequest(req.ActionID, req.Input)
	if err != nil {
		return nil, err
	}
	raw, err := e.call(ctx, credential, method, path, query, body, false)
	if err != nil {
		return nil, err
	}
	object, err := providers.ProviderJSONObject(raw, "Rocket.Chat")
	if err != nil {
		return nil, err
	}
	if req.ActionID == "rocket_chat.get_me" {
		return map[string]any{"profile": object}, nil
	}

	return object, nil
}

// QueryIdentity reads the authenticated profile, proving the credential works
// and reporting the workspace host with the account id.
func (e *rocketChatExecutor) QueryIdentity(ctx context.Context, credential string) (string, error) {
	parsed, err := e.readCredential(ctx, credential)
	if err != nil {
		return "", err
	}
	raw, err := e.call(ctx, parsed, http.MethodGet, "/me", nil, nil, true)
	if err != nil {
		return "", err
	}
	profile, err := providers.ProviderJSONObjectExact(raw, "Rocket.Chat profile")
	if err != nil {
		return "", err
	}
	id := strings.TrimSpace(parsed.UserID)
	if profileID, ok := profile["_id"].(string); ok && strings.TrimSpace(profileID) != "" {
		id = strings.TrimSpace(profileID)
	}
	host := ""
	if parsedURL, err := url.Parse(parsed.BaseURL); err == nil {
		host = parsedURL.Host
	}

	return "rocket_chat:" + host + ":" + id, nil
}

func (e *rocketChatExecutor) readCredential(ctx context.Context, credentials string) (rocketChatCredential, error) {
	if strings.TrimSpace(credentials) == "" {
		return rocketChatCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Rocket.Chat Connection credential is required.")
	}
	var credential rocketChatCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return rocketChatCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Rocket.Chat Connection credential must be a JSON object.")
	}
	baseURL, apiBaseURL, err := e.normalizeBaseURL(ctx, credential.BaseURL)
	if err != nil {
		return rocketChatCredential{}, err
	}
	credential.BaseURL = baseURL
	credential.apiBaseURL = apiBaseURL
	credential.UserID = strings.TrimSpace(credential.UserID)
	credential.AuthToken = strings.TrimSpace(credential.AuthToken)
	if credential.UserID == "" || credential.AuthToken == "" {
		return rocketChatCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Rocket.Chat Connection credential needs userId and authToken.")
	}

	return credential, nil
}

// normalizeBaseURL accepts an http(s) workspace URL, strips any query, hash or
// trailing /api/v1, and returns both the workspace URL and its /api/v1 API root.
func (e *rocketChatExecutor) normalizeBaseURL(ctx context.Context, value string) (string, string, error) {
	allowPrivate := providers.AllowPrivateNetworkForContext(ctx)
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", "", contract.Errorf(contract.ErrCredentialInvalid, "The Rocket.Chat Connection credential needs baseUrl.")
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return "", "", contract.Errorf(contract.ErrCredentialInvalid, "The Rocket.Chat Connection baseUrl must be an absolute http or https URL.")
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return "", "", contract.Errorf(contract.ErrCredentialInvalid, "The Rocket.Chat Connection baseUrl must use http or https.")
	}
	if parsed.Scheme != "https" && !allowPrivate {
		return "", "", contract.Errorf(contract.ErrCredentialInvalid, "The Rocket.Chat Connection baseUrl must use HTTPS.")
	}
	if parsed.User != nil {
		return "", "", contract.Errorf(contract.ErrCredentialInvalid, "The Rocket.Chat Connection baseUrl must not include credentials.")
	}
	if !allowPrivate {
		if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
			return "", "", contract.Errorf(contract.ErrCredentialInvalid, "The Rocket.Chat Connection baseUrl must not target a private address.")
		}
	}
	path := strings.TrimRight(parsed.Path, "/")
	if strings.HasSuffix(path, "/api/v1") {
		path = strings.TrimRight(strings.TrimSuffix(path, "/api/v1"), "/")
	}
	if path == "/" {
		path = ""
	}
	baseURL := parsed.Scheme + "://" + parsed.Host + path

	return baseURL, baseURL + "/api/v1", nil
}

func (e *rocketChatExecutor) call(ctx context.Context, credential rocketChatCredential, method, path string, query url.Values, body map[string]any, validate bool) ([]byte, error) {
	target := credential.apiBaseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{
		"X-Auth-Token": credential.AuthToken,
		"X-User-Id":    credential.UserID,
	}
	var requestBody any
	if body != nil {
		requestBody = body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    requestBody,
		Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, credential.AuthToken)
	}
	if status < 200 || status >= 300 {
		err := rocketChatStatusError(raw, status, validate)
		return nil, providers.ProviderRedactError(err, credential.AuthToken)
	}

	return raw, nil
}

func rocketChatStatusError(raw []byte, status int, validate bool) error {
	message := ""
	if payload, err := providers.ProviderJSONValue(raw); err == nil {
		if object, ok := payload.(map[string]any); ok {
			for _, field := range []string{"error", "message"} {
				if text, ok := object[field].(string); ok && strings.TrimSpace(text) != "" {
					message = strings.TrimSpace(text)
					break
				}
			}
		}
	}
	if message == "" {
		message = strings.TrimSpace(string(raw))
	}
	if message == "" {
		message = fmt.Sprintf("Rocket.Chat request failed with status %d.", status)
	}
	if validate && (status == http.StatusUnauthorized || status == http.StatusForbidden) {
		return contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}

	return providers.ProviderStatusError(status, message)
}

// rocketChatActionRequest maps one action id onto its Rocket.Chat REST call.
func rocketChatActionRequest(actionID string, input map[string]any) (string, string, url.Values, map[string]any, error) {
	name := strings.TrimPrefix(actionID, "rocket_chat.")
	switch name {
	case "get_me":
		return http.MethodGet, "/me", nil, nil, nil
	case "list_rooms":
		query := url.Values{}
		rocketChatSetQuery(query, "updatedSince", input["updatedSince"])
		return http.MethodGet, "/rooms.get", query, nil, nil
	case "get_room":
		roomID, _ := input["roomId"].(string)
		roomName, _ := input["roomName"].(string)
		if strings.TrimSpace(roomID) == "" && strings.TrimSpace(roomName) == "" {
			return "", "", nil, nil, contract.Errorf(contract.ErrInvalidInput, "roomId or roomName is required.")
		}
		query := url.Values{}
		rocketChatSetQuery(query, "roomId", input["roomId"])
		rocketChatSetQuery(query, "roomName", input["roomName"])
		if err := rocketChatSetJSONQuery(query, "fields", input, "fields"); err != nil {
			return "", "", nil, nil, err
		}
		return http.MethodGet, "/rooms.info", query, nil, nil
	case "list_channel_messages":
		roomID, err := providers.ProviderInputString(input, "roomId")
		if err != nil {
			return "", "", nil, nil, err
		}
		query := url.Values{"roomId": {roomID}}
		if count, ok, err := providers.ProviderOptionalInt(input, "count"); err != nil {
			return "", "", nil, nil, err
		} else if ok {
			query.Set("count", strconv.Itoa(count))
		}
		if offset, ok, err := providers.ProviderOptionalInt(input, "offset"); err != nil {
			return "", "", nil, nil, err
		} else if ok {
			query.Set("offset", strconv.Itoa(offset))
		}
		if err := rocketChatSetJSONQuery(query, "sort", input, "sort"); err != nil {
			return "", "", nil, nil, err
		}
		if err := rocketChatSetJSONQuery(query, "mentionIds", input, "mentionIds"); err != nil {
			return "", "", nil, nil, err
		}
		if err := rocketChatSetJSONQuery(query, "starredIds", input, "starredIds"); err != nil {
			return "", "", nil, nil, err
		}
		rocketChatSetQuery(query, "pinned", input["pinned"])
		return http.MethodGet, "/channels.messages", query, nil, nil
	case "get_message":
		msgID, err := providers.ProviderInputString(input, "msgId")
		if err != nil {
			return "", "", nil, nil, err
		}
		return http.MethodGet, "/chat.getMessage", url.Values{"msgId": {msgID}}, nil, nil
	case "post_message":
		if _, err := providers.ProviderInputString(input, "roomId"); err != nil {
			return "", "", nil, nil, err
		}
		body := rocketChatBody(input, "roomId", "text", "parseUrls", "alias", "avatar", "emoji", "attachments", "tmid", "customFields")
		return http.MethodPost, "/chat.postMessage", nil, body, nil
	case "update_message":
		if _, err := providers.ProviderInputString(input, "roomId"); err != nil {
			return "", "", nil, nil, err
		}
		if _, err := providers.ProviderInputString(input, "msgId"); err != nil {
			return "", "", nil, nil, err
		}
		body := rocketChatBody(input, "roomId", "msgId", "text", "previewUrls", "customFields")
		return http.MethodPost, "/chat.update", nil, body, nil
	case "delete_message":
		if _, err := providers.ProviderInputString(input, "roomId"); err != nil {
			return "", "", nil, nil, err
		}
		if _, err := providers.ProviderInputString(input, "msgId"); err != nil {
			return "", "", nil, nil, err
		}
		body := rocketChatBody(input, "roomId", "msgId", "asUser")
		return http.MethodPost, "/chat.delete", nil, body, nil
	default:
		return "", "", nil, nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", actionID)
	}
}

// rocketChatBody keeps only the schema fields that the caller supplied,
// mirroring upstream compactObject (absent keys are dropped, null is kept).
func rocketChatBody(input map[string]any, fields ...string) map[string]any {
	body := make(map[string]any, len(fields))
	for _, field := range fields {
		if value, ok := input[field]; ok {
			body[field] = value
		}
	}

	return body
}

func rocketChatSetQuery(query url.Values, key string, value any) {
	switch typed := value.(type) {
	case nil:
		return
	case string:
		if typed == "" {
			return
		}
		query.Set(key, typed)
	case float64:
		query.Set(key, strconv.FormatFloat(typed, 'f', -1, 64))
	case bool:
		query.Set(key, strconv.FormatBool(typed))
	default:
		query.Set(key, fmt.Sprint(typed))
	}
}

func rocketChatSetJSONQuery(query url.Values, key string, input map[string]any, field string) error {
	value, ok := input[field]
	if !ok {
		return nil
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return contract.Errorf(contract.ErrInvalidInput, "%s must be JSON serializable.", field)
	}
	query.Set(key, string(encoded))

	return nil
}

// rocketChatProxy forwards caller requests to the Rocket.Chat API with the
// workspace auth headers, reusing the bounded generic proxy.
type rocketChatProxy struct {
	executor *rocketChatExecutor
	forward  *providers.HTTPProxyExecutor
}

func NewRocketChatProxy() *rocketChatProxy {
	return &rocketChatProxy{
		executor: NewRocketChatExecutor(),
		forward: &providers.HTTPProxyExecutor{
			MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
			// Auth headers are supplied per request; suppress the default
			// bearer Authorization header.
			Headers: func(string) map[string]string { return nil },
		},
	}
}

func (p *rocketChatProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	credential, err := p.executor.readCredential(ctx, req.Credentials)
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": credential.apiBaseURL, "apiKey": credential.AuthToken})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Rocket.Chat Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)
	headers := make(map[string][]string, len(req.Headers)+2)
	for name, values := range req.Headers {
		headers[name] = values
	}
	headers["X-Auth-Token"] = []string{credential.AuthToken}
	headers["X-User-Id"] = []string{credential.UserID}
	req.Headers = headers

	return p.forward.Proxy(ctx, req)
}
