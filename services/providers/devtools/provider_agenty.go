package devtools

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	agentyAPIBaseURL     = "https://api.agenty.com/v2"
	agentyAPIv1BaseURL   = "https://api.agenty.com/v1"
	agentyBrowserBaseURL = "https://browser.agenty.com/api"
)

var agentyActionNames = map[string]bool{
	"get_page_content": true, "extract_structured_data": true, "capture_screenshot": true,
	"convert_url_to_pdf": true, "get_redirects": true, "list_agents": true, "get_agent": true,
	"create_agent": true, "update_agent": true, "copy_agent": true, "delete_agent": true,
	"get_agent_templates": true, "get_agent_inputs": true, "update_agent_inputs": true,
	"create_list": true, "get_list": true, "add_list_rows": true, "get_list_row": true,
	"delete_list_row": true, "delete_list_rows": true, "clear_list_rows": true,
	"download_list_rows": true, "start_job": true, "get_job": true, "list_jobs": true,
	"stop_job": true, "get_job_logs": true, "get_job_result": true, "download_job_result": true,
	"list_job_files": true, "download_job_file": true,
}

// agentyExecutor implements the Agenty agent, list and job API plus the
// browser page-processing endpoints.
type agentyExecutor struct {
	client              *http.Client
	baseURL             string
	browserURL          string
	upload              providers.TransitUploader
	allowPrivateNetwork bool
}

func NewAgentyExecutor(upload providers.TransitUploader) *agentyExecutor {
	return &agentyExecutor{
		client:     http.DefaultClient,
		baseURL:    agentyAPIBaseURL,
		browserURL: agentyBrowserBaseURL,
		upload:     upload,
	}
}

func (e *agentyExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	name := strings.TrimPrefix(req.ActionID, "agenty.")
	if !strings.HasPrefix(req.ActionID, "agenty.") || !agentyActionNames[name] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "Agenty", providers.APIKeyHeader("X-Agenty-ApiKey", ""))
	if err != nil {
		return nil, err
	}

	return e.run(ctx, req, name, auth)
}

