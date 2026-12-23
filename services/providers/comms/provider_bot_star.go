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

const botStarAPIBaseURL = "https://apis.botstar.com/v1"

// botStarExecutor implements the BotStar bot, attribute, audience user and CMS
// actions, the /bots/ identity query, and the BotStar proxy.
type botStarExecutor struct {
	client  *http.Client
	baseURL string
}

func NewBotStarExecutor() *botStarExecutor {
	return &botStarExecutor{client: http.DefaultClient, baseURL: botStarAPIBaseURL}
}

func (e *botStarExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "bot_star.list_bots", "bot_star.create_bot", "bot_star.get_bot", "bot_star.list_bot_attributes",
		"bot_star.create_bot_attribute", "bot_star.update_bot_attribute", "bot_star.delete_bot_attribute",
		"bot_star.publish_bot", "bot_star.get_user", "bot_star.update_user_attributes",
		"bot_star.create_user_attribute", "bot_star.list_cms_entities", "bot_star.create_cms_entity",
		"bot_star.get_cms_entity", "bot_star.update_cms_entity", "bot_star.delete_cms_entity",
		"bot_star.list_cms_entity_items", "bot_star.create_cms_entity_item", "bot_star.get_cms_entity_item",
		"bot_star.update_cms_entity_item", "bot_star.delete_cms_entity_item":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "BotStar", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	authorization := auth.HeaderValue

	switch req.ActionID {
	case "bot_star.list_bots":
		payload, err := e.request(ctx, authorization, secret, http.MethodGet, "/bots/", nil, nil, false)
		if err != nil {
			return nil, err
		}

		return map[string]any{"bots": payload}, nil

	case "bot_star.create_bot":
		payload, err := e.request(ctx, authorization, secret, http.MethodPost, "/bots/", nil,
			botStarPickBody(req.Input, []string{"name"}), false)
		if err != nil {
			return nil, err
		}

		return map[string]any{"bot": payload}, nil

	case "bot_star.get_bot":
		botID, err := providers.ProviderInputString(req.Input, "botId")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, authorization, secret, http.MethodGet,
			"/bots/"+providers.JSEncode(botID), nil, nil, false)
		if err != nil {
			return nil, err
		}

		return map[string]any{"bot": payload}, nil

	case "bot_star.list_bot_attributes":
		botID, err := providers.ProviderInputString(req.Input, "botId")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, authorization, secret, http.MethodGet,
			"/bots/"+providers.JSEncode(botID)+"/attributes", botStarPickQuery(req.Input, []string{"env"}), nil, false)
		if err != nil {
			return nil, err
		}

		return map[string]any{"attributes": payload}, nil

	case "bot_star.create_bot_attribute":
		botID, err := providers.ProviderInputString(req.Input, "botId")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, authorization, secret, http.MethodPost,
			"/bots/"+providers.JSEncode(botID)+"/attributes", botStarPickQuery(req.Input, []string{"env"}),
			botStarAttributeBody(req.Input, []string{"name", "data_type", "desc", "value"}), false)
		if err != nil {
			return nil, err
		}

		return map[string]any{"attribute": payload}, nil

	case "bot_star.update_bot_attribute":
		botID, attributeID, err := botStarBotAttribute(req.Input)
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, authorization, secret, http.MethodPatch,
			"/bots/"+providers.JSEncode(botID)+"/attributes/"+providers.JSEncode(attributeID),
			botStarPickQuery(req.Input, []string{"env"}),
			botStarAttributeBody(req.Input, []string{"desc", "value"}), false)
		if err != nil {
			return nil, err
		}

		return map[string]any{"attribute": payload}, nil

	case "bot_star.delete_bot_attribute":
		botID, attributeID, err := botStarBotAttribute(req.Input)
		if err != nil {
			return nil, err
		}
		if _, err := e.request(ctx, authorization, secret, http.MethodDelete,
			"/bots/"+providers.JSEncode(botID)+"/attributes/"+providers.JSEncode(attributeID),
			botStarPickQuery(req.Input, []string{"env"}), nil, false); err != nil {
			return nil, err
		}

		return map[string]any{"success": true, "status": "success"}, nil

	case "bot_star.publish_bot":
		botID, err := providers.ProviderInputString(req.Input, "botId")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, authorization, secret, http.MethodPost,
			"/bots/"+providers.JSEncode(botID)+"/publish", nil, nil, false)
		if err != nil {
			return nil, err
		}

		return botStarNormalizeSuccess(payload), nil

	case "bot_star.get_user":
		botID, userID, err := botStarBotUser(req.Input)
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, authorization, secret, http.MethodGet,
			"/bots/"+providers.JSEncode(botID)+"/users/"+providers.JSEncode(userID), nil, nil, false)
		if err != nil {
			return nil, err
		}

		return map[string]any{"user": payload}, nil

	case "bot_star.update_user_attributes":
		botID, userID, err := botStarBotUser(req.Input)
		if err != nil {
			return nil, err
		}
		attributes, err := botStarInputObject(req.Input, "attributes")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, authorization, secret, http.MethodPatch,
			"/bots/"+providers.JSEncode(botID)+"/users/"+providers.JSEncode(userID), nil, attributes, false)
		if err != nil {
			return nil, err
		}

		return map[string]any{"attributes": payload}, nil

	case "bot_star.create_user_attribute":
		botID, err := providers.ProviderInputString(req.Input, "botId")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, authorization, secret, http.MethodPost,
			"/bots/"+providers.JSEncode(botID)+"/users/attributes", nil,
			botStarPickBody(req.Input, []string{"field_name", "field_type"}), false)
		if err != nil {
			return nil, err
		}

		return map[string]any{"attribute": payload}, nil

	case "bot_star.list_cms_entities":
		botID, err := providers.ProviderInputString(req.Input, "botId")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, authorization, secret, http.MethodGet,
			"/bots/"+providers.JSEncode(botID)+"/cms_entities", botStarPickQuery(req.Input, []string{"env"}), nil, false)
		if err != nil {
			return nil, err
		}

		return map[string]any{"entities": payload}, nil

	case "bot_star.create_cms_entity":
		botID, err := providers.ProviderInputString(req.Input, "botId")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, authorization, secret, http.MethodPost,
			"/bots/"+providers.JSEncode(botID)+"/cms_entities", botStarPickQuery(req.Input, []string{"env"}),
			botStarPickBody(req.Input, []string{"name", "fields"}), false)
		if err != nil {
			return nil, err
		}

		return map[string]any{"entity": payload}, nil

	case "bot_star.get_cms_entity":
		botID, entityID, err := botStarBotEntity(req.Input)
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, authorization, secret, http.MethodGet,
			"/bots/"+providers.JSEncode(botID)+"/cms_entities/"+providers.JSEncode(entityID),
			botStarPickQuery(req.Input, []string{"env"}), nil, false)
		if err != nil {
			return nil, err
		}

		return map[string]any{"entity": payload}, nil

	case "bot_star.update_cms_entity":
		botID, entityID, err := botStarBotEntity(req.Input)
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, authorization, secret, http.MethodPatch,
			"/bots/"+providers.JSEncode(botID)+"/cms_entities/"+providers.JSEncode(entityID),
			botStarPickQuery(req.Input, []string{"env"}), botStarPickBody(req.Input, []string{"name"}), false)
		if err != nil {
			return nil, err
		}

		return botStarNormalizeSuccess(payload), nil

	case "bot_star.delete_cms_entity":
		botID, entityID, err := botStarBotEntity(req.Input)
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, authorization, secret, http.MethodDelete,
			"/bots/"+providers.JSEncode(botID)+"/cms_entities/"+providers.JSEncode(entityID),
			botStarPickQuery(req.Input, []string{"env"}), nil, false)
		if err != nil {
			return nil, err
		}

		return botStarNormalizeSuccess(payload), nil

	case "bot_star.list_cms_entity_items":
		botID, entityID, err := botStarBotEntity(req.Input)
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, authorization, secret, http.MethodGet,
			"/bots/"+providers.JSEncode(botID)+"/cms_entities/"+providers.JSEncode(entityID)+"/items",
			botStarPickQuery(req.Input, []string{"env", "page", "limit", "name", "status"}), nil, false)
		if err != nil {
			return nil, err
		}

		return map[string]any{"items": payload}, nil

	case "bot_star.create_cms_entity_item":
		botID, entityID, err := botStarBotEntity(req.Input)
		if err != nil {
			return nil, err
		}
		body, err := botStarEntityItemBody(req.Input, []string{"name", "status"})
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, authorization, secret, http.MethodPost,
			"/bots/"+providers.JSEncode(botID)+"/cms_entities/"+providers.JSEncode(entityID)+"/items",
			botStarPickQuery(req.Input, []string{"env"}), body, false)
		if err != nil {
			return nil, err
		}

		return map[string]any{"item": payload}, nil

	case "bot_star.get_cms_entity_item":
		botID, entityID, itemID, err := botStarBotEntityItem(req.Input)
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, authorization, secret, http.MethodGet,
			"/bots/"+providers.JSEncode(botID)+"/cms_entities/"+providers.JSEncode(entityID)+"/items/"+providers.JSEncode(itemID),
			botStarPickQuery(req.Input, []string{"env"}), nil, false)
		if err != nil {
			return nil, err
		}

		return map[string]any{"item": payload}, nil

	case "bot_star.update_cms_entity_item":
		botID, entityID, itemID, err := botStarBotEntityItem(req.Input)
		if err != nil {
			return nil, err
		}
		body, err := botStarEntityItemBody(req.Input, []string{"name", "status"})
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, authorization, secret, http.MethodPatch,
			"/bots/"+providers.JSEncode(botID)+"/cms_entities/"+providers.JSEncode(entityID)+"/items/"+providers.JSEncode(itemID),
			botStarPickQuery(req.Input, []string{"env"}), body, false)
		if err != nil {
			return nil, err
		}

		return botStarNormalizeSuccess(payload), nil

	case "bot_star.delete_cms_entity_item":
		botID, entityID, itemID, err := botStarBotEntityItem(req.Input)
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, authorization, secret, http.MethodDelete,
			"/bots/"+providers.JSEncode(botID)+"/cms_entities/"+providers.JSEncode(entityID)+"/items/"+providers.JSEncode(itemID),
			botStarPickQuery(req.Input, []string{"env"}), nil, false)
		if err != nil {
			return nil, err
		}

		return botStarNormalizeSuccess(payload), nil
	}

	return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
}

