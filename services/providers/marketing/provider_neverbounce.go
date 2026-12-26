package marketing

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const neverbounceAPIBaseURL = "https://api.neverbounce.com/v4.2"

type neverbounceExecutor struct {
	client  *http.Client
	baseURL string
}

func NewNeverbounceExecutor() *neverbounceExecutor {
	return &neverbounceExecutor{client: http.DefaultClient, baseURL: neverbounceAPIBaseURL}
}

var neverbounceActionNames = map[string]bool{
	"neverbounce.get_account_info":     true,
	"neverbounce.single_check":         true,
	"neverbounce.create_job":           true,
	"neverbounce.parse_job":            true,
	"neverbounce.start_job":            true,
	"neverbounce.get_job_status":       true,
	"neverbounce.get_job_results":      true,
	"neverbounce.download_job_results": true,
}

func (e *neverbounceExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !neverbounceActionNames[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "NeverBounce")
	if err != nil {
		return nil, err
	}

	if req.ActionID == "neverbounce.download_job_results" {
		return e.downloadResults(ctx, apiKey, req.Input)
	}

	method := http.MethodGet
	path := ""
	query := url.Values{}
	form := url.Values{}
	switch req.ActionID {
	case "neverbounce.get_account_info":
		path = "/account/info"
	case "neverbounce.single_check":
		path = "/single/check"
		email, err := providers.ProviderInputString(req.Input, "email")
		if err != nil {
			return nil, err
		}
		query.Set("email", email)
		neverbounceFlag(query, req.Input, "address_info", "1", "0")
		neverbounceFlag(query, req.Input, "credits_info", "1", "0")
		neverbounceInt(query, req.Input, "timeout")
	case "neverbounce.create_job":
		method, path = http.MethodPost, "/jobs/create"
		location, err := providers.ProviderInputString(req.Input, "input_location")
		if err != nil {
			return nil, err
		}
		if location != "remote_url" && location != "supplied" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "input_location must be remote_url or supplied.")
		}
		form.Set("input_location", location)
		if location == "remote_url" {
			value, err := providers.ProviderInputString(req.Input, "input")
			if err != nil {
				return nil, err
			}
			form.Set("input", value)
		} else {
			rows, ok := req.Input["input"].([]any)
			if !ok || len(rows) == 0 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "input must be a non-empty array for supplied jobs.")
			}
			raw, err := json.Marshal(rows)
			if err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "input is not JSON serializable.")
			}
			form.Set("input", string(raw))
		}
		neverbounceOptionalString(form, req.Input, "filename")
		neverbounceFlag(form, req.Input, "auto_parse", "true", "false")
		neverbounceFlag(form, req.Input, "auto_start", "true", "false")
		neverbounceFlag(form, req.Input, "run_sample", "true", "false")
		neverbounceFlag(form, req.Input, "allow_manual_review", "true", "false")
		neverbounceOptionalString(form, req.Input, "callback_url")
		if meta, ok := req.Input["request_meta_data"].(map[string]any); ok {
			if value, ok := meta["leverage_historical_data"].(bool); ok {
				form.Set("request_meta_data[leverage_historical_data]", strconv.FormatBool(value))
			}
		}
		if headers, ok := req.Input["callback_headers"].(map[string]any); ok {
			for key, value := range headers {
				if text, ok := value.(string); ok && text != "" {
					form.Set("callback_headers["+key+"]", text)
				}
			}
		}
	case "neverbounce.parse_job", "neverbounce.start_job":
		method, path = http.MethodPost, "/jobs/parse"
		if req.ActionID == "neverbounce.start_job" {
			path = "/jobs/start"
		}
		jobID, err := neverbounceJobID(req.Input)
		if err != nil {
			return nil, err
		}
		form.Set("job_id", jobID)
		if req.ActionID == "neverbounce.parse_job" {
			neverbounceFlag(form, req.Input, "auto_start", "true", "false")
		} else {
			neverbounceFlag(form, req.Input, "run_sample", "true", "false")
		}
	case "neverbounce.get_job_status", "neverbounce.get_job_results":
		jobID, err := neverbounceJobID(req.Input)
		if err != nil {
			return nil, err
		}
		if req.ActionID == "neverbounce.get_job_status" {
			path = "/jobs/status"
		} else {
			path = "/jobs/results"
			neverbounceInt(query, req.Input, "page")
			neverbounceInt(query, req.Input, "items_per_page")
		}
		query.Set("job_id", jobID)
	}

	call := providers.ProviderCall{
		Method:  method,
		URL:     e.baseURL + path,
		Headers: map[string]string{"accept": "application/json"},
	}
	if method == http.MethodGet {
		query.Set("key", apiKey)
		call.URL += "?" + query.Encode()
	} else {
		form.Set("key", apiKey)
		call.Form = form
		call.Headers["content-type"] = "application/x-www-form-urlencoded;charset=UTF-8"
	}
	value, err := providers.ProviderRequestJSON(ctx, e.client, call, apiKey)
	if err != nil {
		return nil, err
	}
	if object, ok := value.(map[string]any); ok && strings.EqualFold(providers.ProviderOptionalString(object, "status"), "success") {
		return object, nil
	}
	return nil, providers.ProviderRedactError(
		providers.ProviderStatusError(http.StatusBadRequest, providers.ProviderRedactKey(providers.ProviderErrorDetail([]byte(neverbounceStatusJSON(value)), http.StatusBadRequest), apiKey)),
		apiKey,
	)
}