func (e *agentyExecutor) run(ctx context.Context, req contract.ExecuteRequest, name string, auth providers.APIKeyAuth) (any, error) {
	switch name {
	case "get_page_content":
		raw, _, err := e.browser(ctx, req, "/content", auth)
		if err != nil {
			return nil, err
		}

		return map[string]any{"content": string(raw)}, nil
	case "extract_structured_data":
		payload, err := e.browserJSON(ctx, req, "/extract", auth)
		if err != nil {
			return nil, err
		}
		record := agentyUnwrap(payload)
		out := map[string]any{}
		for _, key := range []string{"rdfa", "jsonld", "metatags", "microdata"} {
			if value, ok := record[key]; ok {
				out[key] = value
			} else {
				out[key] = map[string]any{}
			}
		}

		return out, nil
	case "capture_screenshot":
		raw, header, err := e.browser(ctx, req, "/screenshot", auth)
		if err != nil {
			return nil, err
		}
		file, err := e.storeFile(ctx, req, "agenty-screenshot.png", header.Get("content-type"), raw)
		if err != nil {
			return nil, err
		}

		return map[string]any{"screenshot": file}, nil
	case "convert_url_to_pdf":
		raw, header, err := e.browser(ctx, req, "/pdf", auth)
		if err != nil {
			return nil, err
		}
		file, err := e.storeFile(ctx, req, "agenty-document.pdf", header.Get("content-type"), raw)
		if err != nil {
			return nil, err
		}

		return map[string]any{"pdf": file}, nil
	case "get_redirects":
		payload, err := e.browserJSON(ctx, req, "/redirects", auth)
		if err != nil {
			return nil, err
		}
		record := agentyUnwrap(payload)
		items, ok := record["redirects"].([]any)
		if !ok {
			items, _ = payload.([]any)
		}
		redirects := make([]any, 0, len(items))
		for _, item := range items {
			entry, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "redirects[] was not an object.")
			}
			target, err := agentyRequiredString(entry["url"], "redirects[].url")
			if err != nil {
				return nil, err
			}
			status, err := agentyRequiredInteger(entry["status"], "redirects[].status")
			if err != nil {
				return nil, err
			}
			redirects = append(redirects, map[string]any{"url": target, "status": status})
		}

		return map[string]any{"redirects": redirects}, nil
	case "list_agents":
		payload, err := e.apiJSON(ctx, auth, http.MethodGet, e.baseURL, "/agents", agentyPagination(req.Input), nil)
		if err != nil {
			return nil, err
		}

		return agentyPagedCollection(payload, "agents")
	case "get_agent":
		agentID, err := agentyInputIdentifier(req.Input, "agent_id")
		if err != nil {
			return nil, err
		}
		payload, err := e.apiJSON(ctx, auth, http.MethodGet, e.baseURL, "/agents/"+agentID, nil, nil)
		if err != nil {
			return nil, err
		}

		return map[string]any{"agent": agentyUnwrap(payload)}, nil
	case "create_agent":
		payload, err := e.apiJSON(ctx, auth, http.MethodPost, e.baseURL, "/agents", nil, req.Input)
		if err != nil {
			return nil, err
		}

		return map[string]any{"agent": agentyUnwrap(payload)}, nil
	case "update_agent":
		agentID, err := agentyInputIdentifier(req.Input, "agent_id")
		if err != nil {
			return nil, err
		}
		payload, err := e.apiJSON(ctx, auth, http.MethodPut, e.baseURL, "/agents/"+agentID, nil, agentyOmit(req.Input, "agent_id"))
		if err != nil {
			return nil, err
		}

		return map[string]any{"agent": agentyUnwrap(payload)}, nil
	case "copy_agent":
		agentID, err := agentyInputIdentifier(req.Input, "agent_id")
		if err != nil {
			return nil, err
		}
		payload, err := e.apiJSON(ctx, auth, http.MethodGet, e.baseURL, "/agents/"+agentID+"/clone", nil, nil)
		if err != nil {
			return nil, err
		}

		return map[string]any{"agent": agentyUnwrap(payload)}, nil
	case "delete_agent":
		agentID, err := agentyInputIdentifier(req.Input, "agent_id")
		if err != nil {
			return nil, err
		}
		payload, err := e.apiJSON(ctx, auth, http.MethodDelete, e.baseURL, "/agents/"+agentID, nil, nil)
		if err != nil {
			return nil, err
		}

		return agentyMessage(payload)
	case "get_agent_templates":
		payload, err := e.apiJSON(ctx, auth, http.MethodGet, e.baseURL, "/agents/templates", agentyPagination(req.Input), nil)
		if err != nil {
			return nil, err
		}

		return agentyPagedCollection(payload, "templates")
	case "get_agent_inputs":
		agentID, err := agentyInputIdentifier(req.Input, "agent_id")
		if err != nil {
			return nil, err
		}
		payload, err := e.apiJSON(ctx, auth, http.MethodGet, e.baseURL, "/inputs/"+agentID, nil, nil)
		if err != nil {
			return nil, err
		}

		return map[string]any{"input": agentyUnwrap(payload)}, nil
	case "update_agent_inputs":
		agentID, err := agentyInputIdentifier(req.Input, "agent_id")
		if err != nil {
			return nil, err
		}
		payload, err := e.apiJSON(ctx, auth, http.MethodPut, e.baseURL, "/inputs/"+agentID, nil, agentyOmit(req.Input, "agent_id"))
		if err != nil {
			return nil, err
		}

		return agentyMessage(payload)
	case "create_list":
		payload, err := e.apiJSON(ctx, auth, http.MethodPost, e.baseURL, "/lists", nil, req.Input)
		if err != nil {
			return nil, err
		}

		return map[string]any{"list": agentyUnwrap(payload)}, nil
	case "get_list":
		listID, err := agentyInputIdentifier(req.Input, "list_id")
		if err != nil {
			return nil, err
		}
		payload, err := e.apiJSON(ctx, auth, http.MethodGet, e.baseURL, "/lists/"+listID, nil, nil)
		if err != nil {
			return nil, err
		}
		record, _ := payload.(map[string]any)
		if _, ok := record["list_id"]; ok {
			return map[string]any{"list": record}, nil
		}

		return map[string]any{"list": agentyUnwrap(payload)}, nil
	case "add_list_rows":
		listID, err := agentyInputIdentifier(req.Input, "list_id")
		if err != nil {
			return nil, err
		}
		payload, err := e.apiJSON(ctx, auth, http.MethodPost, e.baseURL, "/lists/"+listID+"/rows", nil, req.Input["rows"])
		if err != nil {
			return nil, err
		}

		return agentyMessage(payload)
	case "get_list_row":
		listID, err := agentyInputIdentifier(req.Input, "list_id")
		if err != nil {
			return nil, err
		}
		rowID, err := agentyInputIdentifier(req.Input, "row_id")
		if err != nil {
			return nil, err
		}
		payload, err := e.apiJSON(ctx, auth, http.MethodGet, e.baseURL, "/lists/"+listID+"/rows/"+rowID, nil, nil)
		if err != nil {
			return nil, err
		}

		return map[string]any{"row": agentyUnwrap(payload)}, nil
	case "delete_list_row":
		listID, err := agentyInputIdentifier(req.Input, "list_id")
		if err != nil {
			return nil, err
		}
		rowID, err := agentyInputIdentifier(req.Input, "row_id")
		if err != nil {
			return nil, err
		}
		payload, err := e.apiJSON(ctx, auth, http.MethodDelete, e.baseURL, "/lists/"+listID+"/rows/"+rowID, nil, nil)
		if err != nil {
			return nil, err
		}

		return agentyMessage(payload)
	case "delete_list_rows":
		listID, err := agentyInputIdentifier(req.Input, "list_id")
		if err != nil {
			return nil, err
		}
		rowIDs, err := agentyInputIdentifierArray(req.Input, "row_id")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		for _, rowID := range rowIDs {
			query.Add("id", rowID)
		}
		payload, err := e.apiJSON(ctx, auth, http.MethodDelete, e.baseURL, "/lists/"+listID+"/rows", query, nil)
		if err != nil {
			return nil, err
		}

		return agentyMessage(payload)
	case "clear_list_rows":
		listID, err := agentyInputIdentifier(req.Input, "list_id")
		if err != nil {
			return nil, err
		}
		payload, err := e.apiJSON(ctx, auth, http.MethodDelete, agentyAPIv1BaseURL, "/lists/"+listID+"/clear", nil, nil)
		if err != nil {
			return nil, err
		}

		return agentyMessage(payload)
	case "download_list_rows":
		listID, err := agentyInputIdentifier(req.Input, "list_id")
		if err != nil {
			return nil, err
		}
		raw, _, err := e.apiRaw(ctx, auth, http.MethodGet, e.baseURL, "/lists/"+listID+"/download", nil, nil, false)
		if err != nil {
			return nil, err
		}

		return map[string]any{"content": string(raw)}, nil
	case "start_job":
		agentID, err := agentyInputIdentifier(req.Input, "agent_id")
		if err != nil {
			return nil, err
		}
		payload, err := e.apiJSON(ctx, auth, http.MethodPost, e.baseURL, "/jobs/start", nil, map[string]any{"agent_id": agentID})
		if err != nil {
			return nil, err
		}

		return map[string]any{"job": agentyUnwrap(payload)}, nil
	case "get_job":
		jobID, err := agentyInputInteger(req.Input, "job_id")
		if err != nil {
			return nil, err
		}
		payload, err := e.apiJSON(ctx, auth, http.MethodGet, e.baseURL, "/jobs/"+strconv.Itoa(jobID), nil, nil)
		if err != nil {
			return nil, err
		}

		return map[string]any{"job": agentyUnwrap(payload)}, nil
	case "list_jobs":
		query := agentyPagination(req.Input)
		if agentID, ok := agentyOptionalIdentifier(req.Input["agent_id"]); ok {
			query.Set("agent_id", agentID)
		}
		payload, err := e.apiJSON(ctx, auth, http.MethodGet, e.baseURL, "/jobs", query, nil)
		if err != nil {
			return nil, err
		}

		return agentyPagedCollection(payload, "jobs")
	case "stop_job":
		jobID, err := agentyInputInteger(req.Input, "job_id")
		if err != nil {
			return nil, err
		}
		payload, err := e.apiJSON(ctx, auth, http.MethodGet, e.baseURL, "/jobs/"+strconv.Itoa(jobID)+"/stop", nil, nil)
		if err != nil {
			return nil, err
		}

		return map[string]any{"job": agentyUnwrap(payload)}, nil
	case "get_job_logs":
		jobID, err := agentyInputInteger(req.Input, "job_id")
		if err != nil {
			return nil, err
		}
		raw, _, err := e.apiRaw(ctx, auth, http.MethodGet, e.baseURL, "/jobs/"+strconv.Itoa(jobID)+"/logs", agentyOffsetLimit(req.Input), nil, false)
		if err != nil {
			return nil, err
		}

		return map[string]any{"content": string(raw)}, nil
	case "get_job_result":
		jobID, err := agentyInputInteger(req.Input, "job_id")
		if err != nil {
			return nil, err
		}
		query := agentyOffsetLimit(req.Input)
		for _, key := range []string{"sort", "order", "search", "format", "collection"} {
			agentyCopyParam(query, req.Input, key)
		}
		payload, err := e.apiJSON(ctx, auth, http.MethodGet, e.baseURL, "/jobs/"+strconv.Itoa(jobID)+"/result", query, nil)
		if err != nil {
			return nil, err
		}

		return agentyResultCollection(payload)
	case "download_job_result":
		return e.downloadJobResult(ctx, req, auth)
	case "list_job_files":
		jobID, err := agentyInputInteger(req.Input, "job_id")
		if err != nil {
			return nil, err
		}
		payload, err := e.apiJSON(ctx, auth, http.MethodGet, e.baseURL, "/jobs/"+strconv.Itoa(jobID)+"/files", nil, nil)
		if err != nil {
			return nil, err
		}
		record := agentyUnwrap(payload)
		items, _ := record["files"].([]any)
		files := make([]any, 0, len(items))
		for _, item := range items {
			entry, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "files[] was not an object.")
			}
			fileName, err := agentyRequiredString(entry["name"], "files[].name")
			if err != nil {
				return nil, err
			}
			size, err := agentyRequiredInteger(entry["size"], "files[].size")
			if err != nil {
				return nil, err
			}
			files = append(files, map[string]any{"name": fileName, "size": size})
		}

		return map[string]any{"files": files}, nil
	default:
		jobID, err := agentyInputInteger(req.Input, "job_id")
		if err != nil {
			return nil, err
		}
		fileName, err := agentyInputIdentifier(req.Input, "name")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		query.Set("name", fileName)
		raw, header, err := e.apiRaw(ctx, auth, http.MethodGet, e.baseURL, "/jobs/"+strconv.Itoa(jobID)+"/files", query, nil, true)
		if err != nil {
			return nil, err
		}
		file, err := e.storeFile(ctx, req, fileName, header.Get("content-type"), raw)
		if err != nil {
			return nil, err
		}

		return map[string]any{"file": file}, nil
	}
}

