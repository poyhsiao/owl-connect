package marketing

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
	builderIoContentAPIBaseURL = "https://cdn.builder.io"
	builderIoWriteAPIBaseURL   = "https://builder.io"
)

// builderIoExecutor implements the Builder.io content read and write actions.
type builderIoExecutor struct {
	client *http.Client
	// contentBaseURL and writeBaseURL override the official origins; tests set them.
	contentBaseURL string
	writeBaseURL   string
}

func NewBuilderIoExecutor() *builderIoExecutor {
	return &builderIoExecutor{
		client:         http.DefaultClient,
		contentBaseURL: builderIoContentAPIBaseURL,
		writeBaseURL:   builderIoWriteAPIBaseURL,
	}
}

func (e *builderIoExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Builder.io", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	input := req.Input

	switch req.ActionID {
	case "builder_io.list_content":
		return e.listContent(ctx, auth, secret, input)
	case "builder_io.get_content":
		return e.getContent(ctx, auth, secret, input)
	case "builder_io.create_content":
		return e.createContent(ctx, auth, secret, input)
	case "builder_io.update_content":
		return e.updateContent(ctx, auth, secret, input)
	case "builder_io.delete_content":
		return e.deleteContent(ctx, auth, secret, input)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *builderIoExecutor) listContent(ctx context.Context, auth providers.APIKeyAuth, secret string, input map[string]any) (any, error) {
	model, err := providers.ProviderInputString(input, "model")
	if err != nil {
		return nil, err
	}
	publicKey := builderIoPublicKey(secret, input)
	target := e.contentURL(model)
	builderIoSetParam(target, "apiKey", publicKey)
	if limit, ok, err := providers.ProviderOptionalInt(input, "limit"); err != nil {
		return nil, err
	} else if ok {
		builderIoSetParam(target, "limit", strconv.Itoa(limit))
	}
	if offset, ok, err := providers.ProviderOptionalInt(input, "offset"); err != nil {
		return nil, err
	} else if ok {
		builderIoSetParam(target, "offset", strconv.Itoa(offset))
	}
	if includeRefs, ok := input["includeRefs"].(bool); ok {
		builderIoSetParam(target, "includeRefs", strconv.FormatBool(includeRefs))
	}
	if noTargeting, ok := input["noTargeting"].(bool); ok {
		builderIoSetParam(target, "noTargeting", strconv.FormatBool(noTargeting))
	}
	for _, name := range []string{"query", "userAttributes", "options", "sort"} {
		if value, ok := input[name].(map[string]any); ok {
			builderIoSetJSONParam(target, name, value)
		}
	}

	payload, err := e.request(ctx, auth, http.MethodGet, target.String(), nil)
	if err != nil {
		return nil, err
	}
	results, err := builderIoExtractContentArray(payload)
	if err != nil {
		return nil, err
	}
	normalized := make([]any, 0, len(results))
	for _, content := range results {
		normalized = append(normalized, builderIoNormalizeContent(content))
	}
	raw, _ := payload.(map[string]any)
	if raw == nil {
		raw = map[string]any{}
	}

	return map[string]any{"results": normalized, "count": len(normalized), "raw": raw}, nil
}

func (e *builderIoExecutor) getContent(ctx context.Context, auth providers.APIKeyAuth, secret string, input map[string]any) (any, error) {
	model, err := providers.ProviderInputString(input, "model")
	if err != nil {
		return nil, err
	}
	id, err := providers.ProviderInputString(input, "id")
	if err != nil {
		return nil, err
	}
	publicKey := builderIoPublicKey(secret, input)
	target := e.contentURL(model)
	builderIoSetParam(target, "apiKey", publicKey)
	builderIoSetJSONParam(target, "query", map[string]any{"id": id})
	builderIoSetJSONParam(target, "userAttributes", builderIoOptionalObject(input["userAttributes"]))
	builderIoSetJSONParam(target, "options", builderIoOptionalObject(input["options"]))
	if includeRefs, ok := input["includeRefs"].(bool); ok {
		builderIoSetParam(target, "includeRefs", strconv.FormatBool(includeRefs))
	}
	if noTargeting, ok := input["noTargeting"].(bool); ok {
		builderIoSetParam(target, "noTargeting", strconv.FormatBool(noTargeting))
	}
	builderIoSetParam(target, "limit", "1")

	payload, err := e.request(ctx, auth, http.MethodGet, target.String(), nil)
	if err != nil {
		return nil, err
	}
	content, err := builderIoExtractSingleContent(payload)
	if err != nil {
		return nil, err
	}

	return map[string]any{"content": builderIoNormalizeContent(content)}, nil
}

func (e *builderIoExecutor) createContent(ctx context.Context, auth providers.APIKeyAuth, secret string, input map[string]any) (any, error) {
	model, err := providers.ProviderInputString(input, "model")
	if err != nil {
		return nil, err
	}
	target := e.writeURL(model, "")
	payload, err := e.request(ctx, auth, http.MethodPost, target, builderIoWriteBody(input))
	if err != nil {
		return nil, err
	}
	content, err := builderIoExtractSingleContent(payload)
	if err != nil {
		return nil, err
	}

	return map[string]any{"content": builderIoNormalizeContent(content)}, nil
}

func (e *builderIoExecutor) updateContent(ctx context.Context, auth providers.APIKeyAuth, secret string, input map[string]any) (any, error) {
	model, err := providers.ProviderInputString(input, "model")
	if err != nil {
		return nil, err
	}
	id, err := providers.ProviderInputString(input, "id")
	if err != nil {
		return nil, err
	}
	payload, err := e.request(ctx, auth, http.MethodPatch, e.writeURL(model, id), builderIoWriteBody(input))
	if err != nil {
		return nil, err
	}
	content, err := builderIoExtractSingleContent(payload)
	if err != nil {
		return nil, err
	}

	return map[string]any{"content": builderIoNormalizeContent(content)}, nil
}

func (e *builderIoExecutor) deleteContent(ctx context.Context, auth providers.APIKeyAuth, secret string, input map[string]any) (any, error) {
	model, err := providers.ProviderInputString(input, "model")
	if err != nil {
		return nil, err
	}
	id, err := providers.ProviderInputString(input, "id")
	if err != nil {
		return nil, err
	}
	payload, err := e.request(ctx, auth, http.MethodDelete, e.writeURL(model, id), nil)
	if err != nil {
		return nil, err
	}
	raw, _ := payload.(map[string]any)
	if raw == nil {
		raw = map[string]any{}
	}

	return map[string]any{"id": id, "deleted": true, "raw": raw}, nil
}

func (e *builderIoExecutor) contentURL(model string) *url.URL {
	target, err := url.Parse(strings.TrimRight(e.contentBaseURL, "/") + "/api/v3/content/" + url.PathEscape(model))
	if err != nil {
		return &url.URL{}
	}

	return target
}

func (e *builderIoExecutor) writeURL(model, id string) string {
	path := "/api/v1/write/" + url.PathEscape(model)
	if id != "" {
		path += "/" + url.PathEscape(id)
	}

	return strings.TrimRight(e.writeBaseURL, "/") + path
}

func (e *builderIoExecutor) request(ctx context.Context, auth providers.APIKeyAuth, method, target string, body any) (any, error) {
	headers := map[string]string{"accept": "application/json", auth.HeaderName: auth.HeaderValue}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, auth.HeaderValue)
	}
	payload := builderIoPayload(raw)
	if status < 200 || status >= 300 {
		return nil, builderIoStatusError(status, payload)
	}

	return payload, nil
}

