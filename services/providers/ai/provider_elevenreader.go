package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const elevenreaderAPIOrigin = "https://api.elevenlabs.io"

type elevenreaderExecutor struct {
	client *http.Client
	v1URL  string
	v2URL  string
	upload providers.TransitUploader
}

func NewElevenReaderExecutor(upload providers.TransitUploader) *elevenreaderExecutor {
	return &elevenreaderExecutor{
		client: http.DefaultClient,
		v1URL:  elevenreaderAPIOrigin + "/v1",
		v2URL:  elevenreaderAPIOrigin + "/v2",
		upload: upload,
	}
}

func (e *elevenreaderExecutor) request(ctx context.Context, apiKey, method, baseURL, path string, query url.Values, body any, accept string) ([]byte, int, http.Header, error) {
	endpoint := baseURL + path
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}
	headers := map[string]string{"xi-api-key": apiKey}
	if accept != "" {
		headers["accept"] = accept
	} else {
		headers["accept"] = "application/json"
	}
	var responseHeader http.Header
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: endpoint, Body: body, Headers: headers, ResponseHeader: &responseHeader,
	})
	if err != nil {
		return nil, status, responseHeader, providers.ProviderRedactError(err, apiKey)
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderJSONErrorMessage(raw, "detail", "message", "error")
		if message == "" {
			message = strings.TrimSpace(string(raw))
		}
		return nil, status, responseHeader, providers.ProviderRedactError(providers.ProviderStatusError(status, message), apiKey)
	}

	return raw, status, responseHeader, nil
}

