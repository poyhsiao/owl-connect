package comms

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const commpeakAPIBaseURL = "https://gw.commpeak.com/textpeak"

// CommpeakExecutor implements CommPeak TextPeak stream, sender, domain, message and SMS actions.
type CommpeakExecutor struct {
	client  *http.Client
	baseURL string
}

func NewCommpeakExecutor() *CommpeakExecutor {
	return &CommpeakExecutor{client: http.DefaultClient, baseURL: commpeakAPIBaseURL}
}

func (e *CommpeakExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	secret, err := providers.ParseAPIKeyCredential(req.Credentials, "CommPeak")
	if err != nil {
		return nil, err
	}

	var method, path string
	var query url.Values
	var body map[string]any
	switch req.ActionID {
	case "commpeak.list_streams":
		path, query = "/streams", commpeakListParams(req.Input)
	case "commpeak.get_stream", "commpeak.get_stream_token":
		id, err := commpeakPositiveInt(req.Input, "streamId")
		if err != nil {
			return nil, err
		}
		path = "/streams/" + strconv.Itoa(id)
		if req.ActionID == "commpeak.get_stream_token" {
			path += "/token"
		}
	case "commpeak.list_senders":
		path, query = "/senders", commpeakListParams(req.Input)
	case "commpeak.list_domains":
		path, query = "/domains", commpeakListParams(req.Input)
	case "commpeak.list_messages":
		path = "/streams/messages"
		query = commpeakQuery(req.Input, []string{"type", "status", "phone", "startDate", "endDate"}, []string{"streamId", "page", "itemsPerPage"})
	case "commpeak.list_incoming_messages":
		path = "/streams/incoming_messages"
		query = commpeakQuery(req.Input, []string{"sender", "destination", "startDate", "endDate"}, []string{"streamId", "page", "itemsPerPage"})
	case "commpeak.send_sms":
		id, err := commpeakPositiveInt(req.Input, "streamId")
		if err != nil {
			return nil, err
		}
		sender := providers.ProviderOptionalString(req.Input, "sender")
		rawMessages, _ := req.Input["messages"].([]any)
		messages := make([]any, 0, len(rawMessages))
		for _, item := range rawMessages {
			message, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "messages entries must be objects.")
			}
			out := map[string]any{}
			for _, pair := range [][2]string{
				{"internal_id", "internalId"}, {"sender", "sender"},
				{"recipient_phone", "recipientPhone"}, {"message_content", "messageContent"},
			} {
				if value := providers.ProviderOptionalString(message, pair[1]); value != "" {
					out[pair[0]] = value
				}
			}
			if sender == "" && out["sender"] == nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "sender is required on every message when top-level sender is omitted.")
			}
			messages = append(messages, out)
		}
		token, err := e.streamToken(ctx, secret, id)
		if err != nil {
			return nil, err
		}
		body = map[string]any{"messages": messages}
		if sender != "" {
			body["sender"] = sender
		}
		method, path = http.MethodPost, "/streams/simple_send"
		return e.call(ctx, secret, token, method, path, query, body, true)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	return e.call(ctx, secret, secret, http.MethodGet, path, query, body, false)
}

func (e *CommpeakExecutor) streamToken(ctx context.Context, secret string, streamID int) (string, error) {
	payload, err := e.call(ctx, secret, secret, http.MethodGet, "/streams/"+strconv.Itoa(streamID)+"/token", nil, nil, true)
	if err != nil {
		return "", err
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return "", contract.Errorf(contract.ErrProviderRequest, "CommPeak did not return a stream token.")
	}
	token, ok := record["token"].(string)
	if !ok || token == "" {
		return "", contract.Errorf(contract.ErrProviderRequest, "CommPeak did not return a stream token.")
	}

	return token, nil
}

func (e *CommpeakExecutor) call(ctx context.Context, apiKey, token, method, path string, query url.Values, body map[string]any, requireObject bool) (any, error) {
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: map[string]string{"Authorization": token, "accept": "application/json"},
	})
	secrets := []string{apiKey}
	if token != apiKey {
		secrets = append(secrets, token)
	}
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secrets...)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status >= 400 || commpeakFailureEnvelope(payload) {
		message := providers.ProviderRedactKey(providers.JSONAPIErrorMessage(payload, status, "CommPeak", nil), secrets...)
		return nil, providers.ProviderStatusError(status, message)
	}
	if parseErr != nil {
		return nil, providers.ProviderRedactAll(parseErr, secrets...)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		if requireObject {
			return nil, contract.Errorf(contract.ErrProviderRequest, "CommPeak returned a non-object JSON response.")
		}
		return payload, nil
	}
	if method == http.MethodPost && path == "/streams/simple_send" {
		return map[string]any{
			"status":   record["status"] == true,
			"taskId":   providers.ProviderNullableString(record["task_id"]),
			"messages": providers.ProviderNullableArray(record["messages"]),
			"raw":      record,
		}, nil
	}

	return record, nil
}

func commpeakFailureEnvelope(payload any) bool {
	record, ok := payload.(map[string]any)
	return ok && record["status"] == false
}

func commpeakPositiveInt(input map[string]any, name string) (int, error) {
	value, present, err := providers.ProviderOptionalInt(input, name)
	if err != nil || !present || value < 1 {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", name)
	}

	return value, nil
}

func commpeakListParams(input map[string]any) url.Values {
	query := url.Values{}
	if value := providers.ProviderStringValue(input["page"]); value != "" {
		query.Set("_page", value)
	}
	if value := providers.ProviderStringValue(input["itemsPerPage"]); value != "" {
		query.Set("itemsPerPage", value)
	}

	return query
}

func commpeakQuery(input map[string]any, textNames, numberNames []string) url.Values {
	query := url.Values{}
	for _, name := range textNames {
		if value := providers.ProviderOptionalString(input, name); value != "" {
			query.Set(name, value)
		}
	}
	for _, name := range numberNames {
		if value := providers.ProviderStringValue(input[name]); value != "" {
			query.Set(name, value)
		}
	}

	return query
}
