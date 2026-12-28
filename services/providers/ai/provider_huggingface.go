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

const huggingfaceAPIBaseURL = "https://huggingface.co"

type HuggingfaceRoute struct {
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

var huggingfaceRequiredFields = map[string][]string{
	"huggingface.generate_chat_completion": []string{"model", "messages"},
	"huggingface.generate_embeddings":      []string{"inputs"},
	"huggingface.get_current_user":         nil,
	"huggingface.get_dataset_first_rows":   []string{"dataset", "config", "split"},
	"huggingface.get_dataset_info":         []string{"dataset"},
	"huggingface.get_dataset_statistics":   []string{"dataset", "config", "split"},
	"huggingface.get_model_info":           []string{"modelId"},
	"huggingface.get_space_info":           []string{"repoId"},
	"huggingface.get_trending":             nil,
	"huggingface.list_datasets":            nil,
	"huggingface.list_endpoints":           []string{"namespace"},
	"huggingface.list_models":              nil,
	"huggingface.list_repo_files":          []string{"repoType", "repoId"},
	"huggingface.list_spaces":              nil,
}

var huggingfaceRoutes = map[string]HuggingfaceRoute{
	"huggingface.generate_chat_completion": {
		Method:        "POST",
		Path:          "@router/v1/chat/completions",
		Body:          []string{"model", "messages", "temperature", "max_tokens", "stream"},
		ExtraRequired: []string{"model", "messages"},
	},
	"huggingface.generate_embeddings": {
		Method: "POST",
		Path:   "@inference/{inputs}",
		PathMap: map[string]string{
			"{inputs}": "inputs",
		},
		ExtraRequired: []string{"inputs"},
	},
	"huggingface.get_current_user": {
		Method: "GET",
		Path:   "/api/whoami-v2",
	},
	"huggingface.get_dataset_first_rows": {
		Method: "GET",
		Path:   "@datasets/rows",
		Query:  []string{"dataset", "config", "split", "offset", "length"},
	},
	"huggingface.get_dataset_info": {
		Method: "GET",
		Path:   "/api/datasets/{dataset}",
		PathMap: map[string]string{
			"{dataset}": "dataset",
		},
		ExtraRequired: []string{"dataset"},
	},
	"huggingface.get_dataset_statistics": {
		Method: "GET",
		Path:   "@datasets/splits",
		Query:  []string{"dataset", "config", "split"},
	},
	"huggingface.get_model_info": {
		Method: "GET",
		Path:   "/api/models/{modelId}",
		PathMap: map[string]string{
			"{modelId}": "modelId",
		},
		ExtraRequired: []string{"modelId"},
	},
	"huggingface.get_space_info": {
		Method: "GET",
		Path:   "/api/spaces/{repoId}",
		PathMap: map[string]string{
			"{repoId}": "repoId",
		},
		ExtraRequired: []string{"repoId"},
	},
	"huggingface.get_trending": {
		Method: "GET",
		Path:   "/api/trending",
		Query:  []string{"type"},
	},
	"huggingface.list_datasets": {
		Method: "GET",
		Path:   "/api/datasets",
		Query:  []string{"search", "author", "sort", "direction", "limit", "full"},
	},
	"huggingface.list_endpoints": {
		Method:        "GET",
		Path:          "@endpoints/v2/endpoints",
		Query:         []string{"namespace"},
		ExtraRequired: []string{"namespace"},
	},
	"huggingface.list_models": {
		Method: "GET",
		Path:   "/api/models",
		Query:  []string{"search", "author", "sort", "direction", "limit", "full"},
	},
	"huggingface.list_repo_files": {
		Method: "GET",
		Path:   "/api/{repoType}/{repoId}/tree/main",
		PathMap: map[string]string{
			"{repoId}":   "repoId",
			"{repoType}": "repoType",
		},
		Query:         []string{"recursive", "expand"},
		ExtraRequired: []string{"repoType", "repoId"},
	},
	"huggingface.list_spaces": {
		Method: "GET",
		Path:   "/api/spaces",
		Query:  []string{"search", "author", "sort", "direction", "limit"},
	},
}

type HuggingfaceExecutor struct {
	client  *http.Client
	baseURL string
}

func NewHuggingfaceExecutor() *HuggingfaceExecutor {
	return &HuggingfaceExecutor{client: http.DefaultClient, baseURL: huggingfaceAPIBaseURL}
}

func (e *HuggingfaceExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := huggingfaceRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	credential, err := providers.ReadOAuth2Credential(req.Credentials, "Hugging Face")
	if err != nil {
		return nil, err
	}
	secrets := credential.Secrets()
	tokenEndpoint := ""
	if credential.TokenURL != "" {
		tokenEndpoint = credential.TokenURL
	}
	token, err := providers.OAuth2AccessToken(ctx, e.client, "Hugging Face", providers.OAuth2TokenExchange{
		URL: tokenEndpoint,
	}, credential)
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range huggingfaceRequiredFields[req.ActionID] {
		if err := huggingfaceRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := huggingfaceRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path
	if strings.HasPrefix(path, "@") {
		if cut := strings.IndexByte(path, '/'); cut > 0 {
			path = path[cut:]
		}
	}

	for _, key := range route.PathKeys {
		value, err := huggingfacePathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := huggingfacePathValue(input, key)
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
	target := strings.TrimRight(huggingfaceBaseURL(e.baseURL, route.Path), "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	method := route.Method
	if method == "" {
		method = http.MethodGet
	}
	headers := map[string]string{"accept": "application/json", "authorization": "Bearer " + token}

	body, err := huggingfaceBuildBody(input, route)
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secrets...)
	}

	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secrets...)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactAll(providers.ProviderUpstreamError(raw, status, "", "Hugging Face"), secrets...)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "Hugging Face"+" returned invalid JSON."), secrets...)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactAll(providers.ProviderStatusError(http.StatusBadGateway, "Hugging Face"+" returned invalid JSON."), secrets...)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func huggingfaceBuildBody(input map[string]any, route HuggingfaceRoute) (any, error) {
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

func huggingfaceRequireField(input map[string]any, name string) error {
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

func huggingfacePathValue(input map[string]any, name string) (string, error) {
	if err := huggingfaceRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func huggingfaceBaseURL(base, path string) string {
	switch {
	case strings.HasPrefix(path, "@datasets/"):
		if base != huggingfaceAPIBaseURL {
			return base
		}
		return "https://datasets-server.huggingface.co"
	case strings.HasPrefix(path, "@router/"):
		if base != huggingfaceAPIBaseURL {
			return base
		}
		return "https://router.huggingface.co"
	case strings.HasPrefix(path, "@inference/"):
		if base != huggingfaceAPIBaseURL {
			return base
		}
		return "https://router.huggingface.co/hf-inference/models"
	case strings.HasPrefix(path, "@endpoints/"):
		if base != huggingfaceAPIBaseURL {
			return base
		}
		return "https://api.endpoints.huggingface.cloud"
	default:
		return base
	}
}
