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

const chaportBaseURL = "https://app.chaport.com/api/v1"

// chaportExecutor implements the Chaport visitor, chat and chat event reads and
// the Chaport proxy.
type chaportExecutor struct {
	client  *http.Client
	baseURL string
}

func NewChaportExecutor() *chaportExecutor {
	return &chaportExecutor{client: http.DefaultClient, baseURL: chaportBaseURL}
}

func (e *chaportExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Chaport", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	path, query, err := chaportActionRequest(req.ActionID, req.Input)
	if err != nil {
		return nil, err
	}
	payload, err := e.request(ctx, auth, secret, path, query, false)
	if err != nil {
		return nil, err
	}

	return chaportFilterEvents(req.Input, payload), nil
}

// QueryIdentity reads the current API key owner, proving the credential works.
func (e *chaportExecutor) QueryIdentity(ctx context.Context, credentials string) (string, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(credentials, "Chaport", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return "", err
	}
	if _, err := e.request(ctx, auth, secret, "/me.json", nil, true); err != nil {
		return "", err
	}

	return "chaport:api_key", nil
}

func (e *chaportExecutor) request(ctx context.Context, auth providers.APIKeyAuth, secret, path string, query url.Values, validate bool) (map[string]any, error) {
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if parseErr != nil {
		if status < 200 || status >= 300 {
			return nil, providers.ProviderStatusError(status, fmt.Sprintf("Chaport returned a non-JSON response (HTTP %d)", status))
		}

		return nil, contract.Errorf(contract.ErrProviderRequest, "Chaport returned a non-JSON response (HTTP %d).", status)
	}
	if status < 200 || status >= 300 {
		message := chaportErrorMessage(payload, status)
		if validate && (status == http.StatusUnauthorized || status == http.StatusForbidden) {
			return nil, contract.Errorf(contract.ErrCredentialInvalid, "%s", providers.ProviderRedactKey(message, secret))
		}

		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(message, secret))
	}
	object, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Chaport returned a non-object response.")
	}

	return object, nil
}

func chaportActionRequest(actionID string, input map[string]any) (string, url.Values, error) {
	if !strings.HasPrefix(actionID, "chaport.") {
		return "", nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", actionID)
	}
	name := strings.TrimPrefix(actionID, "chaport.")
	switch name {
	case "list_visitors":
		query := url.Values{}
		if page, ok, err := providers.ProviderOptionalInt(input, "page"); err != nil {
			return "", nil, err
		} else if ok {
			query.Set("page", strconv.Itoa(page))
		}

		return "/visitors", query, nil
	case "get_visitor", "get_latest_chat", "get_chat", "list_chat_events", "get_chat_event":
		visitorID, err := providers.ProviderInputString(input, "visitorId")
		if err != nil {
			return "", nil, err
		}
		visitor, err := chaportPathID(visitorID)
		if err != nil {
			return "", nil, err
		}
		path := "/visitors/" + visitor
		if name == "get_visitor" {
			return path, nil, nil
		}
		path += "/chats"
		query := url.Values{}
		if name != "get_latest_chat" {
			chatID, err := chaportRequiredInt(input, "chatId")
			if err != nil {
				return "", nil, err
			}
			path += "/" + strconv.Itoa(chatID)
		}
		switch name {
		case "list_chat_events", "get_chat_event":
			path += "/events"
			if name == "get_chat_event" {
				eventID, err := providers.ProviderInputString(input, "eventId")
				if err != nil {
					return "", nil, err
				}
				event, err := chaportPathID(eventID)
				if err != nil {
					return "", nil, err
				}
				path += "/" + event
			}
		default:
			if transcript, ok := input["transcript"].(bool); ok {
				query.Set("transcript", strconv.FormatBool(transcript))
			}
		}

		return path, query, nil
	default:
		return "", nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", actionID)
	}
}

func chaportPathID(value string) (string, error) {
	if value == "." || value == ".." {
		return "", contract.Errorf(contract.ErrInvalidInput, "Chaport IDs cannot be dot segments.")
	}

	return url.PathEscape(value), nil
}

func chaportRequiredInt(input map[string]any, name string) (int, error) {
	value, ok, err := providers.ProviderOptionalInt(input, name)
	if err != nil {
		return 0, err
	}
	if !ok {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
	}

	return value, nil
}

func chaportFilterEvents(input map[string]any, payload map[string]any) map[string]any {
	types, ok := input["eventTypes"].([]any)
	if !ok || input["transcript"] == true {
		return payload
	}
	result, ok := payload["result"].(map[string]any)
	if !ok {
		return payload
	}
	events, ok := result["events"].([]any)
	if !ok {
		return payload
	}
	filtered := make([]any, 0, len(events))
	for _, event := range events {
		if nested, ok := event.([]any); ok {
			for _, item := range nested {
				if chaportEventTypeIncluded(item, types) {
					filtered = append(filtered, item)
				}
			}
			continue
		}
		if chaportEventTypeIncluded(event, types) {
			filtered = append(filtered, event)
		}
	}
	resultCopy := make(map[string]any, len(result))
	for key, value := range result {
		resultCopy[key] = value
	}
	resultCopy["events"] = filtered
	payloadCopy := make(map[string]any, len(payload))
	for key, value := range payload {
		payloadCopy[key] = value
	}
	payloadCopy["result"] = resultCopy

	return payloadCopy
}

func chaportEventTypeIncluded(event any, types []any) bool {
	record, ok := event.(map[string]any)
	if !ok {
		return false
	}
	eventType, _ := record["type"].(string)
	for _, candidate := range types {
		if text, ok := candidate.(string); ok && text == eventType {
			return true
		}
	}

	return false
}

func chaportErrorMessage(payload any, status int) string {
	if record, ok := payload.(map[string]any); ok {
		if text, ok := record["message"].(string); ok && strings.TrimSpace(text) != "" {
			return text
		}
		if object, ok := record["error"].(map[string]any); ok {
			if text, ok := object["message"].(string); ok && strings.TrimSpace(text) != "" {
				return text
			}
		}
		if text, ok := record["error"].(string); ok && strings.TrimSpace(text) != "" {
			return text
		}
	}

	return fmt.Sprintf("Chaport request failed (HTTP %d)", status)
}

type chaportProxy struct {
	executor *chaportExecutor
}

func NewChaportProxy() *chaportProxy {
	return &chaportProxy{executor: NewChaportExecutor()}
}

// Proxy forwards a caller request to Chaport with the connection's access token.
func (p *chaportProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	_, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Chaport", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": p.executor.baseURL, "apiKey": secret})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Chaport Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)
	forward := &providers.HTTPProxyExecutor{
		MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
		Authorize: func(key string) (string, string) {
			return "Authorization", "Bearer " + key
		},
	}

	return forward.Proxy(ctx, req)
}