// QueryIdentity lists bots to prove the API token works and reports the first
// bot id.
func (e *botStarExecutor) QueryIdentity(ctx context.Context, credentials string) (string, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(credentials, "BotStar", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return "", err
	}
	payload, err := e.request(ctx, auth.HeaderValue, secret, http.MethodGet, "/bots/", nil, nil, true)
	if err != nil {
		return "", err
	}
	if bots, ok := payload.([]any); ok && len(bots) > 0 {
		if bot, ok := bots[0].(map[string]any); ok {
			if id := strings.TrimSpace(providers.ProviderOptionalString(bot, "id")); id != "" {
				return "bot_star:" + id, nil
			}
		}
	}

	return "bot_star:api_token", nil
}

func (e *botStarExecutor) request(ctx context.Context, authorization, secret, method, path string, query url.Values, body any, validate bool) (any, error) {
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	call := providers.ProviderCall{
		Method: method,
		URL:    target,
		Headers: map[string]string{
			"authorization": authorization,
			"content-type":  "application/json",
		},
	}
	if body != nil {
		call.Body = body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := botStarPayload(raw)
	if parseErr != nil {
		return nil, providers.ProviderRedactError(parseErr, secret)
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderRedactKey(botStarErrorMessage(payload, status), secret)
		if validate && (status == http.StatusUnauthorized || status == http.StatusForbidden) {
			return nil, contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
		}

		return nil, providers.ProviderStatusError(status, message)
	}

	return payload, nil
}

func botStarPayload(raw []byte) (any, error) {
	if len(strings.TrimSpace(string(raw))) == 0 {
		return nil, nil
	}
	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "BotStar returned invalid JSON.")
	}

	return payload, nil
}

