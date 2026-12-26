package ai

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
	ocrspaceDefaultBaseURL      = "https://api.ocr.space"
	ocrspaceDefaultStatsBaseURL = "https://myapi.ocr.space"
)

type ocrspaceExecutor struct {
	client       *http.Client
	baseURL      string
	statsBaseURL string
	readTransit  providers.TransitReader
}

func NewOcrspaceExecutor(readTransit providers.TransitReader) *ocrspaceExecutor {
	return &ocrspaceExecutor{client: http.DefaultClient, readTransit: readTransit}
}

var ocrspaceEngines = map[string]bool{"1": true, "2": true, "3": true}

func (e *ocrspaceExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "OCR.space", providers.APIKeyHeader("apikey", ""))
	if err != nil {
		return nil, err
	}
	baseURL := e.baseURL
	if baseURL == "" {
		baseURL = ocrspaceDefaultBaseURL
	}
	statsBaseURL := e.statsBaseURL
	if statsBaseURL == "" {
		statsBaseURL = ocrspaceDefaultStatsBaseURL
	}

	var target string
	var multipart *providers.MultipartBody
	input := req.Input
	switch req.ActionID {
	case "ocrspace.extract_text":
		body, err := ocrspaceParseBody(ctx, e.readTransit, req, input)
		if err != nil {
			return nil, err
		}
		multipart = body
		target = strings.TrimRight(baseURL, "/") + "/parse/image"
	case "ocrspace.get_conversion_stats":
		body := &providers.MultipartBody{}
		if startDate := providers.ProviderOptionalString(input, "startDate"); startDate != "" {
			body.Parts = append(body.Parts, providers.MultipartPart{Name: "startDate", Content: []byte(startDate)})
		}
		multipart = body
		target = strings.TrimRight(statsBaseURL, "/") + "/conversions"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:    http.MethodPost,
		URL:       target,
		Multipart: multipart,
		Headers:   map[string]string{"apikey": auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	object, ok := value.(map[string]any)
	if !ok {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "OCR.space response must be an object."), secret)
	}
	if status < http.StatusOK || status >= http.StatusMultipleChoices {
		message := ocrspaceErrorMessage(object)
		if message == "" {
			message = "OCR.space request failed."
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}

	if req.ActionID == "ocrspace.get_conversion_stats" {
		period := "currentMonth"
		if providers.ProviderOptionalString(input, "startDate") == "lastMonth" {
			period = "lastMonth"
		}
		return ocrspaceNormalizeStats(object, period)
	}
	return ocrspaceNormalizeParse(object, secret)
}

func ocrspaceParseBody(ctx context.Context, readTransit providers.TransitReader, req contract.ExecuteRequest, input map[string]any) (*providers.MultipartBody, error) {
	urlValue := providers.ProviderOptionalString(input, "url")
	fileValue, hasFile := input["file"]
	if (urlValue != "") == hasFile {
		return nil, contract.Errorf(contract.ErrInvalidInput, "exactly one of url or file is required.")
	}
	body := &providers.MultipartBody{}
	if urlValue != "" {
		parsed, err := url.Parse(urlValue)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "url must be a public HTTP or HTTPS URL.")
		}
		if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "url must target a public host.")
		}
		body.Parts = append(body.Parts, providers.MultipartPart{Name: "url", Content: []byte(parsed.String())})
	} else {
		if readTransit == nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "file uploads are not configured.")
		}
		file, ok := fileValue.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "file must be an object with a fileId.")
		}
		fileID, err := providers.ProviderInputString(file, "fileId")
		if err != nil {
			return nil, err
		}
		id, err := strconv.ParseInt(fileID, 10, 64)
		if err != nil || id < 1 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "fileId must be a positive integer.")
		}
		if req.Token == nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "file uploads require an execution token.")
		}
		record, content, err := readTransit(ctx, req.Token, id)
		if err != nil {
			return nil, err
		}
		filename := providers.ProviderOptionalString(file, "name")
		if filename == "" && record != nil {
			filename = record.Filename
		}
		if filename == "" {
			filename = "upload"
		}
		mimeType := providers.ProviderOptionalString(file, "mimeType")
		if mimeType == "" && record != nil && record.Mime != nil {
			mimeType = *record.Mime
		}
		body.Parts = append(body.Parts, providers.MultipartPart{
			Name: "file", FileName: filename, ContentType: mimeType, Content: content,
		})
	}
	for _, pair := range [][2]string{{"language", "language"}, {"ocrEngine", "OCREngine"}} {
		if value := providers.ProviderOptionalString(input, pair[0]); value != "" {
			if pair[0] == "ocrEngine" && !ocrspaceEngines[value] {
				return nil, contract.Errorf(contract.ErrInvalidInput, "ocrEngine must be 1, 2 or 3.")
			}
			body.Parts = append(body.Parts, providers.MultipartPart{Name: pair[1], Content: []byte(value)})
		}
	}
	for _, key := range []string{"detectOrientation", "scale", "isOverlayRequired", "isTable"} {
		if value, ok := input[key].(bool); ok {
			body.Parts = append(body.Parts, providers.MultipartPart{Name: key, Content: []byte(strconv.FormatBool(value))})
		}
	}
	return body, nil
}

