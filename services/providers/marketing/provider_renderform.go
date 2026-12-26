package marketing

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	renderformBaseURL    = "https://get.renderform.io"
	renderformOpenAPIURL = "https://api.renderform.io"
)

type renderformExecutor struct {
	client      *http.Client
	baseURL     string
	openAPIBase string
}

func NewRenderformExecutor() *renderformExecutor {
	return &renderformExecutor{client: http.DefaultClient, baseURL: renderformBaseURL, openAPIBase: renderformOpenAPIURL}
}

func (e *renderformExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "RenderForm", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	headers := map[string]string{auth.HeaderName: auth.HeaderValue}

	var target, method string
	var query url.Values
	var body any
	switch req.ActionID {
	case "renderform.get_usage":
		target, method = e.baseURL+"/api/v1/usage", http.MethodGet
	case "renderform.list_templates":
		target, method = e.baseURL+"/api/v2/my-templates", http.MethodGet
		query = url.Values{}
		providers.SetQueryString(query, "name", providers.ProviderOptionalString(input, "name"))
		if err := renderformSetQueryInt(query, input, "page"); err != nil {
			return nil, err
		}
		if err := renderformSetQueryInt(query, input, "size"); err != nil {
			return nil, err
		}
		providers.SetQueryString(query, "sourceTemplateId", providers.ProviderOptionalString(input, "sourceTemplateId"))
		if tags, ok, err := providers.OptionalStringSlice(input, "tags"); err != nil {
			return nil, err
		} else if ok && len(tags) > 0 {
			query.Set("tags", strings.Join(tags, ","))
		}
	case "renderform.get_template":
		id, err := providers.ProviderInputString(input, "templateId")
		if err != nil {
			return nil, err
		}
		target, method = e.baseURL+"/api/v2/my-templates/"+providers.JSEncode(id), http.MethodGet
	case "renderform.render_image":
		template, err := providers.ProviderInputString(input, "template")
		if err != nil {
			return nil, err
		}
		body = map[string]any{"template": template}
		for field, key := range map[string]string{"fileName": "fileName", "webhookUrl": "webhookUrl", "version": "version"} {
			if text := providers.ProviderOptionalString(input, field); text != "" {
				body.(map[string]any)[key] = text
			}
		}
		for _, field := range []string{"width", "height", "waitTime"} {
			if value, ok, err := providers.ProviderOptionalInt(input, field); err != nil {
				return nil, err
			} else if ok {
				body.(map[string]any)[field] = value
			}
		}
		for _, field := range []string{"data", "metadata"} {
			if object, ok := input[field].(map[string]any); ok {
				body.(map[string]any)[field] = object
			}
		}
		target, method = e.baseURL+"/api/v2/render", http.MethodPost
	case "renderform.list_results":
		target, method = e.baseURL+"/api/v2/results", http.MethodGet
		query = url.Values{}
		if err := renderformSetQueryInt(query, input, "page"); err != nil {
			return nil, err
		}
		if err := renderformSetQueryInt(query, input, "size"); err != nil {
			return nil, err
		}
		providers.SetQueryString(query, "batch", providers.ProviderOptionalString(input, "batch"))
		providers.SetQueryString(query, "template", providers.ProviderOptionalString(input, "template"))
	case "renderform.take_screenshot":
		pageURL, err := providers.ProviderInputString(input, "url")
		if err != nil {
			return nil, err
		}
		width, okWidth, err := providers.ProviderOptionalInt(input, "width")
		if err != nil || !okWidth {
			return nil, contract.Errorf(contract.ErrInvalidInput, "width must be an integer.")
		}
		height, okHeight, err := providers.ProviderOptionalInt(input, "height")
		if err != nil || !okHeight {
			return nil, contract.Errorf(contract.ErrInvalidInput, "height must be an integer.")
		}
		body = map[string]any{"url": pageURL, "width": width, "height": height}
		if wait, ok, err := providers.ProviderOptionalInt(input, "waitTime"); err != nil {
			return nil, err
		} else if ok {
			body.(map[string]any)["waitTime"] = wait
		}
		target, method = e.openAPIBase+"/api/v1/screenshots", http.MethodPost
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if len(query) > 0 {
		target += "?" + query.Encode()
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, _ := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(renderformStatusError(status, payload), secret)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		if req.ActionID == "renderform.list_templates" && payload == nil {
			return map[string]any{"templates": []any{}}, nil
		}
		return nil, contract.Errorf(contract.ErrProviderRequest, "RenderForm response was not an object.")
	}
	switch req.ActionID {
	case "renderform.get_usage":
		usage := renderformRecord(record["credits"])
		usage["identifier"] = renderformNullableString(record["identifier"])
		usage["uploads"] = renderformRecord(record["uploads"])
		usage["plan"] = record["plan"]
		usage["raw"] = record
		return map[string]any{"usage": usage}, nil
	case "renderform.get_template":
		return map[string]any{"template": renderformNormalizeItem(record)}, nil
	case "renderform.list_templates":
		items := renderformItems(record["items"])
		return map[string]any{
			"templates": items, "page": renderformIntDefault(record["number"], 0),
			"size":       renderformIntDefault(record["size"], len(items)),
			"totalPages": record["totalPages"], "totalElements": record["totalElements"],
			"numberOfElements": renderformIntDefault(record["numberOfElements"], len(items)),
			"first":            renderformBoolDefault(record["first"], true),
			"last":             renderformBoolDefault(record["last"], true),
			"empty":            renderformBoolDefault(record["empty"], len(items) == 0),
			"raw":              record,
		}, nil
	case "renderform.list_results":
		items := renderformItems(record["content"])
		return map[string]any{
			"results": items, "page": renderformIntDefault(record["number"], 0),
			"size":       renderformIntDefault(record["size"], len(items)),
			"totalPages": record["totalPages"], "totalElements": record["totalElements"],
			"numberOfElements": record["numberOfElements"],
			"first":            renderformBoolDefault(record["first"], true),
			"last":             renderformBoolDefault(record["last"], true),
			"empty":            renderformBoolDefault(record["empty"], len(items) == 0),
			"raw":              record,
		}, nil
	default:
		requestID, _ := record["requestId"].(string)
		if requestID == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "RenderForm response did not include requestId.")
		}
		href, _ := record["href"].(string)
		if href == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "RenderForm response did not include href.")
		}
		return map[string]any{
			"requestId": requestID, "href": href,
			"request": renderformRecord(record["request"]),
		}, nil
	}
}

