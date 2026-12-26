package ai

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

const topazBaseURL = "https://api.topazlabs.com"

var topazImageFields = map[string]string{
	"imageUrl": "source_url", "sourceId": "source_id", "model": "model",
	"outputWidth": "output_width", "outputHeight": "output_height",
	"outputFormat": "output_format", "cropToFill": "crop_to_fill", "webhookUrl": "webhook_url",
}

var topazImageOperations = map[string]string{
	"topaz.submit_image_enhancement":            "enhance",
	"topaz.submit_generative_image_enhancement": "enhance-gen",
	"topaz.submit_image_sharpening":             "sharpen",
	"topaz.submit_generative_image_sharpening":  "sharpen-gen",
	"topaz.submit_image_denoising":              "denoise",
	"topaz.submit_image_restoration":            "restore-gen",
	"topaz.submit_image_lighting":               "lighting",
	"topaz.submit_image_matting":                "matting",
	"topaz.submit_image_tool":                   "tool",
}

type topazEndpoint struct {
	method     string
	path       string
	mode       string
	arrayField string
}

var topazEndpoints = map[string]topazEndpoint{
	"topaz.list_image_jobs":               {method: http.MethodGet, path: "/image/v1/status", mode: "imageList", arrayField: "data"},
	"topaz.delete_image_job_status":       {method: http.MethodDelete, path: "/image/v1/status/{processId}", mode: "ack"},
	"topaz.delete_all_image_job_statuses": {method: http.MethodDelete, path: "/image/v1/status", mode: "ack"},
	"topaz.get_image_input_download":      {method: http.MethodGet, path: "/image/v1/download/input/{processId}"},
	"topaz.estimate_image":                {method: http.MethodPost, path: "/image/v1/estimate", mode: "estimate"},
	"topaz.estimate_generative_image":     {method: http.MethodPost, path: "/image/v1/estimate-gen", mode: "estimate"},
	"topaz.estimate_images_bulk":          {method: http.MethodPost, path: "/image/v1/estimate-bulk", mode: "bulk", arrayField: "results"},
	"topaz.get_video_system_status":       {method: http.MethodGet, path: "/video/status"},
	"topaz.create_video_request":          {method: http.MethodPost, path: "/video/"},
	"topaz.accept_video_request":          {method: http.MethodPatch, path: "/video/{requestId}/accept"},
	"topaz.complete_video_upload":         {method: http.MethodPatch, path: "/video/{requestId}/complete-upload/"},
	"topaz.estimate_video_cancellation":   {method: http.MethodGet, path: "/video/{requestId}/cancel-estimate"},
	"topaz.delete_video_files":            {method: http.MethodDelete, path: "/video/{requestId}/media", mode: "ack"},
	"topaz.get_video_request":             {method: http.MethodGet, path: "/video/{requestId}"},
	"topaz.get_video_metrics":             {method: http.MethodGet, path: "/video/{requestId}/metrics"},
	"topaz.list_video_requests":           {method: http.MethodGet, path: "/video/history", mode: "query"},
	"topaz.get_credit_usage":              {method: http.MethodGet, path: "/account/v1/credit-usage", mode: "query"},
	"topaz.get_credit_balance":            {method: http.MethodGet, path: "/account/v1/credits/balance"},
	"topaz.cancel_image_job":              {method: http.MethodDelete, path: "/image/v1/cancel/{processId}", mode: "ack"},
	"topaz.submit_video_enhancement":      {method: http.MethodPost, path: "/video/express"},
	"topaz.cancel_video_job":              {method: http.MethodDelete, path: "/video/{requestId}", mode: "ack"},
	"topaz.get_video_job":                 {method: http.MethodGet, path: "/video/{requestId}/status"},
	"topaz.get_image_job":                 {method: http.MethodGet, path: "/image/v1/status/{processId}"},
	"topaz.get_image_download":            {method: http.MethodGet, path: "/image/v1/download/{processId}"},
}

type topazExecutor struct {
	client  *http.Client
	baseURL string
}

