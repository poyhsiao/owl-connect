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

const mineruAPIBaseURL = "https://mineru.net"

type mineruExecutor struct {
	client              *http.Client
	baseURL             string
	AllowPrivateNetwork bool
}

func NewMineruExecutor() *mineruExecutor {
	return &mineruExecutor{client: http.DefaultClient, baseURL: mineruAPIBaseURL, AllowPrivateNetwork: providers.AllowPrivateNetwork()}
}

func (e *mineruExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "mineru.create_extract_task", "mineru.get_extract_task",
		"mineru.create_extract_batch", "mineru.get_extract_batch_results":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "MinerU", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	var path string
	method := http.MethodGet
	var body map[string]any
	switch req.ActionID {
	case "mineru.create_extract_task":
		path, method = "/api/v4/extract/task", http.MethodPost
		docURL, err := e.mineruDocumentURL(req.Input, "url")
		if err != nil {
			return nil, err
		}
		body = map[string]any{"url": docURL}
		for _, field := range []string{"is_ocr", "enable_formula", "enable_table", "no_cache"} {
			if value, ok, err := mineruOptionalBool(req.Input, field); err != nil {
				return nil, err
			} else if ok {
				body[field] = value
			}
		}
		for _, field := range []string{"language", "data_id", "page_ranges", "model_version"} {
			if value := providers.ProviderOptionalString(req.Input, field); value != "" {
				body[field] = value
			}
		}
		if formats, err := mineruStringSlice(req.Input, "extra_formats"); err != nil {
			return nil, err
		} else if formats != nil {
			body["extra_formats"] = formats
		}
		if tolerance, ok, err := providers.ProviderOptionalInt(req.Input, "cache_tolerance"); err != nil {
			return nil, err
		} else if ok {
			body["cache_tolerance"] = tolerance
		}
	case "mineru.get_extract_task":
		taskID, err := providers.ProviderInputString(req.Input, "task_id")
		if err != nil {
			return nil, err
		}
		path = "/api/v4/extract/task/" + providers.JSEncode(taskID)
	case "mineru.create_extract_batch":
		path, method = "/api/v4/extract/task/batch", http.MethodPost
		files, ok := req.Input["files"].([]any)
		if !ok || len(files) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "mineru files must be an array.")
		}
		normalizedFiles := make([]any, 0, len(files))
		for index, item := range files {
			file, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "mineru files[%d] must be an object.", index)
			}
			docURL, err := e.mineruDocumentURL(file, "url")
			if err != nil {
				return nil, err
			}
			entry := map[string]any{"url": docURL}
			if value, ok, err := mineruOptionalBool(file, "is_ocr"); err != nil {
				return nil, err
			} else if ok {
				entry["is_ocr"] = value
			}
			for _, field := range []string{"data_id", "page_ranges"} {
				if value := providers.ProviderOptionalString(file, field); value != "" {
					entry[field] = value
				}
			}
			normalizedFiles = append(normalizedFiles, entry)
		}
		body = map[string]any{"files": normalizedFiles}
		for _, field := range []string{"enable_formula", "enable_table", "no_cache"} {
			if value, ok, err := mineruOptionalBool(req.Input, field); err != nil {
				return nil, err
			} else if ok {
				body[field] = value
			}
		}
		for _, field := range []string{"language", "model_version"} {
			if value := providers.ProviderOptionalString(req.Input, field); value != "" {
				body[field] = value
			}
		}
		if formats, err := mineruStringSlice(req.Input, "extra_formats"); err != nil {
			return nil, err
		} else if formats != nil {
			body["extra_formats"] = formats
		}
		if tolerance, ok, err := providers.ProviderOptionalInt(req.Input, "cache_tolerance"); err != nil {
			return nil, err
		} else if ok {
			body["cache_tolerance"] = tolerance
		}
	default:
		batchID, err := providers.ProviderInputString(req.Input, "batch_id")
		if err != nil {
			return nil, err
		}
		path = "/api/v4/extract-results/batch/" + providers.JSEncode(batchID)
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     strings.TrimRight(e.baseURL, "/") + path,
		Body:    body,
		Headers: map[string]string{"Authorization": auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, "MinerU response is not valid JSON."), secret)
	}
	envelope, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "MinerU response was not an object.")
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(
			providers.ProviderStatusError(status, mineruMessage(envelope, status)), secret)
	}
	if code, ok := envelope["code"].(float64); ok && code != 0 {
		message := mineruMessage(envelope, status)
		if code == -60018 || code == -60019 {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusTooManyRequests, message), secret)
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadRequest, message), secret)
	}
	data, ok := envelope["data"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "MinerU response omitted data.")
	}
	out := map[string]any{}
	if traceID, ok := envelope["trace_id"].(string); ok && traceID != "" {
		out["trace_id"] = traceID
	}
	if msg, ok := envelope["msg"].(string); ok && msg != "" {
		out["msg"] = msg
	}
	switch req.ActionID {
	case "mineru.create_extract_task":
		taskID, ok := data["task_id"].(string)
		if !ok || taskID == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "MinerU create_extract_task task_id is missing.")
		}
		out["task_id"] = taskID
	case "mineru.create_extract_batch":
		batchID, ok := data["batch_id"].(string)
		if !ok || batchID == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "MinerU create_extract_batch batch_id is missing.")
		}
		out["batch_id"] = batchID
	case "mineru.get_extract_task":
		state, ok := data["state"].(string)
		if !ok || state == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "MinerU get_extract_task state is missing.")
		}
		taskID, _ := data["task_id"].(string)
		if taskID == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "MinerU get_extract_task task_id is missing.")
		}
		out["task_id"] = taskID
		out["state"] = state
		mineruCopyOptional(out, data, "data_id", "full_zip_url", "err_msg")
		if progress, ok := mineruProgress(data["extract_progress"]); ok {
			out["extract_progress"] = progress
		}
	default:
		batchID, ok := data["batch_id"].(string)
		if !ok || batchID == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "MinerU get_extract_batch_results batch_id is missing.")
		}
		rawResults, ok := data["extract_result"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "MinerU get_extract_batch_results extract_result is invalid.")
		}
		results := []any{}
		for index, item := range rawResults {
			object, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "MinerU batch result %d is invalid.", index)
			}
			state, ok := object["state"].(string)
			if !ok || state == "" {
				return nil, contract.Errorf(contract.ErrProviderRequest, "MinerU batch result %d state is missing.", index)
			}
			result := map[string]any{"state": state}
			mineruCopyOptional(result, object, "file_name", "data_id", "full_zip_url", "err_msg")
			if progress, ok := mineruProgress(object["extract_progress"]); ok {
				result["extract_progress"] = progress
			}
			results = append(results, result)
		}
		out["batch_id"] = batchID
		out["extract_result"] = results
	}
	return out, nil
}