func (e *agentyExecutor) downloadJobResult(ctx context.Context, req contract.ExecuteRequest, auth providers.APIKeyAuth) (any, error) {
	jobID, err := agentyInputInteger(req.Input, "job_id")
	if err != nil {
		return nil, err
	}
	query := url.Values{}
	query.Set("type", "result")
	agentyCopyParam(query, req.Input, "collection")
	query.Set("filename", agentyExportFilename(req.Input))
	if modified, ok := req.Input["modified"].(bool); ok {
		if modified {
			query.Set("modified", "1")
		} else {
			query.Set("modified", "0")
		}
	}
	payload, err := e.apiJSON(ctx, auth, http.MethodGet, e.baseURL, "/jobs/"+strconv.Itoa(jobID)+"/export", query, nil)
	if err != nil {
		return nil, err
	}
	record := agentyUnwrap(payload)
	link := ""
	if value, ok := record["downloadlink"].(string); ok {
		link = value
	} else if value, ok := record["downloadLink"].(string); ok {
		link = value
	}
	link, err = agentyRequiredString(link, "downloadlink")
	if err != nil {
		return nil, err
	}
	target, err := agentyValidatePublicURL(link, e.allowPrivateNetwork, "downloadlink")
	if err != nil {
		return nil, err
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"user-agent": providers.ProviderUserAgent},
	})
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		message := agentyStatusMessage(raw)
		if message == "" {
			message = fmt.Sprintf("agenty download failed with status %d", status)
		}

		return nil, providers.ProviderStatusError(status, message)
	}

	return map[string]any{"content": string(raw)}, nil
}

