package ai

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const removeBgBaseURL = "https://api.remove.bg/v1.0"

type removeBgExecutor struct {
	client  *http.Client
	baseURL string
	upload  providers.TransitUploader
}

func NewRemoveBGExecutor(upload providers.TransitUploader) *removeBgExecutor {
	return &removeBgExecutor{client: http.DefaultClient, baseURL: removeBgBaseURL, upload: upload}
}

func (e *removeBgExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "remove.bg", providers.APIKeyHeader("X-Api-Key", ""))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	headers := map[string]string{auth.HeaderName: auth.HeaderValue}

	switch req.ActionID {
	case "remove_bg.get_account":
		headers["accept"] = "application/json"
		raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
			Method: http.MethodGet, URL: e.baseURL + "/account", Headers: headers,
		})
		if err != nil {
			return nil, providers.ProviderRedactError(err, secret)
		}
		payload, err := providers.ProviderJSONObject(raw, "remove.bg")
		if err != nil {
			return nil, providers.ProviderRedactError(err, secret)
		}
		if status < 200 || status >= 300 {
			return nil, providers.ProviderRedactError(removeBgStatusError(status, raw), secret)
		}
		data, _ := payload["data"].(map[string]any)
		attributes, _ := data["attributes"].(map[string]any)
		if attributes == nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "remove.bg account response did not include data.attributes.")
		}
		credits, _ := attributes["credits"].(map[string]any)
		api, _ := attributes["api"].(map[string]any)
		result := map[string]any{}
		creditResult := map[string]any{}
		for _, key := range []string{"total", "subscription", "payg", "enterprise"} {
			if value, ok := credits[key]; ok {
				creditResult[key] = value
			}
		}
		if len(creditResult) > 0 {
			result["credits"] = creditResult
		}
		apiResult := map[string]any{}
		if freeCalls, ok := api["free_calls"]; ok {
			apiResult["freeCalls"] = freeCalls
		}
		if sizes, ok := api["sizes"]; ok {
			apiResult["sizes"] = sizes
		}
		if len(apiResult) > 0 {
			result["api"] = apiResult
		}

		return result, nil

	case "remove_bg.submit_improvement":
		if err := removeBgValidateSource(input); err != nil {
			return nil, err
		}
		parts := removeBgSourceParts(input)
		removeBgAddStringPart(&parts, "image_filename", removeBgNonEmptyString(input, "fileName"))
		removeBgAddStringPart(&parts, "tag", providers.ProviderOptionalString(input, "tag"))
		headers["accept"] = "application/json"
		raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
			Method: http.MethodPost, URL: e.baseURL + "/improve", Headers: headers,
			Multipart: &providers.MultipartBody{Parts: parts},
		})
		if err != nil {
			return nil, providers.ProviderRedactError(err, secret)
		}
		payload, err := providers.ProviderJSONObject(raw, "remove.bg")
		if err != nil {
			return nil, providers.ProviderRedactError(err, secret)
		}
		if status < 200 || status >= 300 {
			return nil, providers.ProviderRedactError(removeBgStatusError(status, raw), secret)
		}
		id, _ := payload["id"].(string)
		if strings.TrimSpace(id) == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "remove.bg improvement response did not include submission id.")
		}

		return map[string]any{"id": id}, nil

	case "remove_bg.remove_background":
		if err := removeBgValidateSource(input); err != nil {
			return nil, err
		}
		if err := removeBgValidateBackground(input); err != nil {
			return nil, err
		}
		if e.upload == nil {
			return nil, contract.Errorf(contract.ErrPolicyDenied, "Transit file storage is not enabled.")
		}
		parts := removeBgRemoveParts(input)
		var responseHeader http.Header
		raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
			Method: http.MethodPost, URL: e.baseURL + "/removebg", Headers: headers,
			Multipart:      &providers.MultipartBody{Parts: parts},
			ResponseHeader: &responseHeader,
		})
		if err != nil {
			return nil, providers.ProviderRedactError(err, secret)
		}
		if status < 200 || status >= 300 {
			return nil, providers.ProviderRedactError(removeBgStatusError(status, raw), secret)
		}
		contentType := removeBgNormalizeMimeType(responseHeader.Get("content-type"))
		var data []byte
		var payload map[string]any
		if contentType == "application/json" {
			payload, err = providers.ProviderJSONObject(raw, "remove.bg")
			if err != nil {
				return nil, providers.ProviderRedactError(err, secret)
			}
			nested, _ := payload["data"].(map[string]any)
			encoded, _ := nested["result_b64"].(string)
			if encoded == "" {
				return nil, contract.Errorf(contract.ErrProviderRequest, "remove.bg JSON response did not include data.result_b64.")
			}
			data, err = base64.StdEncoding.DecodeString(encoded)
			if err != nil {
				return nil, contract.Errorf(contract.ErrProviderRequest, "remove.bg result_b64 is not valid base64.")
			}
		} else {
			data = raw
		}
		if len(data) == 0 {
			return nil, contract.Errorf(contract.ErrProviderRequest, "remove.bg response did not include result bytes.")
		}
		resolvedMime := removeBgResolveMimeType(data, contentType)
		if resolvedMime == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "remove.bg response did not include a supported result file type.")
		}
		record, err := e.upload(ctx, req.Token, "remove-bg-result."+removeBgExtension(resolvedMime), data, resolvedMime)
		if err != nil {
			return nil, err
		}
		result := map[string]any{
			"file": map[string]any{
				"fileId":      strconv.FormatInt(record.ID, 10),
				"downloadUrl": "/v1/files/" + strconv.FormatInt(record.ID, 10),
				"sizeBytes":   record.Size,
				"name":        record.Filename,
				"mimeType":    resolvedMime,
			},
			"contentType":   resolvedMime,
			"contentLength": len(data),
		}
		for outKey, headerName := range map[string]string{
			"width":            "X-Width",
			"height":           "X-Height",
			"foregroundType":   "X-Type",
			"creditsCharged":   "X-Credits-Charged",
			"foregroundTop":    "X-Foreground-Top",
			"foregroundLeft":   "X-Foreground-Left",
			"foregroundWidth":  "X-Foreground-Width",
			"foregroundHeight": "X-Foreground-Height",
		} {
			value := responseHeader.Get(headerName)
			if value == "" {
				continue
			}
			if outKey == "foregroundType" {
				result[outKey] = value
				continue
			}
			if number, err := strconv.ParseFloat(value, 64); err == nil {
				if outKey == "creditsCharged" {
					result[outKey] = number
				} else if number == float64(int(number)) {
					result[outKey] = int(number)
				}
			}
		}
		if payload != nil {
			nested, _ := payload["data"].(map[string]any)
			if nested != nil {
				for outKey, key := range map[string]string{
					"foregroundTop":    "foreground_top",
					"foregroundLeft":   "foreground_left",
					"foregroundWidth":  "foreground_width",
					"foregroundHeight": "foreground_height",
				} {
					if _, exists := result[outKey]; !exists {
						if value, ok := providers.ProviderInteger(nested[key]); ok {
							result[outKey] = value
						}
					}
				}
			}
		}

		return result, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func removeBgValidateSource(input map[string]any) error {
	if removeBgNonEmptyString(input, "imageUrl") == "" && removeBgNonEmptyString(input, "contentBase64") == "" {
		return contract.Errorf(contract.ErrInvalidInput, "exactly one of imageUrl or contentBase64 is required.")
	}
	if removeBgNonEmptyString(input, "imageUrl") != "" && removeBgNonEmptyString(input, "contentBase64") != "" {
		return contract.Errorf(contract.ErrInvalidInput, "exactly one of imageUrl or contentBase64 is required.")
	}

	return nil
}

