package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	falAiPlatformBaseURL = "https://api.fal.ai"
	falAiQueueBaseURL    = "https://queue.fal.run"
	falAiQueueAuthority  = "queue.fal.run"
)

type falAiExecutor struct {
	client         *http.Client
	platformURL    string
	queueURL       string
	queueAuthority string
	queueScheme    string
}

func NewFalAiExecutor() *falAiExecutor {
	return &falAiExecutor{
		client:         http.DefaultClient,
		platformURL:    falAiPlatformBaseURL,
		queueURL:       falAiQueueBaseURL,
		queueAuthority: falAiQueueAuthority,
		queueScheme:    "https",
	}
}

var falAiActions = map[string]bool{
	"fal_ai.submit_queue_request":     true,
	"fal_ai.get_models":               true,
	"fal_ai.get_pricing":              true,
	"fal_ai.estimate_pricing":         true,
	"fal_ai.get_jwks":                 true,
	"fal_ai.queue_get_status":         true,
	"fal_ai.queue_get_status_stream":  true,
	"fal_ai.get_queue_request_result": true,
	"fal_ai.cancel_queue_request":     true,
}

func (e *falAiExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !falAiActions[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "fal.ai", providers.APIKeyHeader("Authorization", "Key "))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "fal_ai.get_models":
		query := url.Values{}
		falAiQuery(query, req.Input, []string{"q", "limit", "cursor", "status", "category"})
		for _, field := range []string{"expand", "endpointId"} {
			queryKey := field
			if field == "endpointId" {
				queryKey = "endpoint_id"
			}
			falAiRepeatedQuery(query, req.Input[field], queryKey)
		}
		payload, err := e.call(ctx, auth, secret, strings.TrimRight(e.platformURL, "/")+"/v1/models?"+query.Encode(), http.MethodGet, nil, "application/json")
		if err != nil {
			return nil, err
		}
		object, _ := payload.(map[string]any)
		if object == nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "fal.ai returned an invalid models payload.")
		}
		models, _ := object["models"].([]any)
		if models == nil {
			models = []any{}
		}
		return map[string]any{"models": models, "hasMore": object["has_more"] == true, "nextCursor": object["next_cursor"]}, nil
	case "fal_ai.get_pricing":
		query := url.Values{}
		falAiRepeatedQuery(query, req.Input["endpointId"], "endpoint_id")
		target := strings.TrimRight(e.platformURL, "/") + "/v1/models/pricing"
		if len(query) > 0 {
			target += "?" + query.Encode()
		}
		payload, err := e.call(ctx, auth, secret, target, http.MethodGet, nil, "application/json")
		if err != nil {
			return nil, err
		}
		object, _ := payload.(map[string]any)
		if object == nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "fal.ai returned an invalid pricing payload.")
		}
		prices, _ := object["prices"].([]any)
		if prices == nil {
			prices = []any{}
		}
		return map[string]any{"prices": prices, "hasMore": object["has_more"] == true, "nextCursor": object["next_cursor"]}, nil
	case "fal_ai.estimate_pricing":
		estimateType, err := providers.ProviderInputString(req.Input, "estimateType")
		if err != nil {
			return nil, err
		}
		endpoints, _ := req.Input["endpoints"].(map[string]any)
		if endpoints == nil {
			endpoints = map[string]any{}
		}
		payload, err := e.call(ctx, auth, secret, strings.TrimRight(e.platformURL, "/")+"/v1/models/pricing/estimate", http.MethodPost,
			map[string]any{"estimate_type": estimateType, "endpoints": endpoints}, "application/json")
		if err != nil {
			return nil, err
		}
		return payload, nil
	case "fal_ai.get_jwks":
		return e.call(ctx, auth, secret, strings.TrimRight(e.platformURL, "/")+"/.well-known/jwks.json", http.MethodGet, nil, "application/json")
	case "fal_ai.submit_queue_request":
		modelID, err := providers.ProviderInputString(req.Input, "modelId")
		if err != nil {
			return nil, err
		}
		modelInput, ok := req.Input["input"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "input must be a JSON object.")
		}
		encoded, err := falAiEncodeModelID(modelID)
		if err != nil {
			return nil, err
		}
		target := strings.TrimRight(e.queueURL, "/") + "/" + encoded
		if webhook := providers.ProviderOptionalString(req.Input, "webhookUrl"); webhook != "" {
			target += "?fal_webhook=" + providers.JSEncode(webhook)
		}
		payload, err := e.call(ctx, auth, secret, target, http.MethodPost, modelInput, "application/json")
		if err != nil {
			return nil, err
		}
		object, _ := payload.(map[string]any)
		if object == nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "fal.ai returned an invalid queue submission response.")
		}
		requestID := providers.ProviderOptionalString(object, "request_id")
		statusURL := providers.ProviderOptionalString(object, "status_url")
		responseURL := providers.ProviderOptionalString(object, "response_url")
		cancelURL := providers.ProviderOptionalString(object, "cancel_url")
		if requestID == "" || statusURL == "" || responseURL == "" || cancelURL == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "fal.ai queue submission is missing required URLs.")
		}
		status := providers.ProviderOptionalString(object, "status")
		if status == "" {
			status = "IN_QUEUE"
		}
		return map[string]any{
			"requestId": requestID, "status": status, "queuePosition": object["queue_position"],
			"statusUrl": statusURL, "responseUrl": responseURL, "cancelUrl": cancelURL,
		}, nil
	case "fal_ai.queue_get_status", "fal_ai.queue_get_status_stream", "fal_ai.get_queue_request_result", "fal_ai.cancel_queue_request":
		return e.queueAction(ctx, auth, secret, req)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *falAiExecutor) queueAction(ctx context.Context, auth providers.APIKeyAuth, secret string, req contract.ExecuteRequest) (any, error) {
	field := "statusUrl"
	switch req.ActionID {
	case "fal_ai.get_queue_request_result":
		field = "responseUrl"
	case "fal_ai.cancel_queue_request":
		field = "cancelUrl"
	}
	value, err := providers.ProviderInputString(req.Input, field)
	if err != nil {
		return nil, err
	}
	parsed, err := e.assertQueueURL(value, field)
	if err != nil {
		return nil, err
	}

	method := http.MethodGet
	accept := "application/json"
	if req.ActionID == "fal_ai.cancel_queue_request" {
		method = http.MethodPut
	} else if req.ActionID == "fal_ai.queue_get_status_stream" {
		parsed.Path = strings.TrimRight(parsed.Path, "/") + "/stream"
		accept = "text/event-stream"
	} else if req.ActionID == "fal_ai.queue_get_status" {
		if logs := providers.ProviderStringValue(req.Input["logs"]); logs != "" {
			query := parsed.Query()
			query.Set("logs", logs)
			parsed.RawQuery = query.Encode()
		}
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     parsed.String(),
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue, "accept": accept},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, falAiErrorMessage(raw)), secret)
	}
	if req.ActionID == "fal_ai.queue_get_status_stream" {
		updates := falAiSSEUpdates(string(raw))
		var last map[string]any
		if len(updates) > 0 {
			last, _ = updates[len(updates)-1].(map[string]any)
		}
		return map[string]any{
			"updates": updates,
			"finalStatus": func() any {
				if last == nil {
					return nil
				}
				return last["status"]
			}(),
			"responseUrl": func() any {
				if last == nil {
					return nil
				}
				return last["response_url"]
			}(),
		}, nil
	}
	value2, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "fal.ai returned invalid JSON."), secret)
	}
	object, _ := value2.(map[string]any)
	if object == nil {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "fal.ai returned an invalid queue response."), secret)
	}
	switch req.ActionID {
	case "fal_ai.queue_get_status":
		return map[string]any{
			"status": providers.ProviderOptionalString(object, "status"),
			"responseUrl": func() any {
				if v := providers.ProviderOptionalString(object, "response_url"); v != "" {
					return v
				}
				return nil
			}(),
			"queuePosition": object["queue_position"],
			"logs":          object["logs"],
		}, nil
	case "fal_ai.get_queue_request_result":
		return map[string]any{"status": "COMPLETED", "response": object}, nil
	case "fal_ai.cancel_queue_request":
		return map[string]any{"status": providers.ProviderOptionalString(object, "status")}, nil
	default:
		return object, nil
	}
}