func (e *agentyExecutor) browser(ctx context.Context, req contract.ExecuteRequest, path string, auth providers.APIKeyAuth) ([]byte, http.Header, error) {
	target, err := agentyValidatePublicURL(agentyInputString(req.Input, "url"), e.allowPrivateNetwork, "url")
	if err != nil {
		return nil, nil, err
	}

	return e.apiRaw(ctx, auth, http.MethodPost, e.browserURL, path, nil, map[string]any{"url": target}, true)
}

func (e *agentyExecutor) browserJSON(ctx context.Context, req contract.ExecuteRequest, path string, auth providers.APIKeyAuth) (any, error) {
	raw, _, err := e.browser(ctx, req, path, auth)
	if err != nil {
		return nil, err
	}
	payload, valid := agentyPayload(raw)
	if !valid {
		return nil, contract.Errorf(contract.ErrProviderRequest, "agenty returned invalid JSON: %s", agentyTruncate(string(raw), 200))
	}

	return payload, nil
}

func (e *agentyExecutor) apiJSON(ctx context.Context, auth providers.APIKeyAuth, method, base, path string, query url.Values, body any) (any, error) {
	raw, _, err := e.apiRaw(ctx, auth, method, base, path, query, body, false)
	if err != nil {
		return nil, err
	}
	payload, valid := agentyPayload(raw)
	if !valid {
		return nil, contract.Errorf(contract.ErrProviderRequest, "agenty returned invalid JSON: %s", agentyTruncate(string(raw), 200))
	}

	return payload, nil
}

