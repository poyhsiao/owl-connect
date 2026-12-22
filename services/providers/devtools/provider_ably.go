package devtools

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

const (
	ablyAPIBaseURL              = "https://main.realtime.ably.net"
	ablyDefaultChannelSeparator = ","
)

// ablyExecutor implements the Ably REST channel, presence, stats and push actions.
type ablyExecutor struct {
	client  *http.Client
	baseURL string
}

func NewAblyExecutor() *ablyExecutor {
	return &ablyExecutor{client: http.DefaultClient, baseURL: ablyAPIBaseURL}
}

func (e *ablyExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "ably.batch_presence",
		"ably.batch_presence_history",
		"ably.create_channel",
		"ably.delete_channel_subscription",
		"ably.get_channel_details",
		"ably.get_channel_history",
		"ably.get_presence_history",
		"ably.get_service_time",
		"ably.get_stats",
		"ably.list_push_channel_subscriptions",
		"ably.publish_message_to_channel":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "Ably", providers.APIKeyBasic(""))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "ably.batch_presence":
		return e.batchPresence(ctx, req, auth)
	case "ably.batch_presence_history":
		return e.batchPresenceHistory(ctx, req, auth)
	case "ably.create_channel":
		return e.createChannel(ctx, req, auth)
	case "ably.delete_channel_subscription":
		return e.deleteChannelSubscription(ctx, req, auth)
	case "ably.get_channel_details":
		return e.getChannelDetails(ctx, req, auth)
	case "ably.get_channel_history":
		return e.getChannelHistory(ctx, req, auth)
	case "ably.get_presence_history":
		return e.getPresenceHistory(ctx, req, auth)
	case "ably.get_service_time":
		return e.getServiceTime(ctx, auth)
	case "ably.get_stats":
		return e.getStats(ctx, req, auth)
	case "ably.list_push_channel_subscriptions":
		return e.listPushChannelSubscriptions(ctx, req, auth)
	default:
		return e.publishMessage(ctx, req, auth)
	}
}

func (e *ablyExecutor) batchPresence(ctx context.Context, req contract.ExecuteRequest, auth providers.APIKeyAuth) (any, error) {
	separator := ablySeparator(req.Input)
	channels, err := ablyChannels(req.Input["channels"], separator)
	if err != nil {
		return nil, err
	}
	query := url.Values{"channels": {strings.Join(channels, separator)}}
	if separator != ablyDefaultChannelSeparator {
		query.Set("separator", separator)
	}
	response, err := e.request(ctx, auth, http.MethodGet, "/presence", query, nil)
	if err != nil {
		return nil, err
	}
	results, err := ablyObjectArray(response.payload, "batch presence response")
	if err != nil {
		return nil, err
	}

	return ablyWithLinks(map[string]any{"results": results}, response.links), nil
}

func (e *ablyExecutor) batchPresenceHistory(ctx context.Context, req contract.ExecuteRequest, auth providers.APIKeyAuth) (any, error) {
	separator := ablySeparator(req.Input)
	channels, err := ablyChannels(req.Input["channels"], separator)
	if err != nil {
		return nil, err
	}
	results := make([]any, 0, len(channels))
	for _, channel := range channels {
		response, err := e.request(ctx, auth, http.MethodGet, "/channels/"+providers.JSEncode(channel)+"/presence/history", ablyHistoryQuery(req.Input), nil)
		if err != nil {
			return nil, err
		}
		presence, err := ablyObjectArray(response.payload, "presence history response")
		if err != nil {
			return nil, err
		}
		results = append(results, ablyWithLinks(map[string]any{"channel": channel, "presence": presence}, response.links))
	}

	return map[string]any{"results": results}, nil
}