func NewTopazExecutor() *topazExecutor {
	return &topazExecutor{client: http.DefaultClient, baseURL: topazBaseURL}
}

func (e *topazExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	secret, err := providers.ParseAPIKeyCredential(req.Credentials, "Topaz")
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	data := map[string]any{}
	for key, value := range input {
		data[key] = value
	}
	if source, ok := data["source"].(map[string]any); ok {
		if container, ok := source["container"].(string); ok {
			copySource := map[string]any{}
			for k, v := range source {
				copySource[k] = v
			}
			copySource["container"] = strings.ToLower(container)
			data["source"] = copySource
		}
	}
	if output, ok := data["output"].(map[string]any); ok {
		if encoder, ok := output["videoEncoder"].(string); ok {
			canonical := encoder
			for _, candidate := range []string{"AV1", "H264", "H265", "ProRes", "VP9"} {
				if strings.EqualFold(candidate, encoder) {
					canonical = candidate
					break
				}
			}
			copyOutput := map[string]any{}
			for k, v := range output {
				copyOutput[k] = v
			}
			copyOutput["videoEncoder"] = canonical
			data["output"] = copyOutput
		}
	}

	if operation, ok := topazImageOperations[req.ActionID]; ok {
		form, err := topazImageForm(data)
		if err != nil {
			return nil, err
		}
		record, err := e.request(ctx, secret, http.MethodPost, "/image/v1/"+operation+"/async", form, false, "")
		if err != nil {
			return nil, err
		}
		return topazRequireString(record, "process_id")
	}

	endpoint, ok := topazEndpoints[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	parameters := map[string]any{}
	for key, value := range data {
		parameters[key] = value
	}
	path := endpoint.path
	for _, field := range []string{"processId", "requestId"} {
		placeholder := "{" + field + "}"
		if strings.Contains(path, placeholder) {
			value, ok := parameters[field]
			if !ok || value == nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s is required.", field)
			}
			path = strings.ReplaceAll(path, placeholder, providers.JSEncode(providers.ProviderQueryString(value)))
			delete(parameters, field)
		}
	}
	if req.ActionID == "topaz.get_credit_usage" {
		start, _ := parameters["start_date"].(string)
		end, _ := parameters["end_date"].(string)
		if start != "" && end != "" && end < start {
			return nil, contract.Errorf(contract.ErrInvalidInput, "end_date must be on or after start_date.")
		}
	}
	if endpoint.mode == "imageList" && parameters["paginated"] == nil {
		parameters["paginated"] = true
	}
	if endpoint.mode == "query" || endpoint.mode == "imageList" {
		query := url.Values{}
		for name, value := range parameters {
			if value == nil {
				continue
			}
			items := []any{value}
			if array, ok := value.([]any); ok {
				items = array
			}
			for _, item := range items {
				query.Add(name, providers.ProviderQueryString(item))
			}
		}
		if len(query) > 0 {
			path += "?" + query.Encode()
		}
	}

	var body any
	switch endpoint.mode {
	case "estimate":
		payload, err := topazEstimateBody(parameters)
		if err != nil {
			return nil, err
		}
		body = payload
	case "bulk":
		requests, ok := parameters["requests"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "requests must be an array of estimate parameters.")
		}
		payload := make([]any, 0, len(requests))
		for _, item := range requests {
			record, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "requests must contain objects.")
			}
			estimated, err := topazEstimateBody(record)
			if err != nil {
				return nil, err
			}
			payload = append(payload, estimated)
		}
		body = payload
	default:
		if endpoint.method == http.MethodPost || (endpoint.method == http.MethodPatch && req.ActionID == "topaz.complete_video_upload") {
			body = parameters
		}
	}

	record, err := e.request(ctx, secret, endpoint.method, path, body, endpoint.mode == "ack", endpoint.arrayField)
	if err != nil {
		return nil, err
	}
	switch {
	case req.ActionID == "topaz.get_image_input_download" || req.ActionID == "topaz.get_image_download" ||
		req.ActionID == "topaz.create_video_request" || req.ActionID == "topaz.submit_video_enhancement":
		field := "download_url"
		if req.ActionID == "topaz.create_video_request" || req.ActionID == "topaz.submit_video_enhancement" {
			field = "requestId"
		}
		return topazRequireString(record, field)
	case req.ActionID == "topaz.get_image_job" || req.ActionID == "topaz.get_video_job":
		return topazRequireString(record, "status")
	case endpoint.mode == "ack":
		record["accepted"] = true
		return record, nil
	default:
		return record, nil
	}
}