func (e *agentyExecutor) apiRaw(ctx context.Context, auth providers.APIKeyAuth, method, base, path string, query url.Values, body any, wantHeader bool) ([]byte, http.Header, error) {
	header := http.Header{}
	call := providers.ProviderCall{
		Method:  method,
		URL:     agentyURL(base, path, query),
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue, "accept": "application/json"},
	}
	if body != nil {
		call.Body = body
	}
	if wantHeader {
		call.ResponseHeader = &header
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, nil, providers.ProviderRedactError(err, auth.HeaderValue)
	}
	if status < 200 || status >= 300 {
		message := agentyStatusMessage(raw)
		if message == "" {
			message = fmt.Sprintf("agenty request failed with status %d", status)
		}

		return nil, nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(message, auth.HeaderValue))
	}

	return raw, header, nil
}

func (e *agentyExecutor) storeFile(ctx context.Context, req contract.ExecuteRequest, name, contentType string, body []byte) (map[string]any, error) {
	if e.upload == nil {
		return nil, contract.Errorf(contract.ErrPolicyDenied, "Transit file storage is not enabled.")
	}
	mimeType := strings.TrimSpace(contentType)
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	record, err := e.upload(ctx, req.Token, name, body, mimeType)
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"name":        name,
		"mimetype":    mimeType,
		"downloadUrl": "/v1/files/" + strconv.FormatInt(record.ID, 10),
	}, nil
}

func agentyURL(base, path string, query url.Values) string {
	target := strings.TrimRight(base, "/") + "/" + strings.TrimLeft(path, "/")
	if len(query) > 0 {
		target += "?" + query.Encode()
	}

	return target
}

