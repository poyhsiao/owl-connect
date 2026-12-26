package ai

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	qianfanDefaultOrigin = "https://qianfan.baidubce.com"
	qianfanDefaultBase   = qianfanDefaultOrigin + "/v2"
)

type qianfanExecutor struct {
	client    *http.Client
	baseURL   string
	originURL string
}

func NewQianfanExecutor() *qianfanExecutor {
	return &qianfanExecutor{client: http.DefaultClient, baseURL: qianfanDefaultBase, originURL: qianfanDefaultOrigin}
}

type qianfanRoute struct {
	method    string
	path      string
	origin    bool
	body      bool
	query     []string
	required  []string
	defaults  map[string]any
	noStream  bool
	text      bool
	multipart bool
	pathKey   string
	suffix    string
}

var qianfanRoutes = map[string]qianfanRoute{
	"qianfan.list_models":                  {path: "/models"},
	"qianfan.create_completion":            {method: http.MethodPost, path: "/completions", body: true, noStream: true},
	"qianfan.create_chat_completion":       {method: http.MethodPost, path: "/chat/completions", body: true, noStream: true},
	"qianfan.create_ai_search_completion":  {method: http.MethodPost, path: "/ai_search/chat/completions", body: true, noStream: true},
	"qianfan.create_embeddings":            {method: http.MethodPost, path: "/embeddings", body: true},
	"qianfan.rerank":                       {method: http.MethodPost, path: "/rerank", body: true},
	"qianfan.run_paddleocr_vl":             {method: http.MethodPost, path: "/ocr/paddleocr", body: true, defaults: map[string]any{"model": "paddleocr-vl-0.9b"}},
	"qianfan.run_pp_structure_v3":          {method: http.MethodPost, path: "/ocr/paddleocr", body: true, defaults: map[string]any{"model": "pp-structurev3"}},
	"qianfan.create_image_generation":      {method: http.MethodPost, path: "/images/generations", body: true},
	"qianfan.create_air_image_generation":  {method: http.MethodPost, path: "/musesteamer/images/generations", body: true, defaults: map[string]any{"model": "musesteamer-air-image"}},
	"qianfan.create_video_generation_task": {method: http.MethodPost, path: "/video/generations", origin: true, body: true},
	"qianfan.get_video_generation_task":    {path: "/video/generations", origin: true, query: []string{"task_id"}, required: []string{"task_id"}},
	"qianfan.cancel_video_generation_task": {method: http.MethodDelete, path: "/video/generations", origin: true, query: []string{"task_id"}, required: []string{"task_id"}},
	"qianfan.list_video_generation_tasks":  {path: "/video/generations/list", origin: true, query: []string{"page_num", "page_size", "status", "task_ids", "model_name", "start_time", "end_time"}},
	"qianfan.upload_file":                  {method: http.MethodPost, path: "/files", multipart: true},
	"qianfan.list_files":                   {path: "/files", query: []string{"purpose", "limit", "after", "before"}},
	"qianfan.get_file_content":             {path: "/files/", pathKey: "file_id", suffix: "/content", required: []string{"file_id"}, text: true},
	"qianfan.create_batch":                 {method: http.MethodPost, path: "/batches", body: true},
	"qianfan.cancel_batch":                 {method: http.MethodPost, path: "/batches/", pathKey: "batch_id", suffix: "/cancel", required: []string{"batch_id"}},
	"qianfan.get_batch":                    {path: "/batches/", pathKey: "batch_id", required: []string{"batch_id"}},
	"qianfan.list_batches":                 {path: "/batches", query: []string{"limit", "after", "before"}},
	"qianfan.create_response":              {method: http.MethodPost, path: "/responses", body: true, noStream: true},
	"qianfan.get_response":                 {path: "/responses/", pathKey: "response_id", required: []string{"response_id"}},
	"qianfan.delete_response":              {method: http.MethodDelete, path: "/responses/", pathKey: "response_id", required: []string{"response_id"}},
	"qianfan.list_response_input_items":    {path: "/responses/", pathKey: "response_id", query: []string{"after", "before", "limit", "order"}, required: []string{"response_id"}, suffix: "/input_items"},
}