func (e *ablyExecutor) createChannel(ctx context.Context, req contract.ExecuteRequest, auth providers.APIKeyAuth) (any, error) {
	channelID, err := providers.ProviderInputString(req.Input, "channel_id")
	if err != nil {
		return nil, err
	}
	response, err := e.request(ctx, auth, http.MethodGet, "/channels/"+providers.JSEncode(channelID), nil, nil)
	if err != nil {
		return nil, err
	}
	channel, err := ablyObject(response.payload, "create channel response")
	if err != nil {
		return nil, err
	}

	return map[string]any{"channel_id": channelID, "channel": channel}, nil
}

func (e *ablyExecutor) deleteChannelSubscription(ctx context.Context, req contract.ExecuteRequest, auth providers.APIKeyAuth) (any, error) {
	query := ablyPushQuery(req.Input)
	if !query.Has("deviceId") && !query.Has("clientId") {
		return nil, contract.Errorf(contract.ErrInvalidInput, "device_id or client_id is required to delete an Ably channel subscription.")
	}
	if query.Has("deviceId") && query.Has("clientId") {
		return nil, contract.Errorf(contract.ErrInvalidInput, "provide only one of device_id or client_id when deleting an Ably channel subscription.")
	}
	if _, err := e.request(ctx, auth, http.MethodDelete, "/push/channelSubscriptions", query, nil); err != nil {
		return nil, err
	}

	return map[string]any{"success": true}, nil
}

func (e *ablyExecutor) getChannelDetails(ctx context.Context, req contract.ExecuteRequest, auth providers.APIKeyAuth) (any, error) {
	channelID, err := providers.ProviderInputString(req.Input, "channel_id")
	if err != nil {
		return nil, err
	}
	response, err := e.request(ctx, auth, http.MethodGet, "/channels/"+providers.JSEncode(channelID), nil, nil)
	if err != nil {
		return nil, err
	}
	channel, err := ablyObject(response.payload, "channel details response")
	if err != nil {
		return nil, err
	}

	return map[string]any{"channel": channel}, nil
}

func (e *ablyExecutor) getChannelHistory(ctx context.Context, req contract.ExecuteRequest, auth providers.APIKeyAuth) (any, error) {
	channelID, err := providers.ProviderInputString(req.Input, "channel_id")
	if err != nil {
		return nil, err
	}
	response, err := e.request(ctx, auth, http.MethodGet, "/channels/"+providers.JSEncode(channelID)+"/messages", ablyHistoryQuery(req.Input), nil)
	if err != nil {
		return nil, err
	}
	messages, err := ablyObjectArray(response.payload, "channel history response")
	if err != nil {
		return nil, err
	}

	return ablyWithLinks(map[string]any{"messages": messages}, response.links), nil
}

func (e *ablyExecutor) getPresenceHistory(ctx context.Context, req contract.ExecuteRequest, auth providers.APIKeyAuth) (any, error) {
	channelID, err := providers.ProviderInputString(req.Input, "channel_id")
	if err != nil {
		return nil, err
	}
	response, err := e.request(ctx, auth, http.MethodGet, "/channels/"+providers.JSEncode(channelID)+"/presence/history", ablyHistoryQuery(req.Input), nil)
	if err != nil {
		return nil, err
	}
	presence, err := ablyObjectArray(response.payload, "presence history response")
	if err != nil {
		return nil, err
	}

	return ablyWithLinks(map[string]any{"presence": presence}, response.links), nil
}

func (e *ablyExecutor) getServiceTime(ctx context.Context, auth providers.APIKeyAuth) (any, error) {
	response, err := e.request(ctx, auth, http.MethodGet, "/time", nil, nil)
	if err != nil {
		return nil, err
	}
	items, ok := response.payload.([]any)
	if !ok || len(items) == 0 {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Ably returned an invalid service time response.")
	}
	switch items[0].(type) {
	case float64, int:
		return map[string]any{"time": items[0]}, nil
	default:
		return nil, contract.Errorf(contract.ErrProviderRequest, "Ably returned an invalid service time response.")
	}
}

