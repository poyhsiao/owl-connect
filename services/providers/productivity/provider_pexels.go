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

const pexelsBaseURL = "https://api.pexels.com"

type pexelsExecutor struct {
	client  *http.Client
	baseURL string
}

func NewPexelsExecutor() *pexelsExecutor {
	return &pexelsExecutor{client: http.DefaultClient, baseURL: pexelsBaseURL}
}

type pexelsRoute struct {
	path     string
	pathKey  string
	pathInt  bool
	query    []string
	required []string
	shape    string
	fallback string
}

var pexelsRoutes = map[string]pexelsRoute{
	"pexels.search_photos": {
		path: "/v1/search", shape: "photos",
		required: []string{"query"},
		query:    []string{"query", "orientation", "size", "color", "locale", "page", "perPage"},
	},
	"pexels.curated_photos": {path: "/v1/curated", shape: "photos", query: []string{"page", "perPage"}},
	"pexels.get_photo": {
		path: "/v1/photos/", pathKey: "photoId", pathInt: true, shape: "photo", required: []string{"photoId"},
	},
	"pexels.featured_collections": {path: "/v1/collections/featured", shape: "collections", query: []string{"page", "perPage"}},
	"pexels.my_collections":       {path: "/v1/collections", shape: "collections", query: []string{"page", "perPage"}},
	"pexels.collection_media": {
		path: "/v1/collections/", pathKey: "collectionId", shape: "media",
		required: []string{"collectionId"},
		query:    []string{"page", "perPage", "type", "sort"},
	},
	"pexels.search_videos": {
		path: "/v1/videos/search", shape: "videos",
		required: []string{"query"},
		query:    []string{"query", "orientation", "size", "locale", "page", "perPage"},
	},
	"pexels.popular_videos": {
		path: "/v1/videos/popular", shape: "videos",
		query: []string{"page", "perPage", "minWidth", "minHeight", "minDuration", "maxDuration"},
	},
	"pexels.get_video": {
		path: "/v1/videos/videos/", pathKey: "videoId", pathInt: true, shape: "video",
		required: []string{"videoId"}, fallback: "/v1/videos/",
	},
}

var pexelsQueryAliases = map[string]string{
	"perPage": "per_page", "minWidth": "min_width", "minHeight": "min_height",
	"minDuration": "min_duration", "maxDuration": "max_duration",
}

func (e *pexelsExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := pexelsRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Pexels", providers.APIKeyHeader("Authorization", ""))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, name := range route.required {
		if route.pathInt && name == route.pathKey {
			if _, err := providers.ProviderRequiredInt(input, name); err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an integer.", name)
			}
			continue
		}
		if _, err := providers.ProviderInputString(input, name); err != nil {
			return nil, err
		}
	}
	path := route.path
	if route.pathKey != "" {
		if route.pathInt {
			id, _ := providers.ProviderRequiredInt(input, route.pathKey)
			path += strconv.Itoa(id)
		} else {
			id, _ := providers.ProviderInputString(input, route.pathKey)
			path += providers.JSEncode(id)
		}
	}
	query := url.Values{}
	for _, key := range route.query {
		value := input[key]
		if value == nil {
			continue
		}
		queryName := key
		if alias, ok := pexelsQueryAliases[key]; ok {
			queryName = alias
		}
		query.Set(queryName, providers.ProviderStringValue(value))
	}
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"Authorization": auth.HeaderValue},
	})
	if route.fallback != "" && status == http.StatusNotFound {
		fallbackID, _ := providers.ProviderRequiredInt(input, route.pathKey)
		fallbackTarget := e.baseURL + route.fallback + strconv.Itoa(fallbackID)
		raw, status, err = providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
			Method:  http.MethodGet,
			URL:     fallbackTarget,
			Headers: map[string]string{"Authorization": auth.HeaderValue},
		})
	}
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secret)
	}
	payload, _ := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := providers.ProviderRedactKey(pexelsErrorMessage(payload, status), secret)
		if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusUnauthorized || status == http.StatusForbidden {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s", message)
		}
		return nil, providers.ProviderStatusError(status, message)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Pexels response must be an object.")
	}
	return pexelsNormalize(record, route.shape), nil
}

func pexelsNormalize(record map[string]any, shape string) map[string]any {
	out := make(map[string]any, len(record)+4)
	for key, value := range record {
		out[key] = value
	}
	for source, target := range map[string]string{"per_page": "perPage", "total_results": "totalResults", "next_page": "nextPage", "prev_page": "prevPage"} {
		if value, ok := record[source]; ok {
			out[target] = value
		}
	}
	if shape == "photos" || shape == "collections" || shape == "videos" || shape == "media" {
		if shape == "media" {
			if value, ok := record["media"]; ok {
				out["media"] = value
			}
		} else if value, ok := record[shape]; ok {
			out[shape] = value
		}
	}
	return out
}

func pexelsErrorMessage(payload any, status int) string {
	if message := providers.ProviderErrorMessage(payload); message != "" {
		return strings.TrimSpace(message)
	}
	return "Pexels request failed with HTTP " + strconv.Itoa(status) + "."
}
