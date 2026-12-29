package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"

	"app/services/contract"
	"app/services/providers"
)

const platerecognizerAPIBaseURL = "https://api.platerecognizer.com"

type platerecognizerExecutor struct {
	client  *http.Client
	baseURL string
}

func NewPlaterecognizerExecutor() *platerecognizerExecutor {
	return &platerecognizerExecutor{client: http.DefaultClient, baseURL: platerecognizerAPIBaseURL}
}

func (e *platerecognizerExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Plate Recognizer", providers.APIKeyHeader("Authorization", "Token "))
	if err != nil {
		return nil, err
	}
	headers := map[string]string{"accept": "application/json", "Authorization": auth.HeaderValue}

	switch req.ActionID {
	case "platerecognizer.get_statistics":
		call := providers.ProviderCall{Method: http.MethodGet, URL: e.baseURL + "/v1/statistics/", Headers: headers}
		raw, status, err := providers.ProviderRESTCall(ctx, e.client, call, "Plate Recognizer", secret, false)
		if err != nil {
			return nil, err
		}
		object, err := providers.ProviderJSONObject(raw, "Plate Recognizer statistics")
		if err != nil {
			return nil, providers.ProviderRedactError(err, secret)
		}
		return platerecognizerNormalizeStatistics(object, status)
	case "platerecognizer.read_number_plates":
		form, err := platerecognizerReaderForm(req.Input)
		if err != nil {
			return nil, err
		}
		call := providers.ProviderCall{Method: http.MethodPost, URL: e.baseURL + "/v1/plate-reader/", Headers: headers, Multipart: form}
		raw, _, err := providers.ProviderRESTCall(ctx, e.client, call, "Plate Recognizer", secret, false)
		if err != nil {
			return nil, err
		}
		object, err := providers.ProviderJSONObject(raw, "Plate Recognizer plate-reader")
		if err != nil {
			return nil, providers.ProviderRedactError(err, secret)
		}
		return platerecognizerNormalizeReader(object)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func platerecognizerReaderForm(input map[string]any) (*providers.MultipartBody, error) {
	uploadURL := providers.ProviderOptionalString(input, "uploadUrl")
	uploadBase64 := providers.ProviderOptionalString(input, "uploadBase64")
	_, hasFile := providers.OptionalObject(input, "file")
	sources := 0
	if uploadURL != "" {
		sources++
	}
	if uploadBase64 != "" {
		sources++
	}
	if hasFile {
		sources++
	}
	if sources != 1 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "Exactly one of uploadUrl, uploadBase64, or file is required.")
	}
	mmc, hasMMC, err := providers.ProviderOptionalBool(input, "mmc")
	if err != nil {
		return nil, err
	}
	direction, hasDirection, err := providers.ProviderOptionalBool(input, "direction")
	if err != nil {
		return nil, err
	}
	if hasDirection && direction && !(hasMMC && mmc) {
		return nil, contract.Errorf(contract.ErrInvalidInput, "direction requires mmc=true.")
	}
	config, hasConfig, err := providers.ProviderOptionalObject(input, "config")
	if err != nil {
		return nil, err
	}
	if hasConfig {
		if mode, ok := config["detection_mode"].(string); ok && mode == "vehicle" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "config.detection_mode=vehicle is not supported.")
		}
	}

	form := &providers.MultipartBody{}
	add := func(name, value string) {
		form.Parts = append(form.Parts, providers.MultipartPart{Name: name, Content: []byte(value)})
	}
	switch {
	case uploadURL != "":
		add("upload_url", uploadURL)
	case uploadBase64 != "":
		add("upload", uploadBase64)
	case hasFile:
		file, _ := providers.OptionalObject(input, "file")
		content := providers.ProviderOptionalString(file, "content")
		if content == "" {
			content = providers.ProviderOptionalString(file, "base64")
		}
		if content == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "file must contain image content or base64.")
		}
		add("upload", content)
	}
	if regions, ok, err := providers.ProviderOptionalStrings(input, "regions"); err != nil {
		return nil, err
	} else if ok {
		for _, region := range regions {
			add("regions", region)
		}
	}
	if cameraID := providers.ProviderOptionalString(input, "cameraId"); cameraID != "" {
		add("camera_id", cameraID)
	}
	if timestamp := providers.ProviderOptionalString(input, "timestamp"); timestamp != "" {
		add("timestamp", timestamp)
	}
	if hasMMC {
		add("mmc", strconv.FormatBool(mmc))
	}
	if hasDirection {
		add("direction", strconv.FormatBool(direction))
	}
	if hasConfig {
		encoded, err := json.Marshal(config)
		if err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "config is invalid.")
		}
		add("config", string(encoded))
	}

	return form, nil
}