func removeBgValidateBackground(input map[string]any) error {
	count := 0
	for _, key := range []string{"backgroundColor", "backgroundImageUrl", "backgroundContentBase64"} {
		if removeBgNonEmptyString(input, key) != "" {
			count++
		}
	}
	if count > 1 {
		return contract.Errorf(contract.ErrInvalidInput, "only one of backgroundColor, backgroundImageUrl, or backgroundContentBase64 may be provided.")
	}
	if _, ok := input["backgroundFileName"]; ok && input["backgroundFileName"] != nil && removeBgNonEmptyString(input, "backgroundContentBase64") == "" {
		return contract.Errorf(contract.ErrInvalidInput, "backgroundFileName requires backgroundContentBase64.")
	}

	return nil
}

func removeBgSourceParts(input map[string]any) []providers.MultipartPart {
	if url := removeBgNonEmptyString(input, "imageUrl"); url != "" {
		return []providers.MultipartPart{{Name: "image_url", Content: []byte(url)}}
	}

	return []providers.MultipartPart{{Name: "image_file_b64", Content: []byte(removeBgNonEmptyString(input, "contentBase64"))}}
}

func removeBgRemoveParts(input map[string]any) []providers.MultipartPart {
	parts := removeBgSourceParts(input)
	stringFields := [][2]string{
		{"size", "size"}, {"type", "type"}, {"type_level", "typeLevel"}, {"format", "format"},
		{"roi", "roi"}, {"crop_margin", "cropMargin"}, {"scale", "scale"}, {"position", "position"},
		{"channels", "channels"}, {"shadow_type", "shadowType"}, {"shadow_opacity", "shadowOpacity"},
		{"bg_color", "backgroundColor"}, {"bg_image_url", "backgroundImageUrl"},
	}
	for _, field := range stringFields {
		removeBgAddStringPart(&parts, field[0], removeBgNonEmptyString(input, field[1]))
	}
	for _, field := range [][2]string{{"crop", "crop"}, {"semitransparency", "semitransparency"}} {
		if value, ok, err := providers.OptionalBool(input, field[1]); err == nil && ok {
			removeBgAddStringPart(&parts, field[0], strconv.FormatBool(value))
		}
	}
	if encoded := providers.ProviderOptionalString(input, "backgroundContentBase64"); encoded != "" {
		decoded, err := base64.StdEncoding.DecodeString(encoded)
		if err != nil {
			decoded = nil
		}
		mime := removeBgDetectMimeType(decoded)
		if mime == "" {
			mime = "application/octet-stream"
		}
		name := providers.ProviderOptionalString(input, "backgroundFileName")
		if name == "" {
			name = "background." + removeBgExtension(mime)
		}
		parts = append(parts, providers.MultipartPart{
			Name: "bg_image_file", FileName: name, ContentType: mime, Content: decoded,
		})
	}

	return parts
}

