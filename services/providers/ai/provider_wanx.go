package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const wanxAPIBaseURL = "https://dashscope.aliyuncs.com/api/v1"

type WanxRoute struct {
	Method        string
	Path          string
	PathKeys      []string
	PathMap       map[string]string
	Query         []string
	QueryMap      map[string]string
	FixedQuery    map[string]string
	Body          []string
	BodyMap       map[string]string
	FixedBody     map[string]any
	BodyObject    string
	ExtraRequired []string
	OutputKey     string
	QueryJSON     []string
	QueryCSV      []string
	BodyCSV       []string
}

var wanxRequiredFields = map[string][]string{
	"wanx.generate_image":          []string{"prompt"},
	"wanx.get_video_generation":    []string{"taskId"},
	"wanx.submit_video_generation": nil,
}

var wanxRoutes = map[string]WanxRoute{
	"wanx.generate_image": {
		Method: "POST",
		Path:   "/services/aigc/multimodal-generation/generation",
	},
	"wanx.get_video_generation": {
		Method:   "GET",
		Path:     "/tasks/{taskId}",
		PathKeys: []string{"taskId"},
	},
	"wanx.submit_video_generation": {
		Method: "POST",
		Path:   "/services/aigc/video-generation/video-synthesis",
	},
}

type WanxExecutor struct {
	client  *http.Client
	baseURL string
}

func NewWanxExecutor() *WanxExecutor {
	return &WanxExecutor{client: http.DefaultClient, baseURL: wanxAPIBaseURL}
}

func (e *WanxExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := wanxRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, err := providers.ProviderAPIKey(req.Credentials, "wanx", true)
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range wanxRequiredFields[req.ActionID] {
		if err := wanxRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := wanxRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := wanxPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := wanxPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+segment+"}", value)
	}
	query := url.Values{}
	for key, value := range route.FixedQuery {
		query.Set(key, value)
	}
	for _, key := range route.Query {
		if value, ok := input[key]; ok && value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	for key, field := range route.QueryMap {
		if value, ok := input[field]; ok && value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	for _, key := range route.QueryJSON {
		if value, ok := input[key]; ok && value != nil {
			encoded, err := json.Marshal(value)
			if err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be JSON-serializable.", key)
			}
			query.Set(key, string(encoded))
		}
	}

	for _, key := range route.QueryCSV {
		if value, ok := input[key]; ok && value != nil {
			if items, ok := value.([]any); ok {
				parts := make([]string, 0, len(items))
				for _, item := range items {
					parts = append(parts, providers.ProviderStringValue(item))
				}
				query.Set(key, strings.Join(parts, ","))
			} else {
				query.Set(key, providers.ProviderStringValue(value))
			}
		}
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	method := route.Method
	if method == "" {
		method = http.MethodGet
	}
	headers := map[string]string{"accept": "application/json", "authorization": "Bearer " + secret}
	if req.ActionID == "wanx.submit_video_generation" {
		headers["x-dashscope-async"] = "enable"
	}

	body, err := wanxBody(req.ActionID, input)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, providers.ProviderJSONErrorMessage(raw, "message", "error")), secret)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "wanx"+" returned invalid JSON."), secret)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "wanx"+" returned invalid JSON."), secret)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func wanxBuildBody(input map[string]any, route WanxRoute, secret string) (any, error) {
	var payload map[string]any
	if route.BodyObject != "" {
		value, ok := input[route.BodyObject].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an object.", route.BodyObject)
		}
		payload = map[string]any{}
		for k, v := range value {
			payload[k] = v
		}
	} else {
		payload = map[string]any{}
	}
	for key, value := range route.FixedBody {
		payload[key] = value
	}
	for _, key := range route.Body {
		if value, ok := input[key]; ok && value != nil {
			payload[key] = value
		}
	}
	for key, field := range route.BodyMap {
		if value, ok := input[field]; ok && value != nil {
			payload[key] = value
		}
	}
	for _, key := range route.BodyCSV {
		if value, ok := payload[key].([]any); ok {
			parts := make([]string, 0, len(value))
			for _, item := range value {
				parts = append(parts, providers.ProviderStringValue(item))
			}
			payload[key] = strings.Join(parts, ",")
		}
	}

	if len(payload) == 0 {
		return nil, nil
	}
	return payload, nil
}

func wanxRequireField(input map[string]any, name string) error {
	value, ok := input[name]
	if !ok || value == nil {
		return contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
	}
	switch typed := value.(type) {
	case string:
		if strings.TrimSpace(typed) == "" {
			return contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
		}
	case []any:
		if len(typed) == 0 {
			return contract.Errorf(contract.ErrInvalidInput, "%s must not be empty.", name)
		}
	case map[string]any:
		if len(typed) == 0 {
			return contract.Errorf(contract.ErrInvalidInput, "%s must not be empty.", name)
		}
	}
	return nil
}