func (e *falAiExecutor) assertQueueURL(value, field string) (*url.URL, error) {
	parsed, err := url.Parse(value)
	if err != nil || parsed.Scheme != e.queueScheme || parsed.Host != e.queueAuthority || parsed.User != nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an %s://%s URL returned by fal.ai.", field, e.queueScheme, e.queueAuthority)
	}
	return parsed, nil
}

func (e *falAiExecutor) call(ctx context.Context, auth providers.APIKeyAuth, secret, target, method string, body any, accept string) (any, error) {
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Body: body,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue, "accept": accept},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, falAiErrorMessage(raw)), secret)
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return map[string]any{}, nil
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "fal.ai returned invalid JSON."), secret)
	}
	return value, nil
}

func falAiQuery(query url.Values, input map[string]any, fields []string) {
	for _, field := range fields {
		if value := providers.ProviderStringValue(input[field]); value != "" {
			query.Set(field, value)
		}
	}
}

func falAiRepeatedQuery(query url.Values, value any, key string) {
	switch typed := value.(type) {
	case []any:
		for _, item := range typed {
			if text := providers.ProviderStringValue(item); text != "" {
				query.Add(key, text)
			}
		}
	case string:
		if typed != "" {
			query.Add(key, typed)
		}
	}
}

func falAiEncodeModelID(modelID string) (string, error) {
	segments := strings.Split(modelID, "/")
	encoded := make([]string, 0, len(segments))
	for _, segment := range segments {
		if segment == "" || segment == "." || segment == ".." {
			return "", contract.Errorf(contract.ErrInvalidInput, "modelId must not contain empty, . or .. path segments.")
		}
		encoded = append(encoded, providers.JSEncode(segment))
	}
	return strings.Join(encoded, "/"), nil
}

func falAiSSEUpdates(text string) []any {
	updates := []any{}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "" {
			continue
		}
		var parsed any
		if err := json.Unmarshal([]byte(data), &parsed); err != nil {
			parsed = map[string]any{"data": data}
		}
		updates = append(updates, parsed)
	}
	return updates
}

func falAiErrorMessage(raw []byte) string {
	object, err := providers.ProviderJSONObject(raw, "")
	if err != nil {
		return strings.TrimSpace(string(raw))
	}
	for _, key := range []string{"detail", "message", "error"} {
		if message := providers.ProviderOptionalString(object, key); message != "" {
			return message
		}
	}
	return ""
}
