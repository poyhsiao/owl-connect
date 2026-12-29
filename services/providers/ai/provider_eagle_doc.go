package ai

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const eagleDocBaseURL = "https://de.eagle-doc.com"

// EagleDocExecutor implements Eagle Doc finance OCR and usage actions.
type EagleDocExecutor struct {
	Client  *http.Client
	BaseURL string
}

func NewEagleDocExecutor() *EagleDocExecutor { return &EagleDocExecutor{} }

func (e *EagleDocExecutor) baseURL() string {
	if e.BaseURL != "" {
		return e.BaseURL
	}

	return eagleDocBaseURL
}

func (e *EagleDocExecutor) client() *http.Client {
	if e.Client != nil {
		return e.Client
	}

	return http.DefaultClient
}

func (e *EagleDocExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "eagle_doc.process_finance_document", "eagle_doc.get_current_usage",
		"eagle_doc.list_monthly_usage", "eagle_doc.list_usage_logs", "eagle_doc.get_quota":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Eagle Doc", providers.APIKeyHeader("api-key", ""))
	if err != nil {
		return nil, err
	}
	headers := map[string]string{auth.HeaderName: auth.HeaderValue}

	switch req.ActionID {
	case "eagle_doc.process_finance_document":
		content, err := providers.ProviderInputString(req.Input, "contentBase64")
		if err != nil {
			return nil, err
		}
		fileName, err := providers.ProviderInputString(req.Input, "fileName")
		if err != nil {
			return nil, err
		}
		decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(content))
		if err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "contentBase64 must be valid base64.")
		}
		mimeType := providers.ProviderOptionalString(req.Input, "mimeType")
		if mimeType == "" {
			mimeType = "application/octet-stream"
		}
		query := url.Values{}
		for _, name := range []string{"privacy", "polygon", "fullText", "signature"} {
			if value, exists := req.Input[name]; exists && value != nil {
				boolean, ok := value.(bool)
				if !ok {
					return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a boolean.", name)
				}
				query.Set(name, strconv.FormatBool(boolean))
			}
		}
		endpoint := e.baseURL() + "/api/finance/v1/processing"
		if encoded := query.Encode(); encoded != "" {
			endpoint += "?" + encoded
		}
		raw, status, err := providers.DoProviderCall(ctx, e.client(), providers.ProviderCall{
			Method: http.MethodPost, URL: endpoint, Headers: headers,
			Multipart: &providers.MultipartBody{Parts: []providers.MultipartPart{{
				Name: "file", FileName: fileName, ContentType: mimeType, Content: decoded,
			}}},
		})
		if err != nil {
			return nil, providers.ProviderRedactError(err, secret)
		}
		payload, err := providers.ProviderJSONValue(raw)
		if err != nil {
			return nil, providers.ProviderRedactError(err, secret)
		}
		if status < 200 || status >= 300 {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, eagleDocErrorMessage(payload)), secret)
		}
		record, err := eagleDocObject(payload, "finance OCR response")
		if err != nil {
			return nil, err
		}

		return eagleDocFinanceRecord(record), nil
	case "eagle_doc.get_current_usage":
		record, err := e.get(ctx, headers, secret, "/api/usage/v1/current")
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"currentMonth":          eagleDocRequireString(record, "currentMonth"),
			"contractQuota":         eagleDocRequireInt(record, "contractQuota"),
			"quotaUsed":             eagleDocRequireInt(record, "quotaUsed"),
			"overUsageAllowed":      eagleDocRequireBool(record, "overUsageAllowed"),
			"hardLimit":             eagleDocNullableInt(record["hardLimit"]),
			"overUsage":             eagleDocRequireInt(record, "overUsage"),
			"pricePerPageOverUsage": eagleDocRequireNumber(record, "pricePerPageOverUsage"),
			"overUsageCost":         eagleDocRequireNumber(record, "overUsageCost"),
		}, nil
	case "eagle_doc.list_monthly_usage":
		payload, err := e.getArray(ctx, headers, secret, "/api/usage/v1/monthly")
		if err != nil {
			return nil, err
		}
		months := make([]any, 0, len(payload))
		for _, item := range payload {
			record, err := eagleDocObject(item, "monthly usage row")
			if err != nil {
				return nil, err
			}
			additional := record["additionalInfo"]
			if additional == nil {
				additional = map[string]any{}
			}
			months = append(months, map[string]any{
				"quotaUsed":      eagleDocRequireInt(record, "quotaUsed"),
				"quotaDate":      eagleDocRequireString(record, "quotaDate"),
				"additionalInfo": additional,
			})
		}

		return map[string]any{"months": months}, nil
	case "eagle_doc.list_usage_logs":
		payload, err := e.getArray(ctx, headers, secret, "/api/usage/v1/logs")
		if err != nil {
			return nil, err
		}
		logs := make([]any, 0, len(payload))
		for _, item := range payload {
			record, err := eagleDocObject(item, "usage log row")
			if err != nil {
				return nil, err
			}
			logs = append(logs, map[string]any{
				"pages":         eagleDocRequireInt(record, "pages"),
				"time":          eagleDocRequireString(record, "time"),
				"timeRequested": eagleDocRequireString(record, "timeRequested"),
			})
		}

		return map[string]any{"logs": logs}, nil
	default:
		record, err := e.get(ctx, headers, secret, "/api/management/v1/quota")
		if err != nil {
			return nil, err
		}

		return map[string]any{
			"quota":        eagleDocNullableInt(record["quota"]),
			"quotaUsed":    eagleDocRequireInt(record, "quotaUsed"),
			"currentMonth": eagleDocRequireString(record, "currentMonth"),
		}, nil
	}
}