func wanxPathValue(input map[string]any, name string) (string, error) {
	if err := wanxRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func wanxStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}

func wanxBody(action string, input map[string]any) (any, error) {
	switch action {
	case "wanx.generate_image":
		prompt, err := providers.ProviderInputString(input, "prompt")
		if err != nil {
			return nil, err
		}
		content := []any{map[string]any{"text": prompt}}
		for _, image := range wanxStringSlice(input["images"]) {
			content = append(content, map[string]any{"image": image})
		}
		params := map[string]any{
			"size":          "2K",
			"n":             1,
			"prompt_extend": true,
			"watermark":     false,
		}
		if v := providers.ProviderStringOrEmpty(input["size"]); v != "" {
			params["size"] = v
		}
		if v, ok, err := providers.ProviderOptionalInt(input, "imageCount"); err != nil {
			return nil, err
		} else if ok {
			params["n"] = v
		}
		if v := providers.ProviderStringOrEmpty(input["negativePrompt"]); v != "" {
			params["negative_prompt"] = v
		}
		if v, ok, err := providers.ProviderOptionalBool(input, "promptExtend"); err != nil {
			return nil, err
		} else if ok {
			params["prompt_extend"] = v
		}
		if v, ok, err := providers.ProviderOptionalBool(input, "watermark"); err != nil {
			return nil, err
		} else if ok {
			params["watermark"] = v
		}
		if v, ok, err := providers.ProviderOptionalInt(input, "seed"); err != nil {
			return nil, err
		} else if ok {
			params["seed"] = v
		}
		return map[string]any{
			"model":      wanxStringOr(input["model"], "wanx-image"),
			"input":      map[string]any{"messages": []any{map[string]any{"role": "user", "content": content}}},
			"parameters": params,
		}, nil
	case "wanx.submit_video_generation":
		inputMap := map[string]any{}
		if v := providers.ProviderStringOrEmpty(input["prompt"]); v != "" {
			inputMap["prompt"] = v
		}
		if media, ok := input["media"].([]any); ok {
			items := make([]any, 0, len(media))
			for _, raw := range media {
				record, ok := raw.(map[string]any)
				if !ok {
					return nil, contract.Errorf(contract.ErrInvalidInput, "media items must be objects.")
				}
				typ := providers.ProviderStringOrEmpty(record["type"])
				url := providers.ProviderStringOrEmpty(record["url"])
				if typ == "" || url == "" {
					return nil, contract.Errorf(contract.ErrInvalidInput, "media items require type and url.")
				}
				items = append(items, map[string]any{"type": typ, "url": url})
			}
			inputMap["media"] = items
		}
		params := map[string]any{
			"resolution":    "1080P",
			"ratio":         "adaptive",
			"duration":      5,
			"audio":         true,
			"prompt_extend": true,
			"watermark":     false,
		}
		if v := providers.ProviderStringOrEmpty(input["resolution"]); v != "" {
			params["resolution"] = v
		}
		if v := providers.ProviderStringOrEmpty(input["ratio"]); v != "" {
			params["ratio"] = v
		}
		if v, ok, err := providers.ProviderOptionalInt(input, "duration"); err != nil {
			return nil, err
		} else if ok {
			params["duration"] = v
		}
		if v, ok, err := providers.ProviderOptionalBool(input, "audio"); err != nil {
			return nil, err
		} else if ok {
			params["audio"] = v
		}
		if v, ok, err := providers.ProviderOptionalBool(input, "promptExtend"); err != nil {
			return nil, err
		} else if ok {
			params["prompt_extend"] = v
		}
		if v, ok, err := providers.ProviderOptionalBool(input, "watermark"); err != nil {
			return nil, err
		} else if ok {
			params["watermark"] = v
		}
		if v, ok, err := providers.ProviderOptionalInt(input, "seed"); err != nil {
			return nil, err
		} else if ok {
			params["seed"] = v
		}
		return map[string]any{
			"model":      wanxStringOr(input["model"], "wanx-video"),
			"input":      inputMap,
			"parameters": params,
		}, nil
	default:
		return nil, nil
	}
}

func wanxStringOr(value any, fallback string) string {
	if s := providers.ProviderStringOrEmpty(value); s != "" {
		return s
	}
	return fallback
}

func wanxStringSlice(value any) []string {
	items, ok := value.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		if s := providers.ProviderStringOrEmpty(item); s != "" {
			out = append(out, s)
		}
	}
	return out
}