func botStarErrorMessage(payload any, status int) string {
	if record, ok := payload.(map[string]any); ok {
		for _, field := range []string{"message", "error"} {
			if text, ok := record[field].(string); ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
		}
	}
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}

	return fmt.Sprintf("BotStar request failed with status %d", status)
}

func botStarPickQuery(input map[string]any, keys []string) url.Values {
	query := url.Values{}
	for _, key := range keys {
		switch value := input[key].(type) {
		case string:
			query.Set(key, value)
		case bool:
			query.Set(key, strconv.FormatBool(value))
		case float64:
			query.Set(key, strconv.FormatFloat(value, 'f', -1, 64))
		case int:
			query.Set(key, strconv.Itoa(value))
		case json.Number:
			query.Set(key, value.String())
		}
	}

	return query
}

func botStarPickBody(input map[string]any, keys []string) map[string]any {
	body := make(map[string]any, len(keys))
	for _, key := range keys {
		if value, ok := input[key]; ok {
			body[key] = value
		}
	}

	return body
}

func botStarAttributeBody(input map[string]any, keys []string) map[string]any {
	body := botStarRecordOrEmpty(input["localizedValues"])
	for key, value := range botStarPickBody(input, keys) {
		body[key] = value
	}

	return body
}

func botStarEntityItemBody(input map[string]any, keys []string) (map[string]any, error) {
	body := botStarRecordOrEmpty(input["data"])
	for _, key := range []string{"name", "status"} {
		if _, ok := body[key]; ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "data.%s conflicts with an explicit CMS item field.", key)
		}
	}
	for key, value := range botStarPickBody(input, keys) {
		body[key] = value
	}

	return body, nil
}

