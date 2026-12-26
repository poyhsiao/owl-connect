package productivity

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const gigasheetBaseURL = "https://api.gigasheet.com"

type gigasheetExecutor struct {
	client  *http.Client
	baseURL string
}

func NewGigasheetExecutor() *gigasheetExecutor {
	return &gigasheetExecutor{client: http.DefaultClient, baseURL: gigasheetBaseURL}
}

func (e *gigasheetExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	apiKey, err := providers.ResolveAPIKey(req.Credentials, "Gigasheet", providers.APIKeyHeader("X-GIGASHEET-TOKEN", ""))
	if err != nil {
		return nil, err
	}
	headers := map[string]string{"accept": "application/json", "X-GIGASHEET-TOKEN": apiKey.HeaderValue}
	var method, path string
	var query url.Values
	var body any
	var outputKey string
	switch req.ActionID {
	case "gigasheet.list_home_files":
		path, outputKey = "/library/home", "entries"
	case "gigasheet.list_exports":
		path, outputKey = "/library/exports", "entries"
		query = url.Values{}
		if v, ok, err := providers.ProviderOptionalInt(req.Input, "page"); err != nil {
			return nil, err
		} else if ok {
			if v < 0 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "page must be non-negative.")
			}
			query.Set("page", strconv.Itoa(v))
		}
		if v, ok, err := providers.ProviderOptionalInt(req.Input, "pageSize"); err != nil {
			return nil, err
		} else if ok {
			if v <= 0 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "pageSize must be positive.")
			}
			query.Set("pageSize", strconv.Itoa(v))
		}
	case "gigasheet.search_library":
		method, path, outputKey = http.MethodPost, "/library/search", "entries"
		body = gigasheetCompact(map[string]any{"searchTerm": req.Input["searchTerm"], "fields": req.Input["fields"]})
	case "gigasheet.get_library_path":
		handle, err := providers.ProviderInputString(req.Input, "handle")
		if err != nil {
			return nil, err
		}
		path, outputKey = "/library/path/"+providers.JSEncode(handle), "path"
	case "gigasheet.describe_dataset":
		handle, err := providers.ProviderInputString(req.Input, "handle")
		if err != nil {
			return nil, err
		}
		path, outputKey = "/dataset/"+providers.JSEncode(handle), "metadata"
	case "gigasheet.get_space_used":
		path = "/user/space-used"
	case "gigasheet.get_enrichment_credits":
		path, outputKey = "/user/enrichment-credits", "credits"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %q is not supported by gigasheet.", req.ActionID)
	}
	if method == "" {
		method = http.MethodGet
	}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	requestURL := e.baseURL + path
	if len(query) > 0 {
		requestURL += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{Method: method, URL: requestURL, Headers: headers, Body: body})
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey.HeaderValue)
	}
	payload, decodeErr := providers.ProviderJSONValue(raw)
	if decodeErr != nil {
		return nil, providers.ProviderRedactError(decodeErr, apiKey.HeaderValue)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(gigasheetError(status, payload), apiKey.HeaderValue)
	}
	switch outputKey {
	case "":
		number, ok := payload.(float64)
		if !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "invalid Gigasheet space usage response")
		}
		return map[string]any{"space_used": number}, nil
	case "entries", "path":
		items, ok := payload.([]any)
		if !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "invalid Gigasheet response")
		}
		return map[string]any{outputKey: items}, nil
	default:
		object, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "invalid Gigasheet response")
		}
		return map[string]any{outputKey: object}, nil
	}
}

func gigasheetCompact(fields map[string]any) map[string]any {
	out := make(map[string]any, len(fields))
	for key, value := range fields {
		if value == nil || value == "" {
			continue
		}
		out[key] = value
	}
	return out
}

func gigasheetError(status int, payload any) error {
	message := "Gigasheet request failed"
	switch typed := payload.(type) {
	case string:
		if strings.TrimSpace(typed) != "" {
			message = strings.TrimSpace(typed)
		}
	case map[string]any:
		for _, key := range []string{"message", "Message", "error", "detail", "details"} {
			if text, ok := typed[key].(string); ok && strings.TrimSpace(text) != "" {
				message = strings.TrimSpace(text)
			}
		}
		if message == "Gigasheet request failed" {
			if nested, ok := typed["error"].(map[string]any); ok {
				for _, key := range []string{"message", "detail", "error"} {
					if text, ok := nested[key].(string); ok && strings.TrimSpace(text) != "" {
						message = strings.TrimSpace(text)
					}
				}
			}
		}
	}
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	}
	return providers.ProviderStatusError(status, message)
}