func (e *qianfanExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := qianfanRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Baidu Qianfan", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	if route.noStream {
		if stream, _, err := providers.ProviderOptionalBool(input, "stream"); err != nil {
			return nil, err
		} else if stream {
			return nil, contract.Errorf(contract.ErrInvalidInput, "stream=true is not supported by connector actions.")
		}
	}
	for _, name := range route.required {
		if _, err := providers.ProviderInputString(input, name); err != nil {
			return nil, err
		}
	}
	path := route.path
	if route.pathKey != "" {
		id, _ := providers.ProviderInputString(input, route.pathKey)
		path += providers.JSEncode(id)
	}
	path += route.suffix
	query := url.Values{}
	for _, key := range route.query {
		value, ok := input[key]
		if !ok || value == nil {
			continue
		}
		if key == "status" {
			query.Set("filter.status", providers.ProviderStringValue(value))
			continue
		}
		if key == "task_ids" {
			if list, ok := value.([]any); ok {
				parts := make([]string, 0, len(list))
				for _, item := range list {
					parts = append(parts, providers.ProviderStringValue(item))
				}
				query.Set("filter.task_ids", strings.Join(parts, ","))
			}
			continue
		}
		if key == "model_name" || key == "start_time" || key == "end_time" {
			query.Set("filter."+key, providers.ProviderStringValue(value))
			continue
		}
		query.Set(key, providers.ProviderStringValue(value))
	}
	base := e.baseURL
	if route.origin {
		base = e.originURL
	}
	target := strings.TrimRight(base, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	call := providers.ProviderCall{
		Method:  route.method,
		URL:     target,
		Headers: map[string]string{"Authorization": auth.HeaderValue, "content-type": "application/json"},
	}
	if call.Method == "" {
		call.Method = http.MethodGet
	}
	if route.body {
		body := map[string]any{}
		for key, value := range route.defaults {
			body[key] = value
		}
		for key, value := range input {
			if key == "stream_options" || key == "stream" {
				continue
			}
			if value != nil {
				body[key] = value
			}
		}
		call.Body = body
	}
	if route.multipart {
		form, err := qianfanUploadForm(input)
		if err != nil {
			return nil, err
		}
		call.Multipart = form
		delete(call.Headers, "content-type")
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(qianfanStatusError(status, raw), secret)
	}
	if route.text {
		return map[string]any{"content": string(raw)}, nil
	}
	if status == http.StatusNoContent || len(strings.TrimSpace(string(raw))) == 0 {
		return map[string]any{}, nil
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Baidu Qianfan returned invalid JSON."), secret)
	}
	return payload, nil
}

func qianfanUploadForm(input map[string]any) (*providers.MultipartBody, error) {
	file, ok := input["file"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "file object with filename and content is required.")
	}
	content, ok := file["content"].(string)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "file.content must be a string.")
	}
	filename := providers.ProviderOptionalString(file, "filename")
	if filename == "" {
		filename = "upload.txt"
	}
	parts := []providers.MultipartPart{{Name: "file", FileName: filename, Content: []byte(content)}}
	if purpose := providers.ProviderOptionalString(input, "purpose"); purpose != "" {
		parts = append(parts, providers.MultipartPart{Name: "purpose", Content: []byte(purpose)})
	}
	return &providers.MultipartBody{Parts: parts}, nil
}

func qianfanStatusError(status int, raw []byte) error {
	message := providers.ProviderJSONErrorMessage(raw, "message", "error_msg", "msg", "error")
	if record, err := providers.ProviderJSONValue(raw); err == nil {
		if object, ok := record.(map[string]any); ok {
			if nested, ok := object["error"].(map[string]any); ok {
				if text := providers.ProviderErrorMessage(nested); text != "" {
					message = text
				}
			}
		}
	}
	if status == http.StatusTooManyRequests {
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	}
	if status == http.StatusBadRequest || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", qianfanMessageOrDefault(message, status))
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden || status >= 500 {
		return providers.ProviderStatusError(http.StatusBadGateway, message)
	}
	return providers.ProviderStatusError(status, message)
}

func qianfanMessageOrDefault(message string, status int) string {
	if message == "" {
		return fmt.Sprintf("Baidu Qianfan request failed with HTTP %d.", status)
	}
	return message
}
