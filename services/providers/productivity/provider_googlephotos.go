package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const googlephotosAPIBaseURL = "https://photoslibrary.googleapis.com/v1"

type GooglephotosRoute struct {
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

var googlephotosRequiredFields = map[string][]string{
	"googlephotos.add_enrichment":                 []string{"albumId", "albumPosition", "newEnrichmentItem"},
	"googlephotos.batch_add_media_items":          []string{"albumId", "mediaItemIds"},
	"googlephotos.batch_create_media_items":       nil,
	"googlephotos.batch_get_media_items":          []string{"mediaItemIds"},
	"googlephotos.create_album":                   []string{"title"},
	"googlephotos.create_picker_session":          nil,
	"googlephotos.delete_picker_session":          []string{"sessionId"},
	"googlephotos.get_album":                      []string{"albumId"},
	"googlephotos.get_media_item_download":        []string{"mediaItemId"},
	"googlephotos.get_picked_media_item_download": []string{"baseUrl", "mimeType", "filename", "type"},
	"googlephotos.get_picker_session":             []string{"sessionId"},
	"googlephotos.list_albums":                    nil,
	"googlephotos.list_media_items":               nil,
	"googlephotos.list_picked_media_items":        []string{"sessionId"},
	"googlephotos.search_media_items":             nil,
	"googlephotos.update_album":                   []string{"albumId"},
	"googlephotos.update_media_item":              []string{"mediaItemId", "description"},
	"googlephotos.upload_media":                   nil,
}

var googlephotosRoutes = map[string]GooglephotosRoute{
	"googlephotos.add_enrichment": {
		Method: "POST",
		Path:   "/albums/{albumId}:addEnrichment",
		PathMap: map[string]string{
			"{albumId}": "albumId",
		},
		Body: []string{"albumPosition", "newEnrichmentItem"},
	},
	"googlephotos.batch_add_media_items": {
		Method: "POST",
		Path:   "/albums/{albumId}:batchAddMediaItems",
		PathMap: map[string]string{
			"{albumId}": "albumId",
		},
		Body: []string{"mediaItemIds"},
	},
	"googlephotos.batch_create_media_items": {
		Method: "POST",
		Path:   "/mediaItems:batchCreate",
		Body:   []string{"urls", "mediaFiles", "albumId", "albumPosition"},
	},
	"googlephotos.batch_get_media_items": {
		Method: "POST",
		Path:   "/mediaItems:batchGet",
		Body:   []string{"mediaItemIds"},
	},
	"googlephotos.create_album": {
		Method: "POST",
		Path:   "/albums",
		Body:   []string{"title"},
	},
	"googlephotos.create_picker_session": {
		Method: "POST",
		Path:   "@picker/v1/sessions",
		Body:   []string{"maxItemCount"},
	},
	"googlephotos.delete_picker_session": {
		Method: "DELETE",
		Path:   "@picker/v1/sessions/{sessionId}",
		PathMap: map[string]string{
			"{sessionId}": "sessionId",
		},
	},
	"googlephotos.get_album": {
		Method: "GET",
		Path:   "/albums/{albumId}",
		PathMap: map[string]string{
			"{albumId}": "albumId",
		},
	},
	"googlephotos.get_media_item_download": {
		Method: "GET",
		Path:   "/mediaItems/{mediaItemId}",
		PathMap: map[string]string{
			"{mediaItemId}": "mediaItemId",
		},
	},
	"googlephotos.get_picked_media_item_download": {
		Method: "GET",
		Path:   "@picker/v1/mediaItems",
		Query:  []string{"baseUrl", "mimeType", "filename", "type", "mediaFileMetadata"},
	},
	"googlephotos.get_picker_session": {
		Method: "GET",
		Path:   "@picker/v1/sessions/{sessionId}",
		PathMap: map[string]string{
			"{sessionId}": "sessionId",
		},
	},
	"googlephotos.list_albums": {
		Method: "GET",
		Path:   "/albums",
		Query:  []string{"pageSize", "pageToken"},
	},
	"googlephotos.list_media_items": {
		Method: "GET",
		Path:   "/mediaItems",
		Query:  []string{"pageSize", "pageToken"},
	},
	"googlephotos.list_picked_media_items": {
		Method: "GET",
		Path:   "@picker/v1/mediaItems",
		Query:  []string{"sessionId", "pageSize", "pageToken"},
	},
	"googlephotos.search_media_items": {
		Method: "POST",
		Path:   "/mediaItems:search",
		Body:   []string{"albumId", "pageSize", "pageToken", "orderBy", "filters"},
	},
	"googlephotos.update_album": {
		Method: "PATCH",
		Path:   "/albums/{albumId}",
		PathMap: map[string]string{
			"{albumId}": "albumId",
		},
		Body: []string{"title", "coverPhotoMediaItemId"},
	},
	"googlephotos.update_media_item": {
		Method: "PATCH",
		Path:   "/mediaItems/{mediaItemId}",
		PathMap: map[string]string{
			"{mediaItemId}": "mediaItemId",
		},
		Body: []string{"description"},
	},
	"googlephotos.upload_media": {
		Method: "POST",
		Path:   "/uploads",
		Body:   []string{"url", "contentBase64", "fileName", "mimeType", "description"},
	},
}

type GooglephotosExecutor struct {
	client  *http.Client
	baseURL string
}

func NewGooglephotosExecutor() *GooglephotosExecutor {
	return &GooglephotosExecutor{client: http.DefaultClient, baseURL: googlephotosAPIBaseURL}
}

func (e *GooglephotosExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := googlephotosRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	credential, err := providers.ReadOAuth2Credential(req.Credentials, "Google Photos")
	if err != nil {
		return nil, err
	}
	secrets := credential.Secrets()
	tokenEndpoint := ""
	if credential.TokenURL != "" {
		tokenEndpoint = credential.TokenURL
	}
	token, err := providers.OAuth2AccessToken(ctx, e.client, "Google Photos", providers.OAuth2TokenExchange{
		URL: tokenEndpoint,
	}, credential)
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range googlephotosRequiredFields[req.ActionID] {
		if err := googlephotosRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := googlephotosRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path
	if strings.HasPrefix(path, "@picker/") {
		path = strings.TrimPrefix(path, "@picker")
	}

	for _, key := range route.PathKeys {
		value, err := googlephotosPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := googlephotosPathValue(input, key)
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
	target := strings.TrimRight(googlephotosBaseURL(e.baseURL, route.Path), "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	method := route.Method
	if method == "" {
		method = http.MethodGet
	}
	headers := map[string]string{"accept": "application/json", "authorization": "Bearer " + token}

	body, err := googlephotosBuildBody(input, route)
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
		return nil, providers.ProviderRedactAll(providers.ProviderUpstreamError(raw, status, "", "Google Photos"), secrets...)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "Google Photos"+" returned invalid JSON."), secrets...)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactAll(providers.ProviderStatusError(http.StatusBadGateway, "Google Photos"+" returned invalid JSON."), secrets...)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func googlephotosBuildBody(input map[string]any, route GooglephotosRoute) (any, error) {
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

func googlephotosRequireField(input map[string]any, name string) error {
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

func googlephotosPathValue(input map[string]any, name string) (string, error) {
	if err := googlephotosRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func googlephotosBaseURL(base, path string) string {
	if strings.HasPrefix(path, "@picker/") && base == googlephotosAPIBaseURL {
		return "https://photospicker.googleapis.com"
	}
	return base
}