func builderIoPayload(raw []byte) any {
	if len(strings.TrimSpace(string(raw))) == 0 {
		return map[string]any{}
	}
	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return map[string]any{"message": string(raw)}
	}

	return payload
}

func builderIoStatusError(status int, payload any) error {
	message := builderIoMessage(payload)
	if message == "" {
		message = "Builder.io API request failed."
	}
	switch status {
	case http.StatusUnauthorized, http.StatusForbidden:
		return providers.ProviderStatusError(http.StatusForbidden, message)
	case http.StatusBadRequest, http.StatusNotFound, http.StatusUnprocessableEntity:
		return providers.ProviderStatusError(http.StatusBadRequest, message)
	case http.StatusTooManyRequests:
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	default:
		return providers.ProviderStatusError(status, message)
	}
}

func builderIoMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, name := range []string{"message", "error", "errorMessage"} {
		if text, ok := record[name].(string); ok && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text)
		}
	}
	if errors, ok := record["errors"].([]any); ok && len(errors) > 0 {
		if first, ok := errors[0].(map[string]any); ok {
			if text, ok := first["message"].(string); ok {
				return strings.TrimSpace(text)
			}
		}
	}

	return ""
}

func builderIoPublicKey(apiKey string, input map[string]any) string {
	if publicKey := providers.ProviderOptionalString(input, "publicKey"); publicKey != "" {
		return publicKey
	}

	return apiKey
}