func (e *mineruExecutor) mineruDocumentURL(input map[string]any, field string) (string, error) {
	raw, err := providers.ProviderInputString(input, field)
	if err != nil {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s is required.", field)
	}
	parsed, err := url.Parse(raw)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" || parsed.User != nil {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s must be a public http(s) URL.", field)
	}
	if !e.AllowPrivateNetwork {
		if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
			return "", contract.Errorf(contract.ErrInvalidInput, "%s must be a public http(s) URL.", field)
		}
	}
	return parsed.String(), nil
}

func mineruCopyOptional(out, source map[string]any, fields ...string) {
	for _, field := range fields {
		if value, ok := source[field].(string); ok && value != "" {
			out[field] = value
		}
	}
}

func mineruProgress(value any) (map[string]any, bool) {
	object, ok := value.(map[string]any)
	if !ok {
		return nil, false
	}
	out := map[string]any{}
	if pages, ok, err := providers.ProviderOptionalInt(object, "extracted_pages"); err == nil && ok {
		out["extracted_pages"] = pages
	}
	if pages, ok, err := providers.ProviderOptionalInt(object, "total_pages"); err == nil && ok {
		out["total_pages"] = pages
	}
	if start, ok := object["start_time"].(string); ok && start != "" {
		out["start_time"] = start
	}
	return out, true
}

func mineruMessage(envelope map[string]any, status int) string {
	for _, key := range []string{"msg", "message"} {
		if text, ok := envelope[key].(string); ok && strings.TrimSpace(text) != "" {
			return text
		}
	}
	return "MinerU API request failed with status " + strconv.Itoa(status)
}

func mineruOptionalBool(input map[string]any, name string) (bool, bool, error) {
	switch value := input[name].(type) {
	case nil:
		return false, false, nil
	case bool:
		return value, true, nil
	default:
		return false, false, contract.Errorf(contract.ErrInvalidInput, "%s must be a boolean.", name)
	}
}

func mineruStringSlice(input map[string]any, name string) ([]string, error) {
	items, ok := input[name].([]any)
	if !ok {
		return nil, nil
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		text, ok := item.(string)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a string array.", name)
		}
		out = append(out, text)
	}
	return out, nil
}
