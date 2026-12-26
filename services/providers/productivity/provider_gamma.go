package productivity

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const gammaBaseURL = "https://public-api.gamma.app"

type gammaExecutor struct {
	client  *http.Client
	baseURL string
}

func NewGammaExecutor() *gammaExecutor {
	return &gammaExecutor{client: http.DefaultClient, baseURL: gammaBaseURL}
}

func (e *gammaExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	apiKey, err := providers.ResolveAPIKey(req.Credentials, "Gamma", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}
	headers := map[string]string{
		"accept":       "application/json",
		"content-type": "application/json",
		"x-api-key":    apiKey.HeaderValue,
	}

	switch req.ActionID {
	case "gamma.create_generation", "gamma.create_generation_and_wait":
		body, err := gammaCreateBody(req.Input)
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, headers, http.MethodPost, "/v1.0/generations", nil, body)
		if err != nil {
			return nil, err
		}
		generation, err := gammaNormalizeGeneration(payload)
		if err != nil {
			return nil, err
		}
		if req.ActionID == "gamma.create_generation" {
			return map[string]any{"generation": generation}, nil
		}
		return e.wait(ctx, headers, generation, req.Input)
	case "gamma.get_generation":
		generationID, err := providers.ProviderInputString(req.Input, "generationId")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, headers, http.MethodGet, "/v1.0/generations/"+providers.JSEncode(generationID), nil, nil)
		if err != nil {
			return nil, err
		}
		generation, err := gammaNormalizeGeneration(payload)
		if err != nil {
			return nil, err
		}
		return map[string]any{"generation": generation}, nil
	case "gamma.wait_for_generation":
		generationID, err := providers.ProviderInputString(req.Input, "generationId")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, headers, http.MethodGet, "/v1.0/generations/"+providers.JSEncode(generationID), nil, nil)
		if err != nil {
			return nil, err
		}
		generation, err := gammaNormalizeGeneration(payload)
		if err != nil {
			return nil, err
		}
		return e.wait(ctx, headers, generation, req.Input)
	case "gamma.create_generation_from_template", "gamma.create_generation_from_template_and_wait":
		prompt, err := providers.ProviderInputString(req.Input, "prompt")
		if err != nil {
			return nil, err
		}
		gammaID, err := providers.ProviderInputString(req.Input, "gammaId")
		if err != nil {
			return nil, err
		}
		body := gammaCompact(map[string]any{
			"prompt":         prompt,
			"gammaId":        gammaID,
			"themeId":        req.Input["themeId"],
			"imageOptions":   req.Input["imageOptions"],
			"sharingOptions": req.Input["sharingOptions"],
			"folderIds":      req.Input["folderIds"],
			"exportAs":       req.Input["exportAs"],
		})
		if err := gammaEnum(req.Input, "exportAs", "pdf", "pptx", "png"); err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, headers, http.MethodPost, "/v1.0/generations/from-template", nil, body)
		if err != nil {
			return nil, err
		}
		generation, err := gammaNormalizeGeneration(payload)
		if err != nil {
			return nil, err
		}
		if req.ActionID == "gamma.create_generation_from_template" {
			return map[string]any{"generation": generation}, nil
		}
		return e.wait(ctx, headers, generation, req.Input)
	case "gamma.list_themes", "gamma.list_folders":
		query := url.Values{}
		if v := providers.ProviderOptionalString(req.Input, "query"); v != "" {
			query.Set("query", v)
		}
		if v, ok, err := providers.ProviderOptionalInt(req.Input, "limit"); err != nil {
			return nil, err
		} else if ok {
			query.Set("limit", strconv.Itoa(v))
		}
		if v := providers.ProviderOptionalString(req.Input, "after"); v != "" {
			query.Set("after", v)
		}
		path := "/v1.0/folders"
		key := "folders"
		if req.ActionID == "gamma.list_themes" {
			path, key = "/v1.0/themes", "themes"
		}
		payload, err := e.request(ctx, headers, http.MethodGet, path, query, nil)
		if err != nil {
			return nil, err
		}
		object, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "Gamma returned a malformed list response.")
		}
		items, ok := object["data"].([]any)
		if !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "Gamma returned a malformed list response.")
		}
		normalized := make([]any, 0, len(items))
		for _, item := range items {
			entry, ok := item.(map[string]any)
			if !ok {
				return nil, providers.ProviderStatusError(http.StatusBadGateway, "Gamma returned a malformed list item.")
			}
			if key == "themes" {
				normalized = append(normalized, map[string]any{
					"id":            gammaString(entry, "id"),
					"name":          gammaString(entry, "name"),
					"type":          gammaString(entry, "type"),
					"toneKeywords":  gammaStringList(entry["toneKeywords"]),
					"colorKeywords": gammaStringList(entry["colorKeywords"]),
				})
			} else {
				normalized = append(normalized, map[string]any{"id": gammaString(entry, "id"), "name": gammaString(entry, "name")})
			}
		}
		pageInfo := map[string]any{"hasMore": object["hasMore"] == true, "nextCursor": nil}
		if cursor, ok := object["nextCursor"].(string); ok && cursor != "" {
			pageInfo["nextCursor"] = cursor
		}
		return map[string]any{key: normalized, "pageInfo": pageInfo}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %q is not supported by gamma.", req.ActionID)
	}
}

