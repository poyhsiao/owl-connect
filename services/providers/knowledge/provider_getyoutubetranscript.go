package knowledge

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const getYouTubeTranscriptBaseURL = "https://getyoutubetranscript.com/api/v1"

type getYouTubeTranscriptExecutor struct {
	client  *http.Client
	baseURL string
}

func NewGetyoutubetranscriptExecutor() *getYouTubeTranscriptExecutor {
	return &getYouTubeTranscriptExecutor{client: http.DefaultClient, baseURL: getYouTubeTranscriptBaseURL}
}

func (e *getYouTubeTranscriptExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	apiKey, err := providers.ResolveAPIKey(req.Credentials, "GetYouTubeTranscript", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	secret := apiKey.HeaderValue
	query := url.Values{}
	var path string
	switch req.ActionID {
	case "getyoutubetranscript.get_credits":
		path = "/credits"
	case "getyoutubetranscript.get_youtube_transcript":
		path = "/transcript"
		video, err := providers.ProviderInputString(req.Input, "video")
		if err != nil {
			return nil, err
		}
		query.Set("v", video)
		if v := providers.ProviderOptionalString(req.Input, "language"); v != "" {
			query.Set("language", v)
		}
		if req.Input["timestamps"] == true {
			query.Set("timestamps", "true")
		}
	case "getyoutubetranscript.search_youtube":
		path = "/search"
		searchType := providers.ProviderOptionalString(req.Input, "type")
		if token := providers.ProviderOptionalString(req.Input, "pageToken"); token != "" {
			query.Set("page_token", token)
		} else {
			q, err := providers.ProviderInputString(req.Input, "query")
			if err != nil {
				return nil, err
			}
			query.Set("q", q)
		}
		if searchType != "" {
			query.Set("type", searchType)
		}
	case "getyoutubetranscript.list_youtube_channel_videos":
		path = "/channel/videos"
		if token := providers.ProviderOptionalString(req.Input, "continuation"); token != "" {
			query.Set("continuation", token)
		} else {
			channel, err := providers.ProviderInputString(req.Input, "channel")
			if err != nil {
				return nil, err
			}
			query.Set("channel", channel)
		}
	case "getyoutubetranscript.get_youtube_playlist":
		path = "/playlist"
		if token := providers.ProviderOptionalString(req.Input, "continuation"); token != "" {
			query.Set("continuation", token)
		} else {
			list, err := providers.ProviderInputString(req.Input, "list")
			if err != nil {
				return nil, err
			}
			query.Set("list", list)
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %q is not supported by getyoutubetranscript.", req.ActionID)
	}
	requestURL := e.baseURL + path
	if len(query) > 0 {
		requestURL += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet, URL: requestURL,
		Headers: map[string]string{"accept": "application/json", "authorization": secret},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(providers.ProviderRedactError(err, secret), strings.TrimPrefix(secret, "Bearer "))
	}
	payload, decodeErr := providers.ProviderJSONValue(raw)
	if decodeErr != nil {
		return nil, providers.ProviderRedactError(decodeErr, strings.TrimPrefix(secret, "Bearer "))
	}
	redact := func(err error) error {
		return providers.ProviderRedactError(providers.ProviderRedactError(err, secret), strings.TrimPrefix(secret, "Bearer "))
	}
	envelope, _ := payload.(map[string]any)
	if status < 200 || status >= 300 || envelope["success"] == false {
		return nil, redact(getYouTubeTranscriptError(status, envelope, raw))
	}
	data, ok := envelope["data"]
	if !ok {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "GetYouTubeTranscript response did not include data")
	}
	return data, nil
}

func getYouTubeTranscriptError(status int, payload map[string]any, raw []byte) error {
	message := "GetYouTubeTranscript request failed"
	if payload != nil {
		if text, ok := payload["message"].(string); ok && strings.TrimSpace(text) != "" {
			message = strings.TrimSpace(text)
		} else if text, ok := payload["code"].(string); ok && strings.TrimSpace(text) != "" {
			message = strings.TrimSpace(text)
		}
	}
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusPaymentRequired || status == http.StatusNotFound {
		return providers.ProviderStatusError(status, message)
	}
	return providers.ProviderStatusError(http.StatusBadGateway, message)
}