func agentyInputString(input map[string]any, name string) string {
	value, _ := input[name].(string)

	return strings.TrimSpace(value)
}

func agentyValidatePublicURL(value string, allowPrivate bool, label string) (string, error) {
	text := strings.TrimSpace(value)
	if text == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s is required.", label)
	}
	parsed, err := url.Parse(text)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s must be an absolute http(s) URL.", label)
	}
	if !allowPrivate {
		if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
			return "", contract.Errorf(contract.ErrInvalidInput, "%s must not target a private address.", label)
		}
	}

	return parsed.String(), nil
}

func agentyPayload(raw []byte) (any, bool) {
	if len(strings.TrimSpace(string(raw))) == 0 {
		return map[string]any{}, true
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return string(raw), false
	}

	return value, true
}

func agentyStatusMessage(raw []byte) string {
	payload, _ := agentyPayload(raw)
	if text, ok := payload.(string); ok {
		return strings.TrimSpace(text)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"error", "message", "error_message"} {
		if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text)
		}
	}

	return ""
}

func agentyUnwrap(payload any) map[string]any {
	record, ok := payload.(map[string]any)
	if !ok {
		return map[string]any{}
	}
	if data, ok := record["data"].(map[string]any); ok {
		return data
	}

	return record
}

func agentyRequiredString(value any, name string) (string, error) {
	text, ok := value.(string)
	if !ok || strings.TrimSpace(text) == "" {
		return "", contract.Errorf(contract.ErrProviderRequest, "%s is missing.", name)
	}

	return strings.TrimSpace(text), nil
}

func agentyRequiredInteger(value any, name string) (int64, error) {
	if parsed, ok := agentyIntegerValue(value); ok {
		return parsed, nil
	}

	return 0, contract.Errorf(contract.ErrProviderRequest, "%s is missing.", name)
}

func agentyIntegerValue(value any) (int64, bool) {
	switch typed := value.(type) {
	case float64:
		if typed == math.Trunc(typed) && !math.IsInf(typed, 0) && !math.IsNaN(typed) {
			return int64(typed), true
		}
	case int:
		return int64(typed), true
	case int64:
		return typed, true
	case json.Number:
		if parsed, err := typed.Int64(); err == nil {
			return parsed, true
		}
	}

	return 0, false
}

func agentyInputIdentifier(input map[string]any, name string) (string, error) {
	if identifier, ok := agentyOptionalIdentifier(input[name]); ok {
		return identifier, nil
	}

	return "", contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
}

func agentyOptionalIdentifier(value any) (string, bool) {
	switch typed := value.(type) {
	case string:
		if text := strings.TrimSpace(typed); text != "" {
			return text, true
		}
	case float64:
		if !math.IsNaN(typed) && !math.IsInf(typed, 0) {
			return strconv.FormatFloat(typed, 'f', -1, 64), true
		}
	case int:
		return strconv.Itoa(typed), true
	case json.Number:
		return typed.String(), true
	}

	return "", false
}

func agentyInputIdentifierArray(input map[string]any, name string) ([]string, error) {
	items, ok := input[name].([]any)
	if !ok || len(items) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		identifier, ok := agentyOptionalIdentifier(item)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s[] is required.", name)
		}
		out = append(out, identifier)
	}

	return out, nil
}

func agentyInputInteger(input map[string]any, name string) (int, error) {
	value, ok, err := providers.ProviderOptionalInt(input, name)
	if err != nil {
		return 0, err
	}
	if !ok {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
	}

	return value, nil
}

func agentyPagination(input map[string]any) url.Values {
	query := url.Values{}
	for _, key := range []string{"limit", "offset", "sort", "order"} {
		agentyCopyParam(query, input, key)
	}

	return query
}

func agentyOffsetLimit(input map[string]any) url.Values {
	query := url.Values{}
	for _, key := range []string{"limit", "offset"} {
		agentyCopyParam(query, input, key)
	}

	return query
}

