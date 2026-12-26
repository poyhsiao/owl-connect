package ai

import (
	"context"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const octenDefaultBaseURL = "https://api.octen.ai"

type octenExecutor struct {
	client  *http.Client
	baseURL string
}

func NewOctenExecutor() *octenExecutor {
	return &octenExecutor{client: http.DefaultClient}
}

var octenRoutes = map[string]struct {
	method string
	path   string
}{
	"octen.search":                  {http.MethodPost, "/search"},
	"octen.broad_search":            {http.MethodPost, "/broad-search"},
	"octen.search_news":             {http.MethodPost, "/news-search"},
	"octen.search_business":         {http.MethodPost, "/business-search"},
	"octen.search_images":           {http.MethodPost, "/image-search"},
	"octen.search_videos":           {http.MethodPost, "/video-search"},
	"octen.extract":                 {http.MethodPost, "/extract"},
	"octen.embed_text":              {http.MethodPost, "/embedding"},
	"octen.embed_multimodal":        {http.MethodPost, "/vl-embedding"},
	"octen.chat":                    {http.MethodPost, "/v1/chat/completions"},
	"octen.messages":                {http.MethodPost, "/v1/messages"},
	"octen.answer":                  {http.MethodPost, "/answer"},
	"octen.research":                {http.MethodPost, "/v1/research"},
	"octen.generate_images":         {http.MethodPost, "/v1/images/generations"},
	"octen.generate_video":          {http.MethodPost, "/v1/videos"},
	"octen.generate_grounded":       {http.MethodPost, "/v1/grounded-generation"},
	"octen.get_video":               {http.MethodGet, "/v1/videos/{id}"},
	"octen.get_grounded_generation": {http.MethodGet, "/v1/grounded-generation/{generation_id}"},
}

var octenRequiredFields = map[string][]string{
	"octen.search":                  {"query"},
	"octen.broad_search":            {"query"},
	"octen.search_news":             {"query"},
	"octen.search_business":         {"query"},
	"octen.search_images":           {"inputs"},
	"octen.search_videos":           {"inputs"},
	"octen.extract":                 {"urls"},
	"octen.embed_text":              {"input"},
	"octen.embed_multimodal":        {"model", "input"},
	"octen.chat":                    {"model", "messages"},
	"octen.messages":                {"model", "max_tokens", "messages"},
	"octen.answer":                  {"messages"},
	"octen.generate_images":         {"model", "prompt"},
	"octen.generate_video":          {"model", "prompt"},
	"octen.generate_grounded":       {"modality", "prompt"},
	"octen.get_video":               {"id"},
	"octen.get_grounded_generation": {"generation_id"},
}

var octenNoStreamActions = map[string]bool{
	"octen.chat": true, "octen.messages": true, "octen.answer": true, "octen.generate_images": true,
}

func (e *octenExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := octenRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Octen", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}
	for _, field := range octenRequiredFields[req.ActionID] {
		switch field {
		case "messages", "urls", "inputs", "input":
			switch value := req.Input[field].(type) {
			case []any:
				if len(value) == 0 {
					return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a non-empty array.", field)
				}
			case map[string]any:
				if field != "input" || len(value) == 0 {
					return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a non-empty object.", field)
				}
			default:
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s is required.", field)
			}
		case "max_tokens":
			if _, ok, err := providers.ProviderOptionalInt(req.Input, field); err != nil || !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "max_tokens must be an integer.")
			}
		default:
			if _, err := providers.ProviderInputString(req.Input, field); err != nil {
				return nil, err
			}
		}
	}
	if limit, ok, err := providers.ProviderOptionalInt(req.Input, "limit"); err != nil || ok && limit < 1 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "limit must be at least 1.")
	}
	if maxQueries, ok, err := providers.ProviderOptionalInt(req.Input, "max_queries"); err != nil || ok && (maxQueries < 1 || maxQueries > 30) {
		return nil, contract.Errorf(contract.ErrInvalidInput, "max_queries must be between 1 and 30.")
	}

	path := route.path
	for _, field := range []string{"id", "generation_id"} {
		if strings.Contains(path, "{"+field+"}") {
			value, _ := req.Input[field].(string)
			path = strings.ReplaceAll(path, "{"+field+"}", providers.JSEncode(value))
		}
	}
	baseURL := e.baseURL
	if baseURL == "" {
		baseURL = octenDefaultBaseURL
	}
	target := strings.TrimRight(baseURL, "/") + path

	var body map[string]any
	if route.method == http.MethodPost {
		body = make(map[string]any, len(req.Input))
		for key, value := range req.Input {
			if value != nil {
				body[key] = value
			}
		}
		if octenNoStreamActions[req.ActionID] {
			body["stream"] = false
		}
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  route.method,
		URL:     target,
		Body:    body,
		Headers: map[string]string{"x-api-key": auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	object, err := providers.ProviderJSONObject(raw, "Octen")
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	code, codePresent, _ := providers.ProviderOptionalInt(object, "code")
	if status < http.StatusOK || status >= http.StatusMultipleChoices || codePresent && code >= 400 && code != 0 {
		message := providers.ProviderOptionalString(object, "msg")
		if message == "" {
			if nested, ok := object["error"].(map[string]any); ok {
				message = providers.ProviderOptionalString(nested, "message")
			}
		}
		if message == "" {
			message = "Octen request failed."
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	if strings.HasPrefix(req.ActionID, "octen.get_") {
		if _, ok := object["status"].(string); !ok {
			return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Octen task response is missing status."), secret)
		}
	}
	return object, nil
}