func removeBgAddStringPart(parts *[]providers.MultipartPart, name, value string) {
	if value != "" {
		*parts = append(*parts, providers.MultipartPart{Name: name, Content: []byte(value)})
	}
}

func removeBgNonEmptyString(input map[string]any, key string) string {
	text, ok := input[key].(string)
	if !ok || strings.TrimSpace(text) == "" {
		return ""
	}

	return text
}

func removeBgStatusError(status int, raw []byte) error {
	message := removeBgErrorMessage(raw)
	if message == "" {
		message = "remove.bg request failed with HTTP " + strconv.Itoa(status)
	}
	if status == http.StatusTooManyRequests {
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return providers.ProviderStatusError(http.StatusBadGateway, message)
	}
	if status >= 400 && status < 500 {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}

	return providers.ProviderStatusError(http.StatusBadGateway, message)
}

func removeBgErrorMessage(raw []byte) string {
	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return strings.TrimSpace(string(raw))
	}
	if object, ok := payload.(map[string]any); ok {
		if errors, ok := object["errors"].([]any); ok && len(errors) > 0 {
			first, _ := errors[0].(map[string]any)
			title, _ := first["title"].(string)
			detail, _ := first["detail"].(string)
			code, _ := first["code"].(string)
			switch {
			case title != "" && detail != "":
				return title + ": " + detail
			case title != "":
				return title
			case detail != "":
				return detail
			default:
				return code
			}
		}
	}

	return ""
}

func removeBgNormalizeMimeType(value string) string {
	if index := strings.Index(value, ";"); index >= 0 {
		value = value[:index]
	}

	return strings.ToLower(strings.TrimSpace(value))
}

func removeBgResolveMimeType(data []byte, contentType string) string {
	if contentType == "image/png" || contentType == "image/jpeg" || contentType == "image/webp" || contentType == "application/zip" {
		return contentType
	}

	return removeBgDetectMimeType(data)
}

func removeBgDetectMimeType(data []byte) string {
	switch {
	case len(data) >= 8 && string(data[:8]) == "\x89PNG\r\n\x1a\n":
		return "image/png"
	case len(data) >= 3 && data[0] == 0xff && data[1] == 0xd8 && data[2] == 0xff:
		return "image/jpeg"
	case len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP":
		return "image/webp"
	case len(data) >= 4 && data[0] == 0x50 && data[1] == 0x4b:
		return "application/zip"
	default:
		return ""
	}
}

func removeBgExtension(mime string) string {
	switch mime {
	case "image/png":
		return "png"
	case "image/jpeg":
		return "jpg"
	case "image/webp":
		return "webp"
	case "application/zip":
		return "zip"
	default:
		return "bin"
	}
}
