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

const metasoAPIBaseURL = "https://metaso.cn/api/v1"

type metasoExecutor struct {
	client              *http.Client
	baseURL             string
	AllowPrivateNetwork bool
}

func NewMetasoExecutor() *metasoExecutor {
	return &metasoExecutor{client: http.DefaultClient, baseURL: metasoAPIBaseURL, AllowPrivateNetwork: providers.AllowPrivateNetwork()}
}

func (e *metasoExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "metaso.search", "metaso.read_webpage", "metaso.create_chat_completion", "metaso.create_chat_completion_stream":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Metaso", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	var path, accept string
	var body map[string]any
	switch req.ActionID {
	case "metaso.search":
		q, err := providers.ProviderInputString(req.Input, "q")
		if err != nil {
			return nil, err
		}
		body = map[string]any{"q": q}
		if scope := providers.ProviderOptionalString(req.Input, "scope"); scope != "" {
			if err := metasoValidateScope(scope); err != nil {
				return nil, err
			}
			body["scope"] = scope
		}
		for _, field := range []string{"includeSummary", "includeRawContent", "conciseSnippet"} {
			if value, ok, err := metasoOptionalBool(req.Input, field); err != nil {
				return nil, err
			} else if ok {
				body[field] = value
			}
		}
		for _, field := range []string{"size", "page"} {
			if value, ok, err := providers.ProviderOptionalInt(req.Input, field); err != nil {
				return nil, err
			} else if ok {
				if value < 1 {
					return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", field)
				}
				body[field] = value
			}
		}
		path, accept = "/search", "application/json"

	case "metaso.read_webpage":
		format, err := providers.ProviderInputString(req.Input, "format")
		if err != nil {
			return nil, err
		}
		if format != "markdown" && format != "json" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "format must be markdown or json.")
		}
		pageURL, err := providers.ProviderInputString(req.Input, "url")
		if err != nil {
			return nil, err
		}
		parsed, err := url.Parse(pageURL)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" || parsed.User != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "url must be a public http(s) URL.")
		}
		if !e.AllowPrivateNetwork {
			if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "url must be a public http(s) URL.")
			}
		}
		body = map[string]any{"url": parsed.String(), "format": format}
		path = "/reader"
		if format == "markdown" {
			accept = "text/plain"
		} else {
			accept = "application/json"
		}

	default:
		stream := req.ActionID == "metaso.create_chat_completion_stream"
		if value, ok, err := metasoOptionalBool(req.Input, "stream"); err != nil {
			return nil, err
		} else if ok && value != stream {
			return nil, contract.Errorf(contract.ErrInvalidInput, "stream=%t is not supported by this action.", stream)
		}
		messages, err := metasoMessages(req.Input)
		if err != nil {
			return nil, err
		}
		body = map[string]any{"messages": messages, "stream": stream}
		if model := providers.ProviderOptionalString(req.Input, "model"); model != "" {
			body["model"] = model
		}
		if scope := providers.ProviderOptionalString(req.Input, "scope"); scope != "" {
			if err := metasoValidateScope(scope); err != nil {
				return nil, err
			}
			body["scope"] = scope
		}
		if value, ok, err := metasoOptionalBool(req.Input, "conciseSnippet"); err != nil {
			return nil, err
		} else if ok {
			body["conciseSnippet"] = value
		}
		path = "/chat/completions"
		if stream {
			accept = "text/event-stream"
		} else {
			accept = "application/json"
		}
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     strings.TrimRight(e.baseURL, "/") + path,
		Body:    body,
		Headers: map[string]string{"Authorization": auth.HeaderValue, "Accept": accept},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if err := metasoCheckError(raw, status); err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	if req.ActionID == "metaso.read_webpage" && accept == "text/plain" {
		return string(raw), nil
	}
	if req.ActionID == "metaso.create_chat_completion_stream" {
		chunks := metasoParseStream(raw)
		combined := ""
		for _, chunk := range chunks {
			choices, _ := chunk["choices"].([]any)
			for _, choice := range choices {
				object, ok := choice.(map[string]any)
				if !ok {
					continue
				}
				delta, ok := object["delta"].(map[string]any)
				if !ok {
					continue
				}
				if text, ok := delta["content"].(string); ok {
					combined += text
				}
			}
		}
		var finalChunk any
		if len(chunks) > 0 {
			finalChunk = chunks[len(chunks)-1]
		}
		return map[string]any{"chunks": chunks, "finalChunk": finalChunk, "combinedContent": combined}, nil
	}
	payload, err := providers.ProviderJSONObject(raw, "Metaso")
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	return payload, nil
}

