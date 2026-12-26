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

const (
	cloudconvertBaseURL     = "https://api.cloudconvert.com/v2"
	cloudconvertSyncBaseURL = "https://sync.api.cloudconvert.com/v2"
	cloudconvertWaitTimeout = 300 * time.Second
)

var cloudconvertReservedConvertOptions = map[string]bool{
	"operation": true, "input": true, "input_format": true, "output_format": true, "engine": true, "engine_version": true,
}

type cloudconvertExecutor struct {
	client              *http.Client
	baseURL             string
	syncBaseURL         string
	AllowPrivateNetwork bool
}

func NewCloudconvertExecutor() *cloudconvertExecutor {
	return &cloudconvertExecutor{
		client:              http.DefaultClient,
		baseURL:             cloudconvertBaseURL,
		syncBaseURL:         cloudconvertSyncBaseURL,
		AllowPrivateNetwork: providers.AllowPrivateNetwork(),
	}
}

func (e *cloudconvertExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "CloudConvert", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	data := func(method, path string, query url.Values, body map[string]any, sync bool, timeout time.Duration) (map[string]any, error) {
		payload, err := e.request(ctx, auth.HeaderValue, secret, method, path, query, body, sync, timeout)
		if err != nil {
			return nil, err
		}
		return cloudconvertData(payload)
	}
	idInput := func(field string) (string, error) {
		return providers.ProviderInputString(req.Input, field)
	}

	switch req.ActionID {
	case "cloudconvert.get_current_user":
		user, err := data(http.MethodGet, "/users/me", nil, nil, false, 0)
		if err != nil {
			return nil, err
		}
		return map[string]any{"user": user}, nil
	case "cloudconvert.list_conversion_types":
		query := cloudconvertConversionTypeQuery(req.Input)
		payload, err := e.request(ctx, auth.HeaderValue, secret, http.MethodGet, "/convert/formats", query, nil, false, 0)
		if err != nil {
			return nil, err
		}
		items, _, _, err := cloudconvertCollection(payload)
		if err != nil {
			return nil, err
		}
		return map[string]any{"conversionTypes": items}, nil
	case "cloudconvert.create_url_conversion_job":
		body, err := e.conversionJobPayload(req.Input)
		if err != nil {
			return nil, err
		}
		job, err := data(http.MethodPost, "/jobs", nil, body, false, 0)
		if err != nil {
			return nil, err
		}
		return cloudconvertJobWithFiles(job), nil
	case "cloudconvert.create_url_conversion_job_and_wait":
		body, err := e.conversionJobPayload(req.Input)
		if err != nil {
			return nil, err
		}
		job, err := data(http.MethodPost, "/jobs", nil, body, false, 0)
		if err != nil {
			return nil, err
		}
		jobID, err := cloudconvertResponseIdentifier(job["id"], "id")
		if err != nil {
			return nil, err
		}
		finished, err := data(http.MethodGet, "/jobs/"+url.PathEscape(jobID), url.Values{"include": []string{"tasks"}}, nil, true, cloudconvertWaitTimeout)
		if err != nil {
			return nil, err
		}
		return cloudconvertJobWithFiles(finished), nil
	case "cloudconvert.get_job":
		jobID, err := idInput("jobId")
		if err != nil {
			return nil, err
		}
		job, err := data(http.MethodGet, "/jobs/"+url.PathEscape(jobID), url.Values{"include": []string{"tasks"}}, nil, false, 0)
		if err != nil {
			return nil, err
		}
		return cloudconvertJobWithFiles(job), nil
	case "cloudconvert.wait_for_job":
		jobID, err := idInput("jobId")
		if err != nil {
			return nil, err
		}
		job, err := data(http.MethodGet, "/jobs/"+url.PathEscape(jobID), url.Values{"include": []string{"tasks"}}, nil, true, cloudconvertWaitTimeout)
		if err != nil {
			return nil, err
		}
		return cloudconvertJobWithFiles(job), nil
	case "cloudconvert.list_jobs":
		query, err := cloudconvertListQuery(req.Input, "status", "tag")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth.HeaderValue, secret, http.MethodGet, "/jobs", query, nil, false, 0)
		if err != nil {
			return nil, err
		}
		items, links, meta, err := cloudconvertCollection(payload)
		if err != nil {
			return nil, err
		}
		return map[string]any{"jobs": items, "links": links, "meta": meta}, nil
	case "cloudconvert.delete_job":
		jobID, err := idInput("jobId")
		if err != nil {
			return nil, err
		}
		if err := e.requestNoContent(ctx, auth.HeaderValue, secret, http.MethodDelete, "/jobs/"+url.PathEscape(jobID)); err != nil {
			return nil, err
		}
		return map[string]any{"deleted": true, "id": jobID}, nil
	case "cloudconvert.get_task":
		taskID, err := idInput("taskId")
		if err != nil {
			return nil, err
		}
		task, err := data(http.MethodGet, "/tasks/"+url.PathEscape(taskID), nil, nil, false, 0)
		if err != nil {
			return nil, err
		}
		return map[string]any{"task": task}, nil
	case "cloudconvert.wait_for_task":
		taskID, err := idInput("taskId")
		if err != nil {
			return nil, err
		}
		task, err := data(http.MethodGet, "/tasks/"+url.PathEscape(taskID), nil, nil, true, cloudconvertWaitTimeout)
		if err != nil {
			return nil, err
		}
		return map[string]any{"task": task}, nil
	case "cloudconvert.list_tasks":
		query, err := cloudconvertListQuery(req.Input, "jobId", "status", "operation")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth.HeaderValue, secret, http.MethodGet, "/tasks", query, nil, false, 0)
		if err != nil {
			return nil, err
		}
		items, links, meta, err := cloudconvertCollection(payload)
		if err != nil {
			return nil, err
		}
		return map[string]any{"tasks": items, "links": links, "meta": meta}, nil
	case "cloudconvert.cancel_task":
		taskID, err := idInput("taskId")
		if err != nil {
			return nil, err
		}
		task, err := data(http.MethodPost, "/tasks/"+url.PathEscape(taskID)+"/cancel", nil, nil, false, 0)
		if err != nil {
			return nil, err
		}
		return map[string]any{"task": task}, nil
	case "cloudconvert.retry_task":
		taskID, err := idInput("taskId")
		if err != nil {
			return nil, err
		}
		task, err := data(http.MethodPost, "/tasks/"+url.PathEscape(taskID)+"/retry", nil, nil, false, 0)
		if err != nil {
			return nil, err
		}
		return map[string]any{"task": task}, nil
	case "cloudconvert.delete_task":
		taskID, err := idInput("taskId")
		if err != nil {
			return nil, err
		}
		if err := e.requestNoContent(ctx, auth.HeaderValue, secret, http.MethodDelete, "/tasks/"+url.PathEscape(taskID)); err != nil {
			return nil, err
		}
		return map[string]any{"deleted": true, "id": taskID}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *cloudconvertExecutor) request(ctx context.Context, apiKey, secret, method, path string, query url.Values, body map[string]any, sync bool, timeout time.Duration) (any, error) {
	base := e.baseURL
	if sync {
		base = e.syncBaseURL
	}
	target := strings.TrimRight(base, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	var requestBody any
	if body != nil {
		requestBody = body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    requestBody,
		Headers: map[string]string{"accept": "application/json", "authorization": apiKey},
		Timeout: timeout,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		message := cloudconvertErrorMessage(payload, status)
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(message, secret))
	}
	if payload == nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "CloudConvert returned an empty response body.")
	}

	return payload, nil
}

