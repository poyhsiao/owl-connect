package marketing

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const vimeoAPIBaseURL = "https://api.vimeo.com"

type VimeoRoute struct {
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

var vimeoRequiredFields = map[string][]string{
	"vimeo.add_video_tags":             nil,
	"vimeo.add_video_to_folder":        []string{"folderId", "videoId"},
	"vimeo.add_video_to_showcase":      []string{"showcaseId", "videoId"},
	"vimeo.create_folder":              []string{"name"},
	"vimeo.delete_folder":              []string{"folderId"},
	"vimeo.delete_video":               nil,
	"vimeo.delete_video_tag":           nil,
	"vimeo.download_video_file":        []string{"videoId"},
	"vimeo.get_current_user":           nil,
	"vimeo.get_folder":                 []string{"folderId"},
	"vimeo.get_showcase":               []string{"showcaseId"},
	"vimeo.get_video":                  nil,
	"vimeo.get_video_download_links":   nil,
	"vimeo.list_folder_videos":         []string{"folderId"},
	"vimeo.list_folders":               nil,
	"vimeo.list_showcase_videos":       []string{"showcaseId"},
	"vimeo.list_showcases":             nil,
	"vimeo.list_user_videos":           nil,
	"vimeo.list_video_tags":            []string{"videoId"},
	"vimeo.remove_video_from_folder":   []string{"folderId", "videoId"},
	"vimeo.remove_video_from_showcase": []string{"showcaseId", "videoId"},
	"vimeo.replace_video_from_url":     []string{"videoId", "sourceUrl", "fileName"},
	"vimeo.update_folder":              []string{"folderId", "name"},
	"vimeo.update_video":               []string{"videoId"},
	"vimeo.upload_video_from_url":      []string{"sourceUrl"},
}

var vimeoRoutes = map[string]VimeoRoute{
	"vimeo.add_video_tags": {
		Method: "PUT",
		Path:   "/videos/{videoId}/tags",
		PathMap: map[string]string{
			"{videoId}": "videoId",
		},
		Body:          []string{"tags"},
		ExtraRequired: []string{"videoId"},
	},
	"vimeo.add_video_to_folder": {
		Method: "PUT",
		Path:   "{userScope}/projects/{folderId}/videos/{videoId}",
		PathMap: map[string]string{
			"{folderId}": "folderId",
			"{videoId}":  "videoId",
		},
		ExtraRequired: []string{"folderId", "videoId"},
	},
	"vimeo.add_video_to_showcase": {
		Method: "PUT",
		Path:   "{userScope}/albums/{showcaseId}/videos/{videoId}",
		PathMap: map[string]string{
			"{showcaseId}": "showcaseId",
			"{videoId}":    "videoId",
		},
		ExtraRequired: []string{"showcaseId", "videoId"},
	},
	"vimeo.create_folder": {
		Method: "POST",
		Path:   "{userScope}/projects",
		BodyMap: map[string]string{
			"name":              "name",
			"parent_folder_uri": "parentFolderUri",
		},
	},
	"vimeo.delete_folder": {
		Method: "DELETE",
		Path:   "{userScope}/projects/{folderId}",
		PathMap: map[string]string{
			"{folderId}": "folderId",
		},
		BodyMap: map[string]string{
			"should_delete_clips": "shouldDeleteVideos",
		},
		ExtraRequired: []string{"folderId"},
	},
	"vimeo.delete_video": {
		Method: "DELETE",
		Path:   "/videos/{videoId}",
		PathMap: map[string]string{
			"{videoId}": "videoId",
		},
		ExtraRequired: []string{"videoId"},
	},
	"vimeo.delete_video_tag": {
		Method: "DELETE",
		Path:   "/videos/{videoId}/tags/{tag}",
		PathMap: map[string]string{
			"{tag}":     "tag",
			"{videoId}": "videoId",
		},
		ExtraRequired: []string{"videoId", "tag"},
	},
	"vimeo.download_video_file": {
		Method: "GET",
		Path:   "/videos/{videoId}",
		PathMap: map[string]string{
			"{videoId}": "videoId",
		},
		ExtraRequired: []string{"videoId"},
	},
	"vimeo.get_current_user": {
		Method: "GET",
		Path:   "/me",
	},
	"vimeo.get_folder": {
		Method: "GET",
		Path:   "{userScope}/projects/{folderId}",
		PathMap: map[string]string{
			"{folderId}": "folderId",
		},
		ExtraRequired: []string{"folderId"},
	},
	"vimeo.get_showcase": {
		Method: "GET",
		Path:   "{userScope}/albums/{showcaseId}",
		PathMap: map[string]string{
			"{showcaseId}": "showcaseId",
		},
		ExtraRequired: []string{"showcaseId"},
	},
	"vimeo.get_video": {
		Method: "GET",
		Path:   "/videos/{videoId}",
		PathMap: map[string]string{
			"{videoId}": "videoId",
		},
		ExtraRequired: []string{"videoId"},
	},
	"vimeo.get_video_download_links": {
		Method: "GET",
		Path:   "/videos/{videoId}",
		PathMap: map[string]string{
			"{videoId}": "videoId",
		},
		ExtraRequired: []string{"videoId"},
	},
	"vimeo.list_folder_videos": {
		Method: "GET",
		Path:   "{userScope}/projects/{folderId}/videos",
		PathMap: map[string]string{
			"{folderId}": "folderId",
		},
		QueryMap: map[string]string{
			"direction":          "direction",
			"include_subfolders": "includeSubfolders",
			"page":               "page",
			"per_page":           "perPage",
			"query":              "query",
			"sort":               "sort",
		},
		ExtraRequired: []string{"folderId"},
	},
	"vimeo.list_folders": {
		Method: "GET",
		Path:   "{userScope}/projects",
		QueryMap: map[string]string{
			"direction": "direction",
			"page":      "page",
			"per_page":  "perPage",
			"query":     "query",
			"sort":      "sort",
		},
	},
	"vimeo.list_showcase_videos": {
		Method: "GET",
		Path:   "{userScope}/albums/{showcaseId}/videos",
		PathMap: map[string]string{
			"{showcaseId}": "showcaseId",
		},
		QueryMap: map[string]string{
			"direction": "direction",
			"page":      "page",
			"per_page":  "perPage",
			"sort":      "sort",
		},
		ExtraRequired: []string{"showcaseId"},
	},
	"vimeo.list_showcases": {
		Method: "GET",
		Path:   "{userScope}/albums",
		QueryMap: map[string]string{
			"direction": "direction",
			"page":      "page",
			"per_page":  "perPage",
			"query":     "query",
			"sort":      "sort",
		},
	},
	"vimeo.list_user_videos": {
		Method: "GET",
		Path:   "{userScope}/videos",
		QueryMap: map[string]string{
			"direction": "direction",
			"filter":    "filter",
			"page":      "page",
			"per_page":  "perPage",
			"query":     "query",
			"sort":      "sort",
		},
	},
	"vimeo.list_video_tags": {
		Method: "GET",
		Path:   "/videos/{videoId}/tags",
		PathMap: map[string]string{
			"{videoId}": "videoId",
		},
		QueryMap: map[string]string{
			"page":     "page",
			"per_page": "perPage",
		},
		ExtraRequired: []string{"videoId"},
	},
	"vimeo.remove_video_from_folder": {
		Method: "DELETE",
		Path:   "{userScope}/projects/{folderId}/videos/{videoId}",
		PathMap: map[string]string{
			"{folderId}": "folderId",
			"{videoId}":  "videoId",
		},
		ExtraRequired: []string{"folderId", "videoId"},
	},
	"vimeo.remove_video_from_showcase": {
		Method: "DELETE",
		Path:   "{userScope}/albums/{showcaseId}/videos/{videoId}",
		PathMap: map[string]string{
			"{showcaseId}": "showcaseId",
			"{videoId}":    "videoId",
		},
		ExtraRequired: []string{"showcaseId", "videoId"},
	},
	"vimeo.replace_video_from_url": {
		Method: "POST",
		Path:   "/videos/{videoId}/versions",
		PathMap: map[string]string{
			"{videoId}": "videoId",
		},
		BodyMap: map[string]string{
			"file_name":       "fileName",
			"sourceSizeBytes": "sourceSizeBytes",
			"sourceUrl":       "sourceUrl",
		},
		ExtraRequired: []string{"videoId", "sourceUrl", "fileName"},
	},
	"vimeo.update_folder": {
		Method: "PATCH",
		Path:   "{userScope}/projects/{folderId}",
		PathMap: map[string]string{
			"{folderId}": "folderId",
		},
		BodyMap: map[string]string{
			"name": "name",
		},
		ExtraRequired: []string{"folderId", "name"},
	},
	"vimeo.update_video": {
		Method: "PATCH",
		Path:   "/videos/{videoId}",
		PathMap: map[string]string{
			"{videoId}": "videoId",
		},
		BodyMap: map[string]string{
			"description": "description",
			"license":     "license",
			"name":        "name",
		},
		ExtraRequired: []string{"videoId"},
	},
	"vimeo.upload_video_from_url": {
		Method: "POST",
		Path:   "{userScope}/videos",
		BodyMap: map[string]string{
			"description": "description",
			"name":        "name",
			"privacy":     "privacy",
			"upload_link": "uploadLink",
		},
	},
}

type VimeoExecutor struct {
	client   *http.Client
	baseURL  string
	tokenURL string
}

func NewVimeoExecutor() *VimeoExecutor {
	return &VimeoExecutor{client: http.DefaultClient, baseURL: vimeoAPIBaseURL, tokenURL: "https://api.vimeo.com/oauth/access_token"}
}

func (e *VimeoExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := vimeoRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	credential, err := providers.ReadOAuth2Credential(req.Credentials, "Vimeo")
	if err != nil {
		return nil, err
	}
	secrets := credential.Secrets()
	tokenEndpoint := "https://api.vimeo.com/oauth/access_token"
	if credential.TokenURL != "" {
		tokenEndpoint = credential.TokenURL
	}
	token, err := providers.OAuth2AccessToken(ctx, e.client, "Vimeo", providers.OAuth2TokenExchange{
		URL:        tokenEndpoint,
		AuthMethod: "basic",
		GrantType:  "client_credentials",
	}, credential)
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range vimeoRequiredFields[req.ActionID] {
		if err := vimeoRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := vimeoRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path
	path = strings.ReplaceAll(path, "{userScope}", vimeouserPath(input))

	for _, key := range route.PathKeys {
		value, err := vimeoPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := vimeoPathValue(input, key)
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

	var body any
	if req.ActionID == "vimeo.replace_video_from_url" {
		body, err = vimeoReplaceBody(input)
	} else {
		body, err = vimeoBuildBody(input, route)
	}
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
		return nil, providers.ProviderRedactAll(providers.ProviderUpstreamError(raw, status, "", "Vimeo"), secrets...)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "Vimeo"+" returned invalid JSON."), secrets...)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactAll(providers.ProviderStatusError(http.StatusBadGateway, "Vimeo"+" returned invalid JSON."), secrets...)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func vimeoBuildBody(input map[string]any, route VimeoRoute) (any, error) {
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

func vimeoRequireField(input map[string]any, name string) error {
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

func vimeoPathValue(input map[string]any, name string) (string, error) {
	if err := vimeoRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func vimeouserPath(input map[string]any) string {
	userID := strings.TrimSpace(providers.ProviderOptionalString(input, "userId"))
	if userID == "" {
		return "/me"
	}
	return "/users/" + strings.ReplaceAll(url.PathEscape(userID), "+", "%20")
}

func vimeoReplaceBody(input map[string]any) (any, error) {
	link, err := providers.ProviderInputString(input, "sourceUrl")
	if err != nil {
		return nil, err
	}
	if !strings.HasPrefix(link, "http://") && !strings.HasPrefix(link, "https://") {
		return nil, contract.Errorf(contract.ErrInvalidInput, "sourceUrl must be an http(s) URL.")
	}
	upload := map[string]any{"approach": "pull", "link": link}
	if size, ok, err := providers.ProviderOptionalNumber(input, "sourceSizeBytes"); err != nil {
		return nil, err
	} else if ok {
		upload["size"] = size
	}
	return map[string]any{"file_name": input["fileName"], "upload": upload}, nil
}
