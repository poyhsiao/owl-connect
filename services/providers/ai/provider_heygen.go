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

const heygenAPIBaseURL = "https://api.heygen.com"

type HeygenRoute struct {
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

var heygenRequiredFields = map[string][]string{
	"heygen.delete_asset":            []string{"assetId"},
	"heygen.delete_video":            []string{"videoId"},
	"heygen.generate_template_video": []string{"templateId", "variables"},
	"heygen.generate_video":          []string{"videoInputs"},
	"heygen.get_avatar":              []string{"avatarId"},
	"heygen.get_current_user":        nil,
	"heygen.get_remaining_quota":     nil,
	"heygen.get_shareable_video_url": []string{"videoId"},
	"heygen.get_template":            []string{"templateId"},
	"heygen.get_video_status":        []string{"videoId"},
	"heygen.list_assets":             nil,
	"heygen.list_avatars":            nil,
	"heygen.list_folders":            nil,
	"heygen.list_templates":          nil,
	"heygen.list_videos":             nil,
	"heygen.list_voices":             nil,
	"heygen.upload_asset":            []string{"contentBase64", "mimeType"},
}

var heygenRoutes = map[string]HeygenRoute{
	"heygen.delete_asset": {
		Method: "POST",
		Path:   "/v1/asset/{assetId}/delete",
		PathMap: map[string]string{
			"{assetId}": "assetId",
		},
		ExtraRequired: []string{"assetId"},
	},
	"heygen.delete_video": {
		Method:        "DELETE",
		Path:          "/v1/video.delete",
		Query:         []string{"videoId"},
		ExtraRequired: []string{"videoId"},
	},
	"heygen.generate_template_video": {
		Method: "POST",
		Path:   "/v2/template/{templateId}/generate",
		PathMap: map[string]string{
			"{templateId}": "templateId",
		},
		Body:          []string{"title", "test", "caption", "dimension", "includeGif", "enableSharing", "folderId", "brandVoiceId", "callbackUrl", "keepTextVerticallyCentered", "variables"},
		ExtraRequired: []string{"templateId", "variables"},
	},
	"heygen.generate_video": {
		Method: "POST",
		Path:   "/v2/video/generate",
		BodyMap: map[string]string{
			"aspectRatio": "aspect_ratio",
			"callbackId":  "callback_id",
			"callbackUrl": "callback_url",
			"caption":     "caption",
			"dimension":   "dimension",
			"folderId":    "folder_id",
			"test":        "test",
			"title":       "title",
			"videoInputs": "video_inputs",
		},
	},
	"heygen.get_avatar": {
		Method: "GET",
		Path:   "/v2/avatar/{avatarId}/details",
		PathMap: map[string]string{
			"{avatarId}": "avatarId",
		},
		ExtraRequired: []string{"avatarId"},
	},
	"heygen.get_current_user": {
		Method: "GET",
		Path:   "/v1/user/me",
	},
	"heygen.get_remaining_quota": {
		Method: "GET",
		Path:   "/v2/user/remaining_quota",
	},
	"heygen.get_shareable_video_url": {
		Method:        "POST",
		Path:          "/v1/video/share",
		Body:          []string{"videoId"},
		ExtraRequired: []string{"videoId"},
	},
	"heygen.get_template": {
		Method: "GET",
		Path:   "/v3/template/{templateId}",
		PathMap: map[string]string{
			"{templateId}": "templateId",
		},
		ExtraRequired: []string{"templateId"},
	},
	"heygen.get_video_status": {
		Method:        "GET",
		Path:          "/v1/video_status.get",
		Query:         []string{"videoId"},
		ExtraRequired: []string{"videoId"},
	},
	"heygen.list_assets": {
		Method: "GET",
		Path:   "/v1/asset/list",
	},
	"heygen.list_avatars": {
		Method: "GET",
		Path:   "/v2/avatars",
	},
	"heygen.list_folders": {
		Method: "GET",
		Path:   "/v1/folders",
	},
	"heygen.list_templates": {
		Method: "GET",
		Path:   "/v2/templates",
	},
	"heygen.list_videos": {
		Method: "GET",
		Path:   "/v1/video.list",
	},
	"heygen.list_voices": {
		Method: "GET",
		Path:   "/v2/voices",
	},
	"heygen.upload_asset": {
		Method: "POST",
		Path:   "/v3/assets",
		BodyMap: map[string]string{
			"contentBase64": "content_base64",
			"fileName":      "file_name",
			"mimeType":      "mime_type",
		},
		ExtraRequired: []string{"contentBase64", "mimeType"},
	},
}

type HeygenExecutor struct {
	client  *http.Client
	baseURL string
}

func NewHeygenExecutor() *HeygenExecutor {
	return &HeygenExecutor{client: http.DefaultClient, baseURL: heygenAPIBaseURL}
}

func (e *HeygenExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := heygenRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	credential, err := providers.ReadOAuth2Credential(req.Credentials, "HeyGen")
	if err != nil {
		return nil, err
	}
	secrets := credential.Secrets()
	tokenEndpoint := ""
	if credential.TokenURL != "" {
		tokenEndpoint = credential.TokenURL
	}
	token, err := providers.OAuth2AccessToken(ctx, e.client, "HeyGen", providers.OAuth2TokenExchange{
		URL: tokenEndpoint,
	}, credential)
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range heygenRequiredFields[req.ActionID] {
		if err := heygenRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := heygenRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := heygenPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := heygenPathValue(input, key)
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
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	method := route.Method
	if method == "" {
		method = http.MethodGet
	}
	headers := map[string]string{"accept": "application/json", "authorization": "Bearer " + token}

	body, err := heygenBuildBody(input, route)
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
		return nil, providers.ProviderRedactAll(providers.ProviderUpstreamError(raw, status, "", "HeyGen"), secrets...)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "HeyGen"+" returned invalid JSON."), secrets...)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactAll(providers.ProviderStatusError(http.StatusBadGateway, "HeyGen"+" returned invalid JSON."), secrets...)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func heygenBuildBody(input map[string]any, route HeygenRoute) (any, error) {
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

func heygenRequireField(input map[string]any, name string) error {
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

func heygenPathValue(input map[string]any, name string) (string, error) {
	if err := heygenRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}
