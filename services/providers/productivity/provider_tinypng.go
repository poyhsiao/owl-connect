package productivity

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const tinypngBaseURL = "https://api.tinify.com"

type tinypngExecutor struct {
	client  *http.Client
	baseURL string
}

func NewTinyPNGExecutor() *tinypngExecutor {
	return &tinypngExecutor{client: http.DefaultClient, baseURL: tinypngBaseURL}
}

func (e *tinypngExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	secret, err := providers.ParseAPIKeyCredential(req.Credentials, "TinyPNG")
	if err != nil {
		return nil, err
	}
	auth := providers.APIKeyAuth{
		HeaderName:  "Authorization",
		HeaderValue: "Basic " + base64.StdEncoding.EncodeToString([]byte("api:"+secret)),
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	var call providers.ProviderCall
	switch req.ActionID {
	case "tinypng.shrink_image":
		sourceURL := strings.TrimSpace(providers.ProviderOptionalString(input, "sourceUrl"))
		contentBase64 := strings.TrimSpace(providers.ProviderOptionalString(input, "contentBase64"))
		if (sourceURL == "") == (contentBase64 == "") {
			return nil, contract.Errorf(contract.ErrInvalidInput, "exactly one of sourceUrl or contentBase64 is required.")
		}
		headers := map[string]string{auth.HeaderName: auth.HeaderValue}
		if sourceURL != "" {
			parsed, err := url.Parse(sourceURL)
			if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "sourceUrl must be a public http or https URL.")
			}
			if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "sourceUrl must target a public address.")
			}
			headers["content-type"] = "application/json"
			call = providers.ProviderCall{Method: http.MethodPost, URL: e.baseURL + "/shrink", Headers: headers,
				Body: map[string]any{"source": map[string]any{"url": sourceURL}}}
		} else {
			decoded, err := base64.StdEncoding.DecodeString(contentBase64)
			if err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "contentBase64 must be valid base64.")
			}
			headers["content-type"] = "application/octet-stream"
			call = providers.ProviderCall{Method: http.MethodPost, URL: e.baseURL + "/shrink", Headers: headers, RawBody: string(decoded)}
		}
	case "tinypng.output_image":
		imageID, err := providers.ProviderInputString(input, "imageId")
		if err != nil {
			return nil, err
		}
		imageID = tinypngImageID(imageID)
		if imageID == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "imageId is required.")
		}
		body := tinypngOutputBody(input)
		headers := map[string]string{auth.HeaderName: auth.HeaderValue}
		call = providers.ProviderCall{Method: http.MethodGet, URL: e.baseURL + "/output/" + providers.JSEncode(imageID), Headers: headers}
		if body != nil {
			call.Method = http.MethodPost
			call.Body = body
			headers["content-type"] = "application/json"
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	var responseHeader http.Header
	call.ResponseHeader = &responseHeader
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, providers.ProviderRESTMessage(raw)), secret)
	}
	if req.ActionID == "tinypng.output_image" {
		return map[string]any{
			"imageId":          tinypngImageID(tinypngHeaderFirst(&responseHeader, "Location")),
			"contentType":      tinypngHeaderFirst(&responseHeader, "Content-Type"),
			"contentLength":    len(raw),
			"contentBase64":    base64.StdEncoding.EncodeToString(raw),
			"compressionCount": tinypngHeaderInt(&responseHeader, "Compression-Count"),
		}, nil
	}
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "tinypng shrink response contained invalid JSON.")
	}
	location := tinypngHeaderFirst(&responseHeader, "Location")
	if output, ok := payload["output"].(map[string]any); ok {
		if text, ok := output["url"].(string); ok && text != "" {
			location = text
		}
	}
	imageID := tinypngImageID(location)
	if imageID == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "tinypng shrink response did not include output URL.")
	}

	return map[string]any{
		"imageId":          imageID,
		"outputUrl":        location,
		"compressionCount": tinypngHeaderInt(&responseHeader, "Compression-Count"),
		"input":            payload["input"],
		"output":           payload["output"],
	}, nil
}

func tinypngImageID(value string) string {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return ""
	}
	parts := strings.Split(strings.TrimRight(trimmed, "/"), "/")

	return parts[len(parts)-1]
}

func tinypngOutputBody(input map[string]any) map[string]any {
	body := map[string]any{}
	if value, ok, err := providers.ProviderOptionalObject(input, "resize"); err == nil && ok {
		resize := providers.ProviderPickMap(value, "method", "width", "height")
		method := providers.ProviderOptionalString(resize, "method")
		if method == "scale" && resize["width"] == nil && resize["height"] == nil {
			return nil
		}
		if (method == "fit" || method == "cover" || method == "thumb") && (resize["width"] == nil || resize["height"] == nil) {
			return nil
		}
		body["resize"] = resize
	}
	if value, ok, err := providers.ProviderOptionalObject(input, "convert"); err == nil && ok {
		body["convert"] = providers.ProviderPickMap(value, "type")
	}
	if value, ok, err := providers.ProviderOptionalStrings(input, "preserve"); err == nil && ok {
		body["preserve"] = value
	}
	if value, ok, err := providers.ProviderOptionalObject(input, "transform"); err == nil && ok {
		body["transform"] = providers.ProviderPickMap(value, "background")
	}
	if len(body) == 0 {
		return nil
	}

	return body
}

func tinypngHeaderFirst(headers *http.Header, name string) string {
	if headers == nil {
		return ""
	}

	return headers.Get(name)
}

func tinypngHeaderInt(headers *http.Header, name string) int {
	text := tinypngHeaderFirst(headers, name)
	if text == "" {
		return 0
	}
	value, err := strconv.Atoi(text)
	if err != nil {
		return 0
	}
	return value
}