func (e *topazExecutor) request(ctx context.Context, secret, method, path string, body any, allowEmpty bool, arrayField string) (map[string]any, error) {
	target := strings.TrimRight(e.baseURL, "/") + "/" + strings.TrimLeft(path, "/")
	headers := map[string]string{"accept": "application/json", "X-API-Key": secret}
	call := providers.ProviderCall{Method: method, URL: target, Headers: headers}
	switch typed := body.(type) {
	case *providers.MultipartBody:
		call.Multipart = typed
	case nil:
	default:
		encoded, err := json.Marshal(typed)
		if err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Topaz request body could not be encoded.")
		}
		call.RawBody = string(encoded)
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status == http.StatusNoContent && allowEmpty {
		return map[string]any{}, nil
	}
	var payload any
	if len(strings.TrimSpace(string(raw))) > 0 {
		if err := json.Unmarshal(raw, &payload); err != nil {
			return nil, providers.ProviderRedactError(
				contract.Errorf(contract.ErrProviderRequest, "Topaz returned invalid JSON."), secret)
		}
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(topazStatusError(status, payload), secret)
	}
	if arrayField != "" {
		items, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Topaz %s response must be an array.", arrayField)
		}
		return map[string]any{arrayField: items}, nil
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Topaz response must be an object.")
	}
	return record, nil
}

func topazStatusError(status int, payload any) error {
	message := "Topaz request failed (" + strconv.Itoa(status) + ")"
	if record, ok := payload.(map[string]any); ok {
		code, _ := record["errorCode"].(string)
		text, _ := record["message"].(string)
		if code != "" || text != "" {
			message += ": " + code + ": " + text
			message = strings.ReplaceAll(message, ": : ", ": ")
		}
	}
	if status == http.StatusTooManyRequests {
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(http.StatusBadGateway, message)
}

func topazImageForm(input map[string]any) (*providers.MultipartBody, error) {
	settings, _ := input["modelSettings"].(map[string]any)
	parts := []providers.MultipartPart{}
	for key, value := range settings {
		if key == "image" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "modelSettings cannot override %s", key)
		}
		for _, field := range topazImageFields {
			if key == field {
				return nil, contract.Errorf(contract.ErrInvalidInput, "modelSettings cannot override %s", key)
			}
		}
		parts = append(parts, providers.MultipartPart{Name: key, Content: []byte(providers.ProviderQueryString(value))})
	}
	for key, field := range topazImageFields {
		if value, ok := input[key]; ok && value != nil {
			parts = append(parts, providers.MultipartPart{Name: field, Content: []byte(providers.ProviderQueryString(value))})
		}
	}
	return &providers.MultipartBody{Parts: parts}, nil
}

func topazEstimateBody(input map[string]any) (map[string]any, error) {
	out := map[string]any{}
	settings, _ := input["modelSettings"].(map[string]any)
	for field := range settings {
		switch field {
		case "category", "model", "input_height", "input_width", "output_height",
			"output_width", "crop_to_fill", "output_format":
			return nil, contract.Errorf(contract.ErrInvalidInput, "modelSettings cannot override %s", field)
		}
		out[field] = settings[field]
	}
	for key, value := range input {
		if key == "modelSettings" || value == nil {
			continue
		}
		out[key] = value
	}
	return out, nil
}

func topazRequireString(record map[string]any, field string) (any, error) {
	value, ok := record[field].(string)
	if !ok || strings.TrimSpace(value) == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Topaz response is missing %s.", field)
	}
	return record, nil
}
