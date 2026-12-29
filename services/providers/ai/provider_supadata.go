package ai

import (
	"context"
	"net/http"
	"net/url"
	"sort"

	"app/services/contract"
	"app/services/providers"
)

const supadataAPIBaseURL = "https://api.supadata.ai/v1"

type supadataExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSupadataExecutor() *supadataExecutor {
	return &supadataExecutor{client: http.DefaultClient, baseURL: supadataAPIBaseURL}
}

var supadataPaths = map[string]string{
	"supadata.get_account":                  "/me",
	"supadata.search_youtube":               "/youtube/search",
	"supadata.get_youtube_video":            "/youtube/video",
	"supadata.get_youtube_channel":          "/youtube/channel",
	"supadata.list_youtube_channel_videos":  "/youtube/channel/videos",
	"supadata.get_youtube_playlist":         "/youtube/playlist",
	"supadata.list_youtube_playlist_videos": "/youtube/playlist/videos",
	"supadata.get_youtube_transcript":       "/youtube/transcript",
	"supadata.scrape_web_page":              "/web/scrape",
	"supadata.map_web_links":                "/web/map",
}

func (e *supadataExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Supadata", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}
	path, ok := supadataPaths[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	query := url.Values{}
	keys := make([]string, 0, len(input))
	for key := range input {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		value := input[key]
		if value == nil {
			continue
		}
		if items, ok := value.([]any); ok {
			for _, item := range items {
				query.Add(key, providers.ProviderQueryString(item))
			}
			continue
		}
		query.Set(key, providers.ProviderQueryString(value))
	}
	callURL := e.baseURL + path
	if len(query) > 0 {
		callURL += "?" + query.Encode()
	}
	raw, _, err := providers.ProviderRESTCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     callURL,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue, "accept": "application/json"},
	}, "Supadata", secret, false)
	if err != nil {
		return nil, err
	}
	payload, err := providers.ProviderJSONObjectExact(raw, "Supadata response")
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	return payload, nil
}