func (e *cloudconvertExecutor) requestNoContent(ctx context.Context, apiKey, secret, method, path string) error {
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     strings.TrimRight(e.baseURL, "/") + path,
		Headers: map[string]string{"accept": "application/json", "authorization": apiKey},
	})
	if err != nil {
		return providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		payload, _ := providers.ProviderJSONValue(raw)
		return providers.ProviderStatusError(status, providers.ProviderRedactKey(cloudconvertErrorMessage(payload, status), secret))
	}

	return nil
}

func (e *cloudconvertExecutor) conversionJobPayload(input map[string]any) (map[string]any, error) {
	source, err := providers.ProviderInputString(input, "sourceUrl")
	if err != nil {
		return nil, err
	}
	sourceURL, err := e.sourceURL(source)
	if err != nil {
		return nil, err
	}
	outputFormat, err := providers.ProviderInputString(input, "outputFormat")
	if err != nil {
		return nil, err
	}
	conversionOptions, _ := input["conversionOptions"].(map[string]any)
	for key := range conversionOptions {
		if cloudconvertReservedConvertOptions[key] {
			return nil, contract.Errorf(contract.ErrInvalidInput, "conversionOptions must not override reserved convert task field: %s.", key)
		}
	}

	importTask := map[string]any{"operation": "import/url", "url": sourceURL}
	if value := providers.ProviderOptionalString(input, "sourceFilename"); value != "" {
		importTask["filename"] = strings.TrimSpace(value)
	}
	if headers, ok := input["sourceHeaders"].(map[string]any); ok {
		importTask["headers"] = headers
	}

	convertTask := map[string]any{"operation": "convert", "input": []any{"import-source"}, "output_format": outputFormat}
	for field, key := range map[string]string{"inputFormat": "input_format", "engine": "engine", "engineVersion": "engine_version"} {
		if value := providers.ProviderOptionalString(input, field); value != "" {
			convertTask[key] = strings.TrimSpace(value)
		}
	}
	for key, value := range conversionOptions {
		convertTask[key] = value
	}

	exportTask := map[string]any{"operation": "export/url", "input": []any{"convert-file"}}
	if value := providers.ProviderOptionalString(input, "outputFilename"); value != "" {
		exportTask["filename"] = strings.TrimSpace(value)
	}
	for field, key := range map[string]string{"inline": "inline", "archiveMultipleFiles": "archive_multiple_files"} {
		if value, ok := input[field].(bool); ok {
			exportTask[key] = value
		}
	}

	body := map[string]any{
		"tasks": map[string]any{
			"import-source": importTask,
			"convert-file":  convertTask,
			"export-file":   exportTask,
		},
	}
	if value := providers.ProviderOptionalString(input, "jobTag"); value != "" {
		body["tag"] = strings.TrimSpace(value)
	}
	if value := providers.ProviderOptionalString(input, "webhookUrl"); value != "" {
		body["webhook_url"] = strings.TrimSpace(value)
	}

	return body, nil
}