func (e *ablyExecutor) getStats(ctx context.Context, req contract.ExecuteRequest, auth providers.APIKeyAuth) (any, error) {
	response, err := e.request(ctx, auth, http.MethodGet, "/stats", ablyHistoryQuery(req.Input), nil)
	if err != nil {
		return nil, err
	}
	stats, err := ablyObjectArray(response.payload, "stats response")
	if err != nil {
		return nil, err
	}

	return ablyWithLinks(map[string]any{"stats": stats}, response.links), nil
}

func (e *ablyExecutor) listPushChannelSubscriptions(ctx context.Context, req contract.ExecuteRequest, auth providers.APIKeyAuth) (any, error) {
	response, err := e.request(ctx, auth, http.MethodGet, "/push/channelSubscriptions", ablyPushQuery(req.Input), nil)
	if err != nil {
		return nil, err
	}
	subscriptions, err := ablyObjectArray(response.payload, "push channel subscriptions response")
	if err != nil {
		return nil, err
	}

	return ablyWithLinks(map[string]any{"subscriptions": subscriptions}, response.links), nil
}

func (e *ablyExecutor) publishMessage(ctx context.Context, req contract.ExecuteRequest, auth providers.APIKeyAuth) (any, error) {
	channelID, err := providers.ProviderInputString(req.Input, "channel_id")
	if err != nil {
		return nil, err
	}
	body := map[string]any{}
	for inputName, bodyName := range map[string]string{
		"id": "id", "name": "name", "encoding": "encoding", "client_id": "clientId", "connection_key": "connectionKey",
	} {
		if text, ok := req.Input[inputName].(string); ok {
			body[bodyName] = text
		}
	}
	if data, ok := req.Input["data"]; ok {
		body["data"] = data
	}
	if extras, ok := req.Input["extras"].(map[string]any); ok {
		body["extras"] = extras
	}

	response, err := e.request(ctx, auth, http.MethodPost, "/channels/"+providers.JSEncode(channelID)+"/messages", nil, body)
	if err != nil {
		return nil, err
	}
	result, err := ablyObject(response.payload, "publish response")
	if err != nil {
		return nil, err
	}

	return map[string]any{"result": result}, nil
}

type ablyResponse struct {
	payload any
	links   map[string]string
}

func (e *ablyExecutor) request(ctx context.Context, auth providers.APIKeyAuth, method, path string, query url.Values, body any) (ablyResponse, error) {
	target := strings.TrimRight(e.baseURL, "/") + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	call := providers.ProviderCall{
		Method:  method,
		URL:     target,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue, "accept": "application/json"},
	}
	if body != nil {
		call.Body = body
	}
	var header http.Header
	call.ResponseHeader = &header

	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return ablyResponse{}, providers.ProviderRedactError(err, auth.HeaderValue)
	}
	payload, parseErr := ablyPayload(raw)
	if status < 200 || status >= 300 {
		message := providers.ProviderRedactKey(ablyErrorMessage(payload, header, status), auth.HeaderValue)
		return ablyResponse{}, providers.ProviderStatusError(ablyErrorStatus(status), message)
	}
	if parseErr != nil {
		return ablyResponse{}, contract.Errorf(contract.ErrProviderRequest, "Ably returned invalid JSON.")
	}

	return ablyResponse{payload: payload, links: ablyLinks(header)}, nil
}

func ablyPayload(raw []byte) (any, error) {
	if len(strings.TrimSpace(string(raw))) == 0 {
		return nil, nil
	}
	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return string(raw), err
	}

	return payload, nil
}

func ablyErrorMessage(payload any, header http.Header, status int) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	if record, ok := payload.(map[string]any); ok {
		if object, ok := record["error"].(map[string]any); ok {
			if message, ok := object["message"].(string); ok && message != "" {
				return message
			}
		}
		if message, ok := record["message"].(string); ok && message != "" {
			return message
		}
	}
	if message := header.Get("x-ably-errormessage"); message != "" {
		return message
	}
	if message := http.StatusText(status); message != "" {
		return message
	}

	return "ably request failed"
}