func platerecognizerNormalizeReader(object map[string]any) (any, error) {
	processingTime, has, err := providers.ProviderOptionalNumber(object, "processing_time")
	if err != nil || !has {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "Plate Recognizer response missing processing_time.")
	}
	results, ok := object["results"].([]any)
	if !ok {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "Plate Recognizer response missing results.")
	}
	normalized := make([]any, 0, len(results))
	for _, item := range results {
		result, ok := item.(map[string]any)
		if !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "Plate Recognizer result is invalid.")
		}
		normalized = append(normalized, map[string]any{
			"box":             providers.ProviderNullableObject(result["box"]),
			"plate":           providers.ProviderStringOrEmpty(result["plate"]),
			"region":          providers.ProviderNullableObject(result["region"]),
			"score":           providers.ProviderNullableNumber(result["score"]),
			"dscore":          providers.ProviderNullableNumber(result["dscore"]),
			"vehicle":         providers.ProviderNullableObject(result["vehicle"]),
			"candidates":      platerecognizerArrayOrEmpty(result["candidates"]),
			"model_make":      platerecognizerOptionalArray(result["model_make"]),
			"color":           platerecognizerOptionalArray(result["color"]),
			"orientation":     platerecognizerOptionalArray(result["orientation"]),
			"year":            providers.ProviderNullableObject(result["year"]),
			"direction":       providers.ProviderNullableNumber(result["direction"]),
			"direction_score": providers.ProviderNullableNumber(result["direction_score"]),
		})
	}

	return map[string]any{
		"processingTime": processingTime,
		"filename":       providers.ProviderNullableString(object["filename"]),
		"cameraId":       providers.ProviderNullableString(object["camera_id"]),
		"timestamp":      providers.ProviderNullableString(object["timestamp"]),
		"results":        normalized,
	}, nil
}

func platerecognizerArrayOrEmpty(value any) []any {
	if items, ok := value.([]any); ok {
		return items
	}
	return []any{}
}

func platerecognizerOptionalArray(value any) any {
	if _, ok := value.([]any); ok {
		return value
	}
	return nil
}

func platerecognizerNormalizeStatistics(object map[string]any, status int) (any, error) {
	usage, ok := object["usage"].(map[string]any)
	if !ok {
		if status >= 200 && status < 300 {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "Plate Recognizer response missing usage.")
		}
		return nil, providers.ProviderStatusError(status, providers.ProviderErrorMessage(object))
	}
	month, okMonth := providers.ProviderInteger(usage["month"])
	calls, okCalls := providers.ProviderInteger(usage["calls"])
	year, okYear := providers.ProviderInteger(usage["year"])
	total, okTotal := providers.ProviderInteger(object["total_calls"])
	if !okMonth || !okCalls || !okYear || !okTotal {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "Plate Recognizer response missing usage counts.")
	}

	return map[string]any{
		"usage": map[string]any{
			"month":    month,
			"calls":    calls,
			"year":     year,
			"resetsOn": providers.ProviderStringOrEmpty(usage["resets_on"]),
		},
		"totalCalls": total,
	}, nil
}