func (e *gammaExecutor) request(ctx context.Context, headers map[string]string, method, path string, query url.Values, body any) (any, error) {
	requestURL := e.baseURL + path
	if len(query) > 0 {
		requestURL += "?" + query.Encode()
	}
	secret := headers["x-api-key"]
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{Method: method, URL: requestURL, Headers: headers, Body: body})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, decodeErr := providers.ProviderJSONValue(raw)
	if decodeErr != nil {
		return nil, providers.ProviderRedactError(decodeErr, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(gammaError(status, payload, raw), secret)
	}
	if payload == nil {
		return map[string]any{}, nil
	}
	return payload, nil
}

func (e *gammaExecutor) wait(ctx context.Context, headers map[string]string, generation map[string]any, input map[string]any) (any, error) {
	timeoutMs := gammaMilliseconds(input["timeoutSeconds"], 120000)
	pollMs := gammaMilliseconds(input["pollIntervalSeconds"], 5000)
	started := time.Now()
	if gammaTerminal(generation["status"]) {
		return map[string]any{"generation": generation, "timedOut": false}, nil
	}
	if timeoutMs <= 0 {
		return map[string]any{"generation": generation, "timedOut": true}, nil
	}
	for {
		remaining := timeoutMs - time.Since(started).Milliseconds()
		if remaining <= 0 {
			return map[string]any{"generation": generation, "timedOut": true}, nil
		}
		sleepMs := pollMs
		if sleepMs > remaining {
			sleepMs = remaining
		}
		if sleepMs > 0 {
			select {
			case <-ctx.Done():
				return nil, providers.ProviderStatusError(http.StatusBadGateway, "Gamma wait cancelled.")
			case <-time.After(time.Duration(sleepMs) * time.Millisecond):
			}
		}
		remaining = timeoutMs - time.Since(started).Milliseconds()
		if remaining <= 0 {
			return map[string]any{"generation": generation, "timedOut": true}, nil
		}
		id := gammaString(generation, "generationId")
		payload, err := e.request(ctx, headers, http.MethodGet, "/v1.0/generations/"+providers.JSEncode(id), nil, nil)
		if err != nil {
			return nil, err
		}
		generation, err = gammaNormalizeGeneration(payload)
		if err != nil {
			return nil, err
		}
		if gammaTerminal(generation["status"]) {
			return map[string]any{"generation": generation, "timedOut": false}, nil
		}
	}
}