func metasoCheckError(raw []byte, status int) error {
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err == nil {
		if code, ok := payload["errCode"].(float64); ok && code != 0 {
			message := metasoMessage(payload)
			if message == "" {
				message = "Metaso request failed."
			}
			if code == 2005 {
				return providers.ProviderStatusError(http.StatusUnauthorized, message)
			}
			return providers.ProviderStatusError(status, message)
		}
	}
	if status < 200 || status >= 300 {
		return providers.ProviderStatusError(status, metasoMessage(payload))
	}
	return nil
}

func metasoMessage(payload map[string]any) string {
	for _, key := range []string{"errMsg", "message"} {
		if text, ok := payload[key].(string); ok && strings.TrimSpace(text) != "" {
			return text
		}
	}
	return ""
}

func metasoValidateScope(scope string) error {
	switch scope {
	case "webpage", "document", "paper", "scholar", "image", "video", "podcast":
		return nil
	default:
		return contract.Errorf(contract.ErrInvalidInput, "scope is invalid.")
	}
}

func metasoMessages(input map[string]any) ([]any, error) {
	if raw, ok := input["messages"].([]any); ok && len(raw) > 0 {
		out := make([]any, 0, len(raw))
		for index, item := range raw {
			object, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "messages[%d] must be an object.", index)
			}
			role, err := providers.ProviderInputString(object, "role")
			if err != nil || (role != "system" && role != "user" && role != "assistant") {
				return nil, contract.Errorf(contract.ErrInvalidInput, "messages[%d].role is invalid.", index)
			}
			content, err := providers.ProviderInputString(object, "content")
			if err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "messages[%d].content is required.", index)
			}
			out = append(out, map[string]any{"role": role, "content": content})
		}
		return out, nil
	}
	if message := providers.ProviderOptionalString(input, "message"); message != "" {
		return []any{map[string]any{"role": "user", "content": message}}, nil
	}
	return nil, contract.Errorf(contract.ErrInvalidInput, "messages or message is required.")
}

func metasoParseStream(raw []byte) []map[string]any {
	chunks := []map[string]any{}
	dataLines := []string{}
	flush := func() {
		if len(dataLines) == 0 {
			return
		}
		text := strings.Join(dataLines, "\n")
		dataLines = nil
		if payload := metasoParseChunk(text); payload != nil {
			chunks = append(chunks, payload)
		}
	}
	for _, line := range strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n") {
		switch {
		case line == "":
			flush()
		case strings.HasPrefix(line, ":"):
			continue
		case line == "[DONE]" || strings.HasPrefix(line, "{"):
			if payload := metasoParseChunk(line); payload != nil {
				chunks = append(chunks, payload)
			}
		default:
			name, value, _ := strings.Cut(line, ":")
			if name == "data" {
				dataLines = append(dataLines, strings.TrimPrefix(value, " "))
			}
		}
	}
	flush()
	return chunks
}

func metasoParseChunk(text string) map[string]any {
	if text == "" || text == "[DONE]" {
		return nil
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(text), &payload); err != nil {
		return nil
	}
	return payload
}

func metasoOptionalBool(input map[string]any, name string) (bool, bool, error) {
	switch value := input[name].(type) {
	case nil:
		return false, false, nil
	case bool:
		return value, true, nil
	default:
		return false, false, contract.Errorf(contract.ErrInvalidInput, "%s must be a boolean.", name)
	}
}
