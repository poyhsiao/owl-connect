package ai

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	tisaneBaseURL    = "https://api.tisane.ai"
	tisaneAPIKeyHead = "Ocp-Apim-Subscription-Key"
)

type tisaneExecutor struct {
	client  *http.Client
	baseURL string
}

func NewTisaneExecutor() *tisaneExecutor {
	return &tisaneExecutor{client: http.DefaultClient, baseURL: tisaneBaseURL}
}

func (e *tisaneExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Tisane", providers.APIKeyHeader(tisaneAPIKeyHead, ""))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	var path, responseMode string
	var body any
	switch req.ActionID {
	case "tisane.analyze_text":
		path, responseMode = "/parse", "json"
		body = providers.ProviderPickMap(input, "language", "content", "settings")
	case "tisane.detect_language":
		path, responseMode = "/detectLanguage", "json"
		body = providers.ProviderPickMap(input, "content", "languages", "delimiter")
	case "tisane.list_supported_languages":
		path, responseMode = "/languages", "json"
	case "tisane.extract_text":
		path, responseMode = "/helper/extract_text", "text"
		content, err := providers.ProviderInputString(input, "content")
		if err != nil {
			return nil, err
		}
		body = content
	case "tisane.calculate_similarity":
		path, responseMode = "/similarity", "number"
		body = providers.ProviderPickMap(input, "language1", "content1", "language2", "content2", "settings")
	case "tisane.transform_text":
		path, responseMode = "/transform", "text"
		body = providers.ProviderPickMap(input, "from", "to", "content", "settings")
	case "tisane.compare_entities":
		path, responseMode = "/compare/entities", "json"
		body = input
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	headers := map[string]string{auth.HeaderName: auth.HeaderValue, "accept": "application/json"}
	call := providers.ProviderCall{Method: http.MethodGet, URL: e.baseURL + path, Headers: headers}
	if responseMode == "text" {
		headers["accept"] = "text/plain"
	}
	if body != nil {
		call.Method = http.MethodPost
		call.Body = body
		if responseMode == "text" && req.ActionID == "tisane.extract_text" {
			headers["content-type"] = "text/plain"
			call.RawBody = body.(string)
			call.Body = nil
		} else {
			headers["content-type"] = "application/json"
		}
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, providers.ProviderRESTMessage(raw)), secret)
	}
	switch responseMode {
	case "text":
		return map[string]any{"text": strings.TrimSpace(string(raw))}, nil
	case "number":
		value, err := strconv.ParseFloat(strings.TrimSpace(string(raw)), 64)
		if err != nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Tisane response must be a number.")
		}
		return map[string]any{"similarity": value}, nil
	case "json":
		if req.ActionID == "tisane.list_supported_languages" {
			items, err := providers.ProviderJSONArray(raw, "Tisane")
			if err != nil {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Tisane languages response must be an array.")
			}
			languages := make([]any, 0, len(items))
			for _, item := range items {
				if record, ok := item.(map[string]any); ok {
					languages = append(languages, providers.ProviderPickMap(record,
						"isoCode", "name", "englishName", "nativeEncoding", "fontFace", "latin", "rightToLeft", "raw"))
				}
			}
			return map[string]any{"languages": languages}, nil
		}
		payload, err := providers.ProviderJSONValue(raw)
		if err != nil {
			return nil, providers.ProviderRedactError(err, secret)
		}
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Tisane response must be an object.")
		}
		if req.ActionID == "tisane.compare_entities" {
			return providers.ProviderCompactMap(map[string]any{
				"result": record["result"], "differences": record["differences"], "raw": record,
			}), nil
		}
		if req.ActionID == "tisane.analyze_text" {
			return providers.ProviderCompactMap(map[string]any{
				"text": record["text"], "language": record["language"],
				"topics": record["topics"], "abuse": record["abuse"],
				"sentenceList": record["sentence_list"], "entitiesSummary": record["entities_summary"],
				"sentimentExpressions": record["sentiment_expressions"], "memory": record["memory"],
				"raw": record,
			}), nil
		}
		return map[string]any{"languages": record["languages"], "raw": record}, nil
	}

	return nil, contract.Errorf(contract.ErrProviderRequest, "unsupported Tisane response mode.")
}