func ocrspaceErrorMessage(object map[string]any) string {
	for _, key := range []string{"ErrorMessage", "ErrorDetails"} {
		switch value := object[key].(type) {
		case string:
			if strings.TrimSpace(value) != "" {
				return strings.TrimSpace(value)
			}
		case []any:
			for _, item := range value {
				if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
					return strings.TrimSpace(text)
				}
			}
		}
	}
	return ""
}

func ocrspaceNormalizeParse(object map[string]any, secret string) (any, error) {
	exitCode, ok, _ := providers.ProviderOptionalInt(object, "OCRExitCode")
	if !ok {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "OCR.space response missing OCRExitCode."), secret)
	}
	items, _ := object["ParsedResults"].([]any)
	pages := make([]any, 0, len(items))
	texts := make([]string, 0, len(items))
	success := false
	for index, item := range items {
		entry, _ := item.(map[string]any)
		if entry == nil {
			entry = map[string]any{}
		}
		parseCode, ok, _ := providers.ProviderOptionalInt(entry, "FileParseExitCode")
		if !ok {
			return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "OCR.space page missing FileParseExitCode."), secret)
		}
		parsedText := providers.ProviderOptionalString(entry, "ParsedText")
		if parseCode == 1 {
			success = true
			if parsedText != "" {
				texts = append(texts, parsedText)
			}
		}
		pages = append(pages, map[string]any{
			"pageNumber":        index + 1,
			"parsedText":        parsedText,
			"fileParseExitCode": parseCode,
			"errorMessage":      ocrspaceNullableMessage(entry["ErrorMessage"]),
			"errorDetails":      ocrspaceNullableMessage(entry["ErrorDetails"]),
			"textOverlay":       providers.ProviderNullableObject(entry["TextOverlay"]),
		})
	}
	if (exitCode == 3 || exitCode == 4) && !success {
		if message := ocrspaceErrorMessage(object); message != "" {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, message), secret)
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "OCR.space request failed."), secret)
	}
	processingTime := providers.ProviderStringValue(object["ProcessingTimeInMilliseconds"])
	if processingTime == "" {
		processingTime = "0"
	}
	return map[string]any{
		"text":                         strings.Join(texts, "\n\n"),
		"pages":                        pages,
		"ocrExitCode":                  exitCode,
		"isErroredOnProcessing":        object["IsErroredOnProcessing"] == true,
		"errorMessage":                 ocrspaceNullableMessage(object["ErrorMessage"]),
		"errorDetails":                 ocrspaceNullableMessage(object["ErrorDetails"]),
		"processingTimeInMilliseconds": processingTime,
	}, nil
}

func ocrspaceNormalizeStats(object map[string]any, period string) (any, error) {
	engine1, ok1, _ := providers.ProviderOptionalInt(object, "Engine1")
	engine2, ok2, _ := providers.ProviderOptionalInt(object, "Engine2")
	total, ok3, _ := providers.ProviderOptionalInt(object, "Total")
	if !ok1 || !ok2 || !ok3 {
		return nil, contract.Errorf(contract.ErrProviderRequest, "OCR.space conversion stats response malformed.")
	}
	return map[string]any{"engine1": engine1, "engine2": engine2, "total": total, "period": period}, nil
}

func ocrspaceNullableMessage(value any) any {
	switch typed := value.(type) {
	case string:
		if strings.TrimSpace(typed) != "" {
			return strings.TrimSpace(typed)
		}
	case []any:
		for _, item := range typed {
			if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
		}
	}
	return nil
}