func renderformSetQueryInt(query url.Values, input map[string]any, name string) error {
	value, ok, err := providers.ProviderOptionalInt(input, name)
	if err != nil {
		return err
	}
	if ok {
		query.Set(name, strconv.Itoa(value))
	}

	return nil
}

func renderformStatusError(status int, payload any) error {
	message := ""
	if object, ok := payload.(map[string]any); ok {
		if text, ok := object["msg"].(string); ok {
			message = text
		}
		if message == "" {
			if text, ok := object["error"].(string); ok {
				message = text
			}
		}
	}
	if message == "" {
		message = "RenderForm request failed with HTTP " + strconv.Itoa(status)
	}
	if status == http.StatusTooManyRequests || status == http.StatusPaymentRequired {
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	if status >= 500 {
		return providers.ProviderStatusError(http.StatusBadGateway, message)
	}

	return providers.ProviderStatusError(status, message)
}

func renderformRecord(value any) map[string]any {
	object, _ := value.(map[string]any)
	if object == nil {
		return map[string]any{}
	}

	return object
}

func renderformItems(value any) []any {
	items, ok := value.([]any)
	if !ok {
		return []any{}
	}
	out := make([]any, 0, len(items))
	for _, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			continue
		}
		normalized := renderformNormalizeItem(record)
		out = append(out, normalized)
	}

	return out
}

func renderformNormalizeItem(record map[string]any) map[string]any {
	out := map[string]any{"raw": record}
	for _, key := range []string{"identifier", "name", "preview", "href", "fileName", "createdAt", "deletedAt", "templateName", "templateIdentifier", "outputFormat", "outputExtension"} {
		out[key] = renderformNullableString(record[key])
	}
	for _, key := range []string{"width", "height"} {
		out[key] = record[key]
	}
	tags := make([]string, 0)
	if items, ok := record["tags"].([]any); ok {
		for _, item := range items {
			if text, ok := item.(string); ok {
				tags = append(tags, text)
			}
		}
	}
	out["tags"] = tags

	return out
}

func renderformNullableString(value any) any {
	if value == nil {
		return nil
	}
	if text, ok := value.(string); ok {
		return text
	}

	return nil
}

func renderformIntDefault(value any, fallback int) int {
	if integer, ok := providers.ProviderInteger(value); ok {
		return integer
	}

	return fallback
}

func renderformBoolDefault(value any, fallback bool) bool {
	if boolean, ok := value.(bool); ok {
		return boolean
	}

	return fallback
}