// sourceURL validates the remote file URL CloudConvert imports, blocking
// private targets unless the deployment allows them.
func (e *cloudconvertExecutor) sourceURL(value string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(value))
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return "", contract.Errorf(contract.ErrInvalidInput, "sourceUrl must be an absolute http(s) URL.")
	}
	if !e.AllowPrivateNetwork {
		if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
			return "", contract.Errorf(contract.ErrInvalidInput, "sourceUrl must not target a private address.")
		}
	}

	return parsed.String(), nil
}

func cloudconvertConversionTypeQuery(input map[string]any) url.Values {
	query := url.Values{}
	for field, name := range map[string]string{
		"inputFormat": "filter[input_format]", "outputFormat": "filter[output_format]",
		"engine": "filter[engine]", "engineVersion": "filter[engine_version]",
	} {
		if value := providers.ProviderOptionalString(input, field); value != "" {
			query.Set(name, strings.TrimSpace(value))
		}
	}
	if value, ok := input["alternatives"].(bool); ok {
		query.Set("alternatives", strconv.FormatBool(value))
	}
	include := []string{}
	if value, ok := input["includeOptions"].(bool); ok && value {
		include = append(include, "options")
	}
	if value, ok := input["includeEngineVersions"].(bool); ok && value {
		include = append(include, "engine_versions")
	}
	for _, item := range include {
		query.Add("include", item)
	}

	return query
}