func neverbounceStatusJSON(value any) string {
	raw, _ := json.Marshal(value)
	return string(raw)
}

func (e *neverbounceExecutor) downloadResults(ctx context.Context, apiKey string, input map[string]any) (any, error) {
	jobID, err := neverbounceJobID(input)
	if err != nil {
		return nil, err
	}
	query := url.Values{}
	query.Set("key", apiKey)
	query.Set("job_id", jobID)
	for _, name := range []string{
		"valids", "invalids", "catchalls", "unknowns", "disposables", "include_duplicates",
		"only_duplicates", "only_bad_syntax", "email_status", "email_status_int", "has_dns_info",
		"has_mail_server", "mail_server_reachable", "free_email_host", "role_account", "addr",
		"alias", "host", "fqdn", "subdomain", "domain", "tld", "network", "bad_syntax",
	} {
		neverbounceFlag(query, input, name, "1", "0")
	}
	neverbounceOptionalString(query, input, "binary_operators_type")
	neverbounceOptionalString(query, input, "line_feed_type")

	var headers http.Header
	call := providers.ProviderCall{
		Method:         http.MethodGet,
		URL:            e.baseURL + "/jobs/download?" + query.Encode(),
		Headers:        map[string]string{"accept": "text/csv, text/plain, */*"},
		ResponseHeader: &headers,
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	if status < http.StatusOK || status >= http.StatusMultipleChoices {
		return nil, providers.ProviderRedactError(
			providers.ProviderStatusError(status, providers.ProviderRedactKey(providers.ProviderErrorDetail(raw, status), apiKey)),
			apiKey,
		)
	}
	filename := neverbounceFilename(headers.Get("content-disposition"))
	if filename == "" {
		filename = "neverbounce-" + jobID + ".csv"
	}
	contentType := headers.Get("content-type")
	if contentType == "" {
		contentType = "text/csv"
	}

	return map[string]any{"filename": filename, "content_type": contentType, "csv": string(raw)}, nil
}

func neverbounceFilename(value string) string {
	if value == "" {
		return ""
	}
	for _, prefix := range []string{"filename*=UTF-8''", "filename=\""} {
		if idx := strings.Index(strings.ToLower(value), strings.ToLower(prefix)); idx >= 0 {
			rest := value[idx+len(prefix):]
			if strings.HasPrefix(prefix, "filename=\"") {
				if end := strings.Index(rest, "\""); end >= 0 {
					return rest[:end]
				}
			} else if end := strings.Index(rest, ";"); end >= 0 {
				unescaped, err := url.PathUnescape(rest[:end])
				if err == nil {
					return unescaped
				}
				return rest[:end]
			} else {
				unescaped, err := url.PathUnescape(rest)
				if err == nil {
					return unescaped
				}
				return rest
			}
		}
	}
	return ""
}

func neverbounceJobID(input map[string]any) (string, error) {
	id, ok, err := providers.ProviderOptionalInt(input, "job_id")
	if err != nil || !ok || id <= 0 {
		return "", contract.Errorf(contract.ErrInvalidInput, "job_id must be a positive integer.")
	}

	return strconv.Itoa(id), nil
}

func neverbounceOptionalString(values url.Values, input map[string]any, name string) {
	if value := providers.ProviderOptionalString(input, name); value != "" {
		values.Set(name, value)
	}
}

func neverbounceInt(values url.Values, input map[string]any, name string) {
	if value, ok, err := providers.ProviderOptionalInt(input, name); err == nil && ok {
		values.Set(name, strconv.Itoa(value))
	}
}

func neverbounceFlag(values url.Values, input map[string]any, name, yes, no string) {
	if value, ok := input[name].(bool); ok {
		if value {
			values.Set(name, yes)
		} else {
			values.Set(name, no)
		}
	}
}