func botStarNormalizeSuccess(payload any) map[string]any {
	status := "success"
	if record, ok := payload.(map[string]any); ok {
		if text, ok := record["status"].(string); ok && strings.TrimSpace(text) != "" {
			status = text
		}
	}

	return map[string]any{"success": status == "success" || status == "ok", "status": status}
}

func botStarRecordOrEmpty(value any) map[string]any {
	if record, ok := value.(map[string]any); ok {
		return record
	}

	return map[string]any{}
}

func botStarInputObject(input map[string]any, field string) (map[string]any, error) {
	record, ok := input[field].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an object.", field)
	}

	return record, nil
}

func botStarBotAttribute(input map[string]any) (string, string, error) {
	botID, err := providers.ProviderInputString(input, "botId")
	if err != nil {
		return "", "", err
	}
	attributeID, err := providers.ProviderInputString(input, "attributeId")
	if err != nil {
		return "", "", err
	}

	return botID, attributeID, nil
}

func botStarBotUser(input map[string]any) (string, string, error) {
	botID, err := providers.ProviderInputString(input, "botId")
	if err != nil {
		return "", "", err
	}
	userID, err := providers.ProviderInputString(input, "userId")
	if err != nil {
		return "", "", err
	}

	return botID, userID, nil
}

func botStarBotEntity(input map[string]any) (string, string, error) {
	botID, err := providers.ProviderInputString(input, "botId")
	if err != nil {
		return "", "", err
	}
	entityID, err := providers.ProviderInputString(input, "entityId")
	if err != nil {
		return "", "", err
	}

	return botID, entityID, nil
}

func botStarBotEntityItem(input map[string]any) (string, string, string, error) {
	botID, entityID, err := botStarBotEntity(input)
	if err != nil {
		return "", "", "", err
	}
	itemID, err := providers.ProviderInputString(input, "entityItemId")
	if err != nil {
		return "", "", "", err
	}

	return botID, entityID, itemID, nil
}

type botStarProxy struct {
	executor *botStarExecutor
}

func NewBotStarProxy() *botStarProxy {
	return &botStarProxy{executor: NewBotStarExecutor()}
}

// Proxy forwards caller requests to BotStar with Bearer auth and JSON headers.
func (p *botStarProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "BotStar")
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": p.executor.baseURL, "apiKey": apiKey})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The BotStar Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)
	forward := &providers.HTTPProxyExecutor{
		MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
		Authorize: func(apiKey string) (string, string) {
			return "Authorization", "Bearer " + apiKey
		},
		Headers: func(string) map[string]string {
			return map[string]string{"accept": "application/json", "content-type": "application/json"}
		},
	}

	return forward.Proxy(ctx, req)
}