func cloudconvertListQuery(input map[string]any, filters ...string) (url.Values, error) {
	query := url.Values{}
	for _, field := range filters {
		if value := providers.ProviderOptionalString(input, field); value != "" {
			query.Set("filter["+cloudconvertFilterName(field)+"]", strings.TrimSpace(value))
		}
	}
	for field, name := range map[string]string{"page": "page", "perPage": "per_page"} {
		value, ok, err := providers.ProviderOptionalInt(input, field)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		if value <= 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", field)
		}
		query.Set(name, strconv.Itoa(value))
	}

	return query, nil
}

func cloudconvertFilterName(field string) string {
	if field == "jobId" {
		return "job_id"
	}

	return field
}

func cloudconvertData(payload any) (map[string]any, error) {
	envelope, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "CloudConvert response envelope must be an object.")
	}
	data, ok := envelope["data"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "CloudConvert response did not include a data object.")
	}

	return data, nil
}

func cloudconvertCollection(payload any) ([]any, any, any, error) {
	envelope, ok := payload.(map[string]any)
	if !ok {
		return nil, nil, nil, contract.Errorf(contract.ErrProviderRequest, "CloudConvert collection response must be an object.")
	}
	items, ok := envelope["data"].([]any)
	if !ok {
		return nil, nil, nil, contract.Errorf(contract.ErrProviderRequest, "CloudConvert collection response must be an array.")
	}
	links, _ := envelope["links"].(map[string]any)
	meta, _ := envelope["meta"].(map[string]any)
	var linksValue, metaValue any
	if links != nil {
		linksValue = links
	}
	if meta != nil {
		metaValue = meta
	}

	return items, linksValue, metaValue, nil
}

func cloudconvertJobWithFiles(job map[string]any) map[string]any {
	return map[string]any{"job": job, "files": cloudconvertExportedFiles(job)}
}

func cloudconvertExportedFiles(job map[string]any) []any {
	files := []any{}
	tasks, _ := job["tasks"].([]any)
	for _, task := range tasks {
		record, ok := task.(map[string]any)
		if !ok {
			continue
		}
		if operation, _ := record["operation"].(string); operation != "export/url" {
			continue
		}
		result, ok := record["result"].(map[string]any)
		if !ok {
			continue
		}
		exported, ok := result["files"].([]any)
		if !ok {
			continue
		}
		for _, file := range exported {
			fileRecord, ok := file.(map[string]any)
			if !ok {
				continue
			}
			fileURL, _ := fileRecord["url"].(string)
			if strings.TrimSpace(fileURL) == "" {
				continue
			}
			filename, _ := fileRecord["filename"].(string)
			if strings.TrimSpace(filename) == "" {
				filename, _ = fileRecord["name"].(string)
			}
			if strings.TrimSpace(filename) == "" {
				filename = cloudconvertGuessFilename(fileURL)
			}
			if strings.TrimSpace(filename) == "" {
				filename = "output"
			}
			files = append(files, map[string]any{"filename": filename, "url": fileURL})
		}
	}

	return files
}

func cloudconvertGuessFilename(value string) string {
	parsed, err := url.Parse(value)
	if err != nil {
		return ""
	}
	segments := strings.Split(strings.TrimRight(parsed.Path, "/"), "/")
	if len(segments) == 0 {
		return ""
	}

	return segments[len(segments)-1]
}

func cloudconvertResponseIdentifier(value any, field string) (string, error) {
	switch typed := value.(type) {
	case string:
		if typed != "" {
			return typed, nil
		}
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64), nil
	}

	return "", contract.Errorf(contract.ErrProviderRequest, "CloudConvert response missing %s.", field)
}

func cloudconvertErrorMessage(payload any, status int) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return "CloudConvert request failed with status " + strconv.Itoa(status)
	}
	for _, field := range []string{"message", "error"} {
		if text, ok := record[field].(string); ok && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text)
		}
	}
	if errors, ok := record["errors"].([]any); ok && len(errors) > 0 {
		if text, ok := errors[0].(string); ok && text != "" {
			return text
		}
		if first, ok := errors[0].(map[string]any); ok {
			for _, field := range []string{"message", "detail"} {
				if text, ok := first[field].(string); ok && strings.TrimSpace(text) != "" {
					return strings.TrimSpace(text)
				}
			}
		}
	}

	return "CloudConvert request failed with status " + strconv.Itoa(status)
}