func (e *elevenreaderExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, err := providers.ResolveAPIKey(req.Credentials, "ElevenReader", providers.APIKeyHeader("xi-api-key", ""))
	if err != nil {
		return nil, err
	}
	apiKey := auth.HeaderValue
	input := req.Input

	switch req.ActionID {
	case "elevenreader.get_user_info":
		raw, _, _, err := e.request(ctx, apiKey, http.MethodGet, e.v1URL, "/user", nil, nil, "")
		if err != nil {
			return nil, err
		}
		record, err := providers.ProviderJSONObject(raw, "ElevenReader")
		if err != nil {
			return nil, err
		}
		user := map[string]any{}
		for key, field := range map[string]string{"user_id": "userId", "first_name": "firstName", "last_name": "lastName", "email": "email"} {
			if v, ok := record[key]; ok {
				user[field] = v
			}
		}
		if subscription, ok := record["subscription"].(map[string]any); ok {
			user["subscription"] = map[string]any{"tier": subscription["tier"], "status": subscription["status"]}
		}

		return map[string]any{"user": user}, nil
	case "elevenreader.get_models":
		raw, _, _, err := e.request(ctx, apiKey, http.MethodGet, e.v1URL, "/models", nil, nil, "")
		if err != nil {
			return nil, err
		}
		value, err := providers.ProviderJSONValue(raw)
		if err != nil {
			return nil, err
		}
		items, _ := value.([]any)
		if record, ok := value.(map[string]any); ok {
			items, _ = record["models"].([]any)
		}
		models := make([]map[string]any, 0, len(items))
		for _, item := range items {
			if record, ok := item.(map[string]any); ok {
				model := map[string]any{}
				for key, field := range map[string]string{"model_id": "modelId", "name": "name", "description": "description"} {
					if v, ok := record[key]; ok {
						model[field] = v
					}
				}
				models = append(models, model)
			}
		}

		return map[string]any{"models": models}, nil
	case "elevenreader.search_voices":
		query, err := elevenlabsQuery(input, map[string]string{
			"search": "search", "category": "category", "voiceType": "voice_type", "sort": "sort",
			"sortDirection": "sort_direction", "pageSize": "page_size", "nextPageToken": "next_page_token",
			"includeTotalCount": "include_total_count",
		})
		if err != nil {
			return nil, err
		}
		raw, _, _, err := e.request(ctx, apiKey, http.MethodGet, e.v2URL, "/voices", query, nil, "")
		if err != nil {
			return nil, err
		}
		record, err := providers.ProviderJSONObject(raw, "ElevenReader")
		if err != nil {
			return nil, err
		}
		items, _ := record["voices"].([]any)
		voices := make([]map[string]any, 0, len(items))
		for _, item := range items {
			voices = append(voices, elevenlabsNormalizeVoice(item))
		}
		result := map[string]any{"voices": voices, "hasMore": record["has_more"] == true}
		if value, ok := record["next_page_token"].(string); ok {
			result["nextPageToken"] = value
		}
		if value, ok := record["total_count"]; ok {
			result["totalCount"] = value
		}

		return result, nil
	case "elevenreader.get_voice":
		voiceID, err := providers.ProviderInputString(input, "voiceId")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		if withSettings, ok, err := providers.ProviderOptionalBool(input, "withSettings"); err != nil {
			return nil, err
		} else if ok {
			query.Set("with_settings", strconv.FormatBool(withSettings))
		}
		raw, _, _, err := e.request(ctx, apiKey, http.MethodGet, e.v1URL, "/voices/"+providers.JSEncode(voiceID), query, nil, "")
		if err != nil {
			return nil, err
		}
		record, err := providers.ProviderJSONObject(raw, "ElevenReader")
		if err != nil {
			return nil, err
		}

		return map[string]any{"voice": elevenlabsNormalizeVoice(record)}, nil
	case "elevenreader.read_text":
		voiceID, err := providers.ProviderInputString(input, "voiceId")
		if err != nil {
			return nil, err
		}
		text, err := providers.ProviderInputString(input, "text")
		if err != nil {
			return nil, err
		}
		if e.upload == nil {
			return nil, contract.Errorf(contract.ErrPolicyDenied, "Transit file storage is not enabled.")
		}
		outputFormat := providers.ProviderOptionalString(input, "outputFormat")
		if outputFormat == "" {
			outputFormat = "mp3_44100_128"
		}
		body := map[string]any{"text": text}
		if modelID := providers.ProviderOptionalString(input, "modelId"); modelID != "" {
			body["model_id"] = modelID
		}
		if settings, ok, err := providers.ProviderObject(input, "voiceSettings"); err != nil {
			return nil, err
		} else if ok {
			body["voice_settings"] = settings
		}
		query, err := elevenlabsQuery(input, map[string]string{"optimizeStreamingLatency": "optimize_streaming_latency"})
		if err != nil {
			return nil, err
		}
		query.Set("output_format", outputFormat)
		raw, _, responseHeader, err := e.request(ctx, apiKey, http.MethodPost, e.v1URL, "/text-to-speech/"+providers.JSEncode(voiceID), query, body, "audio/mpeg")
		if err != nil {
			return nil, err
		}
		contentType := elevenlabsAudioMimeType(responseHeader.Get("Content-Type"), outputFormat)
		filename := fmt.Sprintf("elevenreader-%s.%s", voiceID, elevenlabsAudioExtension(contentType, outputFormat))
		file, err := elevenlabsStoreAudio(ctx, e.upload, req, filename, raw, contentType)
		if err != nil {
			return nil, err
		}

		return map[string]any{
			"file": file, "voiceId": voiceID, "modelId": providers.ProviderOptionalString(input, "modelId"),
			"outputFormat": outputFormat, "contentType": contentType,
		}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Unknown ElevenReader action %q.", req.ActionID)
	}
}

type elevenreaderProxy struct {
	forward *providers.HTTPProxyExecutor
	baseURL string
}

func NewElevenReaderProxy() *elevenreaderProxy {
	return &elevenreaderProxy{
		forward: &providers.HTTPProxyExecutor{MaxResponseBytes: contract.DefaultProxyMaxResponseBytes},
		baseURL: elevenreaderAPIOrigin + "/v1",
	}
}

func (p *elevenreaderProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	auth, err := providers.ResolveAPIKey(req.Credentials, "ElevenReader", providers.APIKeyHeader("xi-api-key", ""))
	if err != nil {
		return nil, err
	}
	apiKey := auth.HeaderValue
	forward := *p.forward
	forward.Authorize = nil
	forward.Headers = func(string) map[string]string { return map[string]string{"xi-api-key": apiKey} }
	raw, _ := json.Marshal(map[string]string{"baseUrl": p.baseURL, "apiKey": apiKey})
	req.Credentials = string(raw)
	response, err := forward.Proxy(ctx, req)
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	response.Body = []byte(providers.ProviderRedactKey(string(response.Body), apiKey))

	return response, nil
}
