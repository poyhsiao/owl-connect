package social

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const giphyBaseURL = "https://api.giphy.com/v1"

type giphyExecutor struct {
	client  *http.Client
	baseURL string
}

func NewGiphyExecutor() *giphyExecutor {
	return &giphyExecutor{client: http.DefaultClient, baseURL: giphyBaseURL}
}

func (e *giphyExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, err := providers.ResolveAPIKey(req.Credentials, "GIPHY", providers.APIKeyQuery("api_key"))
	if err != nil {
		return nil, err
	}
	query := url.Values{}
	query.Set(auth.QueryName, auth.QueryValue)
	var path, outputKey string
	switch req.ActionID {
	case "giphy.search_gifs", "giphy.search_stickers":
		path = "/gifs/search"
		if req.ActionID == "giphy.search_stickers" {
			path = "/stickers/search"
		}
		query.Set("q", providers.ProviderOptionalString(req.Input, "query"))
		if err := giphyCommonQuery(query, req.Input); err != nil {
			return nil, err
		}
		if v := providers.ProviderOptionalString(req.Input, "lang"); v != "" {
			query.Set("lang", v)
		}
		outputKey = "gifs"
		if req.ActionID == "giphy.search_stickers" {
			outputKey = "stickers"
		}
	case "giphy.list_trending_gifs", "giphy.list_trending_stickers":
		path = "/gifs/trending"
		if req.ActionID == "giphy.list_trending_stickers" {
			path = "/stickers/trending"
		}
		if err := giphyCommonQuery(query, req.Input); err != nil {
			return nil, err
		}
		outputKey = "gifs"
		if req.ActionID == "giphy.list_trending_stickers" {
			outputKey = "stickers"
		}
	case "giphy.translate_gif", "giphy.translate_sticker":
		path = "/gifs/translate"
		if req.ActionID == "giphy.translate_sticker" {
			path = "/stickers/translate"
		}
		giphyContextQuery(query, req.Input)
		query.Set("s", providers.ProviderOptionalString(req.Input, "query"))
		if req.ActionID == "giphy.translate_gif" {
			if v, ok, err := providers.ProviderOptionalInt(req.Input, "weirdness"); err != nil {
				return nil, err
			} else if ok {
				query.Set("weirdness", strconv.Itoa(v))
			}
		}
		outputKey = "single"
	case "giphy.get_random_gif", "giphy.get_random_sticker":
		path = "/gifs/random"
		if req.ActionID == "giphy.get_random_sticker" {
			path = "/stickers/random"
		}
		giphyContextQuery(query, req.Input)
		if v := providers.ProviderOptionalString(req.Input, "tag"); v != "" {
			query.Set("tag", v)
		}
		outputKey = "single"
	case "giphy.get_gif":
		id, err := providers.ProviderInputString(req.Input, "gifId")
		if err != nil {
			return nil, err
		}
		path, outputKey = "/gifs/"+providers.JSEncode(id), "single"
	case "giphy.list_gifs_by_ids":
		ids, ok := req.Input["gifIds"].([]any)
		if !ok || len(ids) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "gifIds must be an array.")
		}
		parts := make([]string, 0, len(ids))
		for _, id := range ids {
			text, ok := id.(string)
			if !ok || strings.TrimSpace(text) == "" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "gifIds entries must be non-empty strings.")
			}
			parts = append(parts, text)
		}
		path, outputKey = "/gifs", "gifs"
		query.Set("ids", strings.Join(parts, ","))
	case "giphy.search_tags":
		path, outputKey = "/gifs/search/tags", "tags"
		if v := providers.ProviderOptionalString(req.Input, "query"); v != "" {
			query.Set("q", v)
		}
		if err := giphyPager(query, req.Input); err != nil {
			return nil, err
		}
	case "giphy.list_trending_tags":
		path, outputKey = "/trending/searches", "strings"
	case "giphy.list_related_tags":
		term, err := providers.ProviderInputString(req.Input, "term")
		if err != nil {
			return nil, err
		}
		path, outputKey = "/tags/related/"+providers.JSEncode(term), "tags"
	case "giphy.list_categories":
		path, outputKey = "/gifs/categories", "categories"
	case "giphy.get_random_id":
		path, outputKey = "/randomid", "randomId"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %q is not supported by giphy.", req.ActionID)
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet, URL: e.baseURL + path + "?" + query.Encode(),
		Headers: map[string]string{"accept": "application/json"},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, auth.QueryValue)
	}
	payload, decodeErr := providers.ProviderJSONValue(raw)
	if decodeErr != nil {
		return nil, providers.ProviderRedactError(decodeErr, auth.QueryValue)
	}
	object, ok := payload.(map[string]any)
	if !ok {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "GIPHY returned an invalid response.")
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(giphyError(status, object), auth.QueryValue)
	}
	data := object["data"]
	switch outputKey {
	case "single":
		if _, ok := data.(map[string]any); !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "GIPHY returned an invalid single-item payload.")
		}
		return data, nil
	case "randomId":
		randomID, _ := data.(map[string]any)["random_id"].(string)
		if randomID == "" {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "GIPHY returned an invalid random_id payload.")
		}
		return map[string]any{"randomId": randomID}, nil
	case "strings":
		items, _ := data.([]any)
		tags := make([]any, 0, len(items))
		for _, item := range items {
			if text, ok := item.(string); ok {
				tags = append(tags, text)
			}
		}
		return map[string]any{"tags": tags}, nil
	case "tags", "categories", "gifs", "stickers":
		items, _ := data.([]any)
		if items == nil {
			items = []any{}
		}
		out := map[string]any{outputKey: items}
		if outputKey == "gifs" || outputKey == "stickers" {
			pagination, _ := object["pagination"].(map[string]any)
			if pagination == nil {
				pagination = map[string]any{"count": len(items), "offset": float64(0)}
			}
			out["pagination"] = pagination
		}
		return out, nil
	}
	return object, nil
}

func giphyCommonQuery(query url.Values, input map[string]any) error {
	if err := giphyPager(query, input); err != nil {
		return err
	}
	if v := providers.ProviderOptionalString(input, "bundle"); v != "" {
		query.Set("bundle", v)
	}
	if v, ok := input["removeLowContrast"].(bool); ok {
		query.Set("remove_low_contrast", strconv.FormatBool(v))
	}
	giphyContextQuery(query, input)
	return nil
}

func giphyContextQuery(query url.Values, input map[string]any) {
	for inputKey, queryKey := range map[string]string{"randomId": "random_id", "rating": "rating", "countryCode": "country_code", "region": "region"} {
		if v := providers.ProviderOptionalString(input, inputKey); v != "" {
			query.Set(queryKey, v)
		}
	}
}

func giphyPager(query url.Values, input map[string]any) error {
	for _, key := range []string{"limit", "offset"} {
		if v, ok, err := providers.ProviderOptionalInt(input, key); err != nil {
			return err
		} else if ok {
			query.Set(key, strconv.Itoa(v))
		}
	}
	return nil
}

func giphyError(status int, payload map[string]any) error {
	message := "GIPHY request failed"
	if text, ok := payload["message"].(string); ok && strings.TrimSpace(text) != "" {
		message = strings.TrimSpace(text)
	}
	if meta, ok := payload["meta"].(map[string]any); ok {
		if text, ok := meta["msg"].(string); ok && strings.TrimSpace(text) != "" {
			message = strings.TrimSpace(text)
		}
	}
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusUnprocessableEntity {
		return providers.ProviderStatusError(http.StatusBadRequest, message)
	}
	return providers.ProviderStatusError(status, message)
}