func gammaCreateBody(input map[string]any) (map[string]any, error) {
	inputText, err := providers.ProviderInputString(input, "inputText")
	if err != nil {
		return nil, err
	}
	textMode, err := providers.ProviderInputString(input, "textMode")
	if err != nil {
		return nil, err
	}
	if err := gammaEnum(input, "textMode", "generate", "condense", "preserve"); err != nil {
		return nil, err
	}
	if err := gammaEnum(input, "format", "presentation", "document", "social", "webpage"); err != nil {
		return nil, err
	}
	if err := gammaEnum(input, "cardSplit", "auto", "inputTextBreaks"); err != nil {
		return nil, err
	}
	if err := gammaEnum(input, "exportAs", "pdf", "pptx", "png"); err != nil {
		return nil, err
	}
	body := gammaCompact(map[string]any{
		"inputText":              inputText,
		"additionalInstructions": input["additionalInstructions"],
		"textMode":               textMode,
		"format":                 input["format"],
		"numCards":               input["numCards"],
		"cardSplit":              input["cardSplit"],
		"themeId":                input["themeId"],
		"textOptions":            input["textOptions"],
		"imageOptions":           input["imageOptions"],
		"cardOptions":            input["cardOptions"],
		"sharingOptions":         input["sharingOptions"],
		"folderIds":              input["folderIds"],
		"exportAs":               input["exportAs"],
	})
	return body, nil
}

func gammaCompact(fields map[string]any) map[string]any {
	out := make(map[string]any, len(fields))
	for key, value := range fields {
		if value == nil || value == "" {
			continue
		}
		out[key] = value
	}
	return out
}

func gammaEnum(input map[string]any, field string, allowed ...string) error {
	value, _ := input[field].(string)
	if value == "" {
		return nil
	}
	for _, candidate := range allowed {
		if value == candidate {
			return nil
		}
	}
	return contract.Errorf(contract.ErrInvalidInput, "%s must be one of %s.", field, strings.Join(allowed, ", "))
}

func gammaString(object map[string]any, key string) string {
	text, _ := object[key].(string)
	return strings.TrimSpace(text)
}

func gammaStringList(value any) []any {
	items, _ := value.([]any)
	out := make([]any, 0, len(items))
	for _, item := range items {
		out = append(out, providers.ProviderStringValue(item))
	}
	return out
}

func gammaNormalizeGeneration(payload any) (map[string]any, error) {
	object, ok := payload.(map[string]any)
	if !ok {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "Gamma returned a malformed generation response.")
	}
	id := gammaString(object, "generationId")
	if id == "" {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "Gamma generation response is missing generationId.")
	}
	out := map[string]any{"generationId": id}
	for _, key := range []string{"status", "gammaId", "gammaUrl", "exportUrl", "warnings"} {
		if text, ok := object[key].(string); ok && text != "" {
			out[key] = text
		}
	}
	if genError, ok := object["error"].(map[string]any); ok {
		message, _ := genError["message"].(string)
		statusCode, hasStatus := genError["statusCode"].(float64)
		if message != "" && hasStatus {
			out["error"] = map[string]any{"message": message, "statusCode": statusCode}
		}
	}
	if credits, ok := object["credits"].(map[string]any); ok {
		deducted, hasDeducted := credits["deducted"].(float64)
		remaining, hasRemaining := credits["remaining"].(float64)
		if hasDeducted && hasRemaining {
			out["credits"] = map[string]any{"deducted": deducted, "remaining": remaining}
		}
	}
	return out, nil
}

func gammaTerminal(status any) bool {
	text, _ := status.(string)
	return text == "completed" || text == "failed"
}

func gammaMilliseconds(value any, fallback int64) int64 {
	seconds, ok := value.(float64)
	if !ok {
		return fallback
	}
	return max(0, int64(seconds*1000))
}

func gammaError(status int, payload any, raw []byte) error {
	message := "Gamma request failed"
	switch typed := payload.(type) {
	case map[string]any:
		for _, key := range []string{"message", "error"} {
			if text, ok := typed[key].(string); ok && strings.TrimSpace(text) != "" {
				message = strings.TrimSpace(text)
			}
		}
	case string:
		if strings.TrimSpace(typed) != "" {
			message = strings.TrimSpace(typed)
		}
	}
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusUnprocessableEntity {
		return providers.ProviderStatusError(http.StatusBadRequest, message)
	}
	if status >= 500 || status == http.StatusUnauthorized || status == http.StatusForbidden {
		return providers.ProviderStatusError(http.StatusBadGateway, message)
	}
	return providers.ProviderStatusError(status, message)
}