func builderIoWriteBody(input map[string]any) map[string]any {
	body := map[string]any{}
	if name := providers.ProviderOptionalString(input, "name"); name != "" {
		body["name"] = name
	}
	if data, ok := input["data"].(map[string]any); ok {
		body["data"] = data
	}
	if published := providers.ProviderOptionalString(input, "published"); published != "" {
		body["published"] = published
	}
	if query, ok := input["query"].(map[string]any); ok {
		body["query"] = query
	}

	return body
}

func builderIoSetParam(target *url.URL, name, value string) {
	query := target.Query()
	query.Set(name, value)
	target.RawQuery = query.Encode()
}

func builderIoSetJSONParam(target *url.URL, name string, value map[string]any) {
	if value == nil {
		return
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return
	}
	builderIoSetParam(target, name, string(encoded))
}

func builderIoOptionalObject(value any) map[string]any {
	record, _ := value.(map[string]any)

	return record
}

func builderIoExtractContentArray(payload any) ([]map[string]any, error) {
	object, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Builder.io returned a non-object response")
	}
	entries, hasEntries := object["results"].([]any)
	if !hasEntries {
		entries, hasEntries = object["data"].([]any)
	}
	if hasEntries {
		out := make([]map[string]any, 0, len(entries))
		for _, entry := range entries {
			content, err := builderIoContentObject(entry)
			if err != nil {
				return nil, err
			}
			out = append(out, content)
		}

		return out, nil
	}
	content, err := builderIoContentObject(object)
	if err != nil {
		return nil, err
	}

	return []map[string]any{content}, nil
}

func builderIoExtractSingleContent(payload any) (map[string]any, error) {
	object, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Builder.io returned a non-object response")
	}
	if result, ok := object["result"].(map[string]any); ok {
		return result, nil
	}
	if results, ok := object["results"].([]any); ok && len(results) > 0 {
		return builderIoContentObject(results[0])
	}
	for _, name := range []string{"id", "_id", "name", "modelId", "published"} {
		if text, ok := object[name].(string); ok && strings.TrimSpace(text) != "" {
			return object, nil
		}
	}
	if data, ok := object["data"].(map[string]any); ok {
		return data, nil
	}

	return object, nil
}

func builderIoContentObject(value any) (map[string]any, error) {
	object, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Builder.io returned an invalid content entry")
	}

	return object, nil
}

func builderIoNormalizeContent(content map[string]any) map[string]any {
	id := ""
	for _, name := range []string{"id", "_id"} {
		if text, ok := content[name].(string); ok && strings.TrimSpace(text) != "" {
			id = strings.TrimSpace(text)
			break
		}
	}
	data, ok := content["data"].(map[string]any)
	if !ok {
		data = map[string]any{}
	}
	normalized := map[string]any{"id": id, "data": data, "raw": content}
	for field, name := range map[string]string{"name": "name", "modelId": "modelId", "published": "published"} {
		if text, ok := content[name].(string); ok && strings.TrimSpace(text) != "" {
			normalized[field] = strings.TrimSpace(text)
		}
	}

	return normalized
}