func (e *EagleDocExecutor) get(ctx context.Context, headers map[string]string, secret, path string) (map[string]any, error) {
	payload, err := e.getPayload(ctx, headers, secret, path)
	if err != nil {
		return nil, err
	}

	return eagleDocObject(payload, "Eagle Doc response")
}

func (e *EagleDocExecutor) getArray(ctx context.Context, headers map[string]string, secret, path string) ([]any, error) {
	payload, err := e.getPayload(ctx, headers, secret, path)
	if err != nil {
		return nil, err
	}
	items, ok := payload.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Eagle Doc response is invalid")
	}

	return items, nil
}

func (e *EagleDocExecutor) getPayload(ctx context.Context, headers map[string]string, secret, path string) (any, error) {
	raw, status, err := providers.DoProviderCall(ctx, e.client(), providers.ProviderCall{
		Method: http.MethodGet, URL: e.baseURL() + path, Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		message := eagleDocErrorMessage(payload)
		if message == "" {
			message = fmt.Sprintf("Eagle Doc request failed with HTTP %d", status)
		}

		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}

	return payload, nil
}

func eagleDocErrorMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		if text, ok := payload.(string); ok {
			return strings.TrimSpace(text)
		}

		return ""
	}
	for _, key := range []string{"message", "error", "exception", "title", "detail"} {
		if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
			return text
		}
	}

	return ""
}

func eagleDocObject(payload any, label string) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s must be an object", label)
	}

	return record, nil
}

func eagleDocRequireString(record map[string]any, key string) string {
	text, _ := record[key].(string)

	return text
}

func eagleDocNullableString(record map[string]any, key string) any {
	if text, ok := record[key].(string); ok {
		return text
	}

	return nil
}

func eagleDocRequireInt(record map[string]any, key string) int {
	value, ok, _ := providers.ProviderOptionalInt(map[string]any{"v": record[key]}, "v")
	if !ok {
		return 0
	}

	return value
}

func eagleDocNullableInt(value any) any {
	number, ok, _ := providers.ProviderOptionalInt(map[string]any{"v": value}, "v")
	if !ok {
		return nil
	}

	return number
}

func eagleDocRequireNumber(record map[string]any, key string) any {
	switch value := record[key].(type) {
	case float64, int:
		return value
	}

	return nil
}

func eagleDocRequireBool(record map[string]any, key string) any {
	if value, ok := record[key].(bool); ok {
		return value
	}

	return nil
}

func eagleDocFieldMapArray(value any) []any {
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
		fields := map[string]any{}
		for key, child := range record {
			if entry, ok := child.(map[string]any); ok {
				fields[key] = map[string]any{
					"value": entry["value"], "polygon": entry["polygon"],
					"page":       eagleDocNullableInt(entry["page"]),
					"confidence": eagleDocRequireNumber(entry, "confidence"),
				}
			} else {
				fields[key] = map[string]any{"value": child, "polygon": nil, "page": nil, "confidence": nil}
			}
		}
		out = append(out, fields)
	}

	return out
}

func eagleDocFieldMap(value any) any {
	record, ok := value.(map[string]any)
	if !ok {
		return nil
	}
	fields := map[string]any{}
	for key, child := range record {
		if entry, ok := child.(map[string]any); ok {
			fields[key] = map[string]any{
				"value": entry["value"], "polygon": entry["polygon"],
				"page":       eagleDocNullableInt(entry["page"]),
				"confidence": eagleDocRequireNumber(entry, "confidence"),
			}
		} else {
			fields[key] = map[string]any{"value": child, "polygon": nil, "page": nil, "confidence": nil}
		}
	}

	return fields
}

func eagleDocFinanceRecord(record map[string]any) map[string]any {
	out := map[string]any{
		"docType":           eagleDocNullableString(record, "docType"),
		"general":           eagleDocFieldMap(record["general"]),
		"productItems":      eagleDocFieldMapArray(record["productItems"]),
		"performanceOption": eagleDocNullableString(record, "performanceOption"),
		"fileHash":          eagleDocNullableString(record, "fileHash"),
		"version":           eagleDocNullableString(record, "version"),
		"numberOfPages":     eagleDocNullableInt(record["numberOfPages"]),
		"mainLanguage":      eagleDocNullableString(record, "mainLanguage"),
		"templateId":        record["templateId"],
	}
	for _, key := range []string{"taxes", "payments", "paymentBanks"} {
		if record[key] == nil {
			out[key] = nil
		} else {
			out[key] = eagleDocFieldMapArray(record[key])
		}
	}
	for _, key := range []string{"signatures", "signatureImages", "qrCodes"} {
		if items, ok := record[key].([]any); ok {
			out[key] = items
		} else {
			out[key] = []any{}
		}
	}
	if pages, ok := record["pages"].([]any); ok {
		normalized := make([]any, 0, len(pages))
		for _, item := range pages {
			if entry, ok := item.(map[string]any); ok {
				normalized = append(normalized, map[string]any{
					"width":  eagleDocRequireNumber(entry, "width"),
					"height": eagleDocRequireNumber(entry, "height"),
				})
			}
		}
		out["pages"] = normalized
	} else {
		out["pages"] = []any{}
	}
	if fullText, ok := record["fullText"].([]any); ok {
		out["fullText"] = fullText
	} else {
		out["fullText"] = nil
	}
	if languages, ok := record["languages"].([]any); ok {
		out["languages"] = languages
	} else {
		out["languages"] = []any{}
	}

	return out
}