func ablyErrorStatus(status int) int {
	switch {
	case status == http.StatusTooManyRequests:
		return status
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return http.StatusUnauthorized
	case status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusUnprocessableEntity:
		return http.StatusBadRequest
	case status >= 500:
		return http.StatusBadGateway
	case status == 0:
		return http.StatusBadGateway
	default:
		return status
	}
}

func ablySeparator(input map[string]any) string {
	if separator := providers.ProviderOptionalString(input, "separator"); separator != "" {
		return separator
	}

	return ablyDefaultChannelSeparator
}

func ablyChannels(value any, separator string) ([]string, error) {
	switch typed := value.(type) {
	case []any:
		channels := make([]string, 0, len(typed))
		for _, item := range typed {
			text, ok := item.(string)
			if !ok || strings.TrimSpace(text) == "" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "channels must contain non-empty strings.")
			}
			channels = append(channels, text)
		}
		if len(channels) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "channels is required.")
		}

		return channels, nil
	case string:
		channels := make([]string, 0)
		for _, part := range strings.Split(typed, separator) {
			if channel := strings.TrimSpace(part); channel != "" {
				channels = append(channels, channel)
			}
		}
		if len(channels) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "channels is required.")
		}

		return channels, nil
	default:
		return nil, contract.Errorf(contract.ErrInvalidInput, "channels is required.")
	}
}

func ablyHistoryQuery(input map[string]any) url.Values {
	return ablyQuery(map[string]any{
		"start": input["start"], "end": input["end"], "limit": input["limit"],
		"direction": input["direction"], "unit": input["unit"],
	})
}

func ablyPushQuery(input map[string]any) url.Values {
	return ablyQuery(map[string]any{
		"channel": input["channel"], "clientId": input["client_id"], "deviceId": input["device_id"],
		"concatFilters": input["concat_filters"], "limit": input["limit"],
	})
}

func ablyQuery(fields map[string]any) url.Values {
	query := url.Values{}
	for name, value := range fields {
		switch typed := value.(type) {
		case nil:
			continue
		case string:
			if typed != "" {
				query.Set(name, typed)
			}
		case float64:
			query.Set(name, strconv.FormatFloat(typed, 'f', -1, 64))
		case int:
			query.Set(name, strconv.Itoa(typed))
		case bool:
			query.Set(name, strconv.FormatBool(typed))
		}
	}

	return query
}

func ablyLinks(header http.Header) map[string]string {
	linkHeader := header.Get("link")
	if linkHeader == "" {
		return nil
	}
	links := map[string]string{}
	for _, part := range strings.Split(linkHeader, ",") {
		start := strings.Index(part, "<")
		end := strings.Index(part, ">")
		relStart := strings.Index(part, `rel="`)
		if start < 0 || end <= start || relStart < 0 {
			continue
		}
		relValueStart := relStart + len(`rel="`)
		relValueEnd := strings.Index(part[relValueStart:], `"`)
		if relValueEnd <= 0 {
			continue
		}
		links[part[relValueStart:relValueStart+relValueEnd]] = part[start+1 : end]
	}
	if len(links) == 0 {
		return nil
	}

	return links
}

func ablyObjectArray(payload any, label string) ([]any, error) {
	items, ok := payload.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Ably returned an invalid %s.", label)
	}
	records := make([]any, 0, len(items))
	for _, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Ably returned an invalid %s.", label)
		}
		records = append(records, record)
	}

	return records, nil
}

func ablyObject(payload any, label string) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Ably returned an invalid %s.", label)
	}

	return record, nil
}

func ablyWithLinks(result map[string]any, links map[string]string) map[string]any {
	if len(links) > 0 {
		result["links"] = links
	}

	return result
}