func agentyCopyParam(query url.Values, input map[string]any, key string) {
	switch value := input[key].(type) {
	case string:
		if text := strings.TrimSpace(value); text != "" {
			query.Set(key, text)
		}
	case float64:
		query.Set(key, strconv.FormatFloat(value, 'f', -1, 64))
	case int:
		query.Set(key, strconv.Itoa(value))
	case bool:
		query.Set(key, strconv.FormatBool(value))
	}
}

func agentyPagedCollection(payload any, collection string) (any, error) {
	record := agentyUnwrap(payload)
	items := []any{}
	if entries, ok := record["result"].([]any); ok {
		for _, entry := range entries {
			item, ok := entry.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "result[] was not an object.")
			}
			items = append(items, item)
		}
	}
	total, err := agentyRequiredInteger(record["total"], "total")
	if err != nil {
		return nil, err
	}
	limit, err := agentyRequiredInteger(record["limit"], "limit")
	if err != nil {
		return nil, err
	}
	offset, err := agentyRequiredInteger(record["offset"], "offset")
	if err != nil {
		return nil, err
	}
	returned, err := agentyRequiredInteger(record["returned"], "returned")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"total": total, "limit": limit, "offset": offset, "returned": returned,
		collection: items,
	}, nil
}

func agentyResultCollection(payload any) (any, error) {
	record := agentyUnwrap(payload)
	items := []any{}
	if entries, ok := record["result"].([]any); ok {
		for _, entry := range entries {
			item, ok := entry.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "result[] was not an object.")
			}
			items = append(items, item)
		}
	}
	total, err := agentyRequiredInteger(record["total"], "total")
	if err != nil {
		return nil, err
	}
	limit, err := agentyRequiredInteger(record["limit"], "limit")
	if err != nil {
		return nil, err
	}
	offset, err := agentyRequiredInteger(record["offset"], "offset")
	if err != nil {
		return nil, err
	}
	returned, err := agentyRequiredInteger(record["returned"], "returned")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"total": total, "limit": limit, "offset": offset, "returned": returned,
		"result": items,
	}, nil
}

func agentyMessage(payload any) (any, error) {
	record := agentyUnwrap(payload)
	message := ""
	for _, key := range []string{"message", "status_message", "statusMessage"} {
		if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
			message = strings.TrimSpace(text)
			break
		}
	}
	message, err := agentyRequiredString(message, "message")
	if err != nil {
		return nil, err
	}
	out := map[string]any{"message": message}
	for _, key := range []string{"status_code", "statusCode"} {
		if status, ok := agentyIntegerValue(record[key]); ok {
			out["statusCode"] = status
			break
		}
	}

	return out, nil
}

func agentyOmit(input map[string]any, keys ...string) map[string]any {
	omitted := make(map[string]bool, len(keys))
	for _, key := range keys {
		omitted[key] = true
	}
	out := make(map[string]any, len(input))
	for key, value := range input {
		if !omitted[key] {
			out[key] = value
		}
	}

	return out
}

func agentyExportFilename(input map[string]any) string {
	if name := agentyInputString(input, "filename"); name != "" {
		return name
	}
	switch strings.ToLower(agentyInputString(input, "format")) {
	case "json":
		return "output.json"
	case "tsv":
		return "output.tsv"
	default:
		return "output.csv"
	}
}

func agentyTruncate(value string, limit int) string {
	if len(value) <= limit {
		return value
	}

	return value[:limit]
}

// agentyProxy forwards caller requests to the Agenty API with the
// connection's key, reusing the bounded generic proxy.
type agentyProxy struct {
	forward *providers.HTTPProxyExecutor
}

func NewAgentyProxy() *agentyProxy {
	return &agentyProxy{
		forward: &providers.HTTPProxyExecutor{
			MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
			Authorize: func(apiKey string) (string, string) {
				return "x-agenty-apikey", apiKey
			},
		},
	}
}

func (p *agentyProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "Agenty")
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": agentyAPIBaseURL, "apiKey": apiKey})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Agenty Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return p.forward.Proxy(ctx, req)
}
