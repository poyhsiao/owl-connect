package social

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	youtubeAPIBaseURL    = "https://www.googleapis.com/youtube/v3"
	youtubeTokenURL      = "https://oauth2.googleapis.com/token"
	youtubeMaxMediaBytes = 32 << 20
)

type YoutubeRoute struct {
	Method       string
	Path         string
	FixedQuery   map[string]string
	Query        []string
	QueryCSV     []string
	DefaultPart  string
	ExtraRequire []string
}

var youtubeRequiredFields = map[string][]string{
	"youtube.add_video_to_playlist":   {"playlistId", "videoId"},
	"youtube.create_comment_reply":    nil,
	"youtube.create_playlist":         {"title"},
	"youtube.delete_caption":          nil,
	"youtube.delete_playlist":         nil,
	"youtube.delete_playlist_item":    nil,
	"youtube.delete_video":            nil,
	"youtube.download_caption":        {"captionId"},
	"youtube.get_video_rating":        nil,
	"youtube.list_caption_tracks":     nil,
	"youtube.list_channels":           nil,
	"youtube.list_comment_threads":    nil,
	"youtube.list_comments":           nil,
	"youtube.list_i18n_languages":     nil,
	"youtube.list_i18n_regions":       nil,
	"youtube.list_playlist_items":     {"playlistId"},
	"youtube.list_playlists":          nil,
	"youtube.list_video_categories":   nil,
	"youtube.list_videos":             nil,
	"youtube.post_comment":            nil,
	"youtube.rate_video":              nil,
	"youtube.search":                  {"q"},
	"youtube.set_thumbnail_from_url":  {"videoId", "imageUrl"},
	"youtube.update_caption":          {"captionId"},
	"youtube.update_playlist":         {"playlistId", "title"},
	"youtube.update_playlist_item":    {"playlistItemId", "playlistId", "videoId"},
	"youtube.update_video":            {"videoId", "title"},
	"youtube.upload_caption_from_url": {"captionUrl", "videoId", "language"},
	"youtube.upload_video_from_url":   {"mediaUrl", "title"},
}

var youtubeRoutes = map[string]YoutubeRoute{
	"youtube.search": {
		Path:       "/search",
		FixedQuery: map[string]string{"part": "snippet"},
		Query:      []string{"q", "order", "channelId", "publishedAfter", "publishedBefore", "regionCode", "relevanceLanguage", "safeSearch", "maxResults", "pageToken"},
		QueryCSV:   []string{"type"},
	},
	"youtube.list_videos": {
		Path:         "/videos",
		Query:        []string{"chart", "mine", "maxResults", "pageToken", "regionCode"},
		QueryCSV:     []string{"ids"},
		DefaultPart:  "snippet,contentDetails,statistics,status",
		ExtraRequire: []string{"ids|chart|mine"},
	},
	"youtube.list_channels": {
		Path:         "/channels",
		Query:        []string{"forHandle", "forUsername", "mine", "maxResults", "pageToken"},
		QueryCSV:     []string{"ids"},
		DefaultPart:  "snippet,contentDetails,statistics,status",
		ExtraRequire: []string{"ids|forHandle|forUsername|mine"},
	},
	"youtube.list_playlists": {
		Path:         "/playlists",
		Query:        []string{"channelId", "mine", "maxResults", "pageToken"},
		QueryCSV:     []string{"ids"},
		DefaultPart:  "snippet,contentDetails,status",
		ExtraRequire: []string{"ids|channelId|mine"},
	},
	"youtube.list_playlist_items": {
		Path:        "/playlistItems",
		Query:       []string{"playlistId", "maxResults", "pageToken"},
		DefaultPart: "snippet,contentDetails,status",
	},
	"youtube.create_playlist": {
		Method:     http.MethodPost,
		Path:       "/playlists",
		FixedQuery: map[string]string{"part": "snippet,status"},
	},
	"youtube.update_playlist": {
		Method: http.MethodPut,
		Path:   "/playlists",
	},
	"youtube.delete_playlist": {
		Method:       http.MethodDelete,
		Path:         "/playlists",
		ExtraRequire: []string{"playlistId"},
	},
	"youtube.add_video_to_playlist": {
		Method: http.MethodPost,
		Path:   "/playlistItems",
	},
	"youtube.update_playlist_item": {
		Method: http.MethodPut,
		Path:   "/playlistItems",
	},
	"youtube.delete_playlist_item": {
		Method:       http.MethodDelete,
		Path:         "/playlistItems",
		ExtraRequire: []string{"playlistItemId"},
	},
	"youtube.list_comment_threads": {
		Path:         "/commentThreads",
		Query:        []string{"videoId", "channelId", "allThreadsRelatedToChannelId", "maxResults", "pageToken", "order", "textFormat"},
		QueryCSV:     []string{"ids"},
		DefaultPart:  "snippet,replies",
		ExtraRequire: []string{"ids|videoId|channelId|allThreadsRelatedToChannelId"},
	},
	"youtube.list_comments": {
		Path:         "/comments",
		Query:        []string{"parentId", "maxResults", "pageToken", "textFormat"},
		QueryCSV:     []string{"ids"},
		DefaultPart:  "snippet",
		ExtraRequire: []string{"ids|parentId"},
	},
	"youtube.post_comment": {
		Method:       http.MethodPost,
		Path:         "/commentThreads",
		FixedQuery:   map[string]string{"part": "snippet"},
		ExtraRequire: []string{"videoId", "channelId", "textOriginal"},
	},
	"youtube.create_comment_reply": {
		Method:       http.MethodPost,
		Path:         "/comments",
		FixedQuery:   map[string]string{"part": "snippet"},
		ExtraRequire: []string{"parentId", "textOriginal"},
	},
	"youtube.upload_video_from_url": {
		Method: http.MethodPost,
		Path:   "/videos",
	},
	"youtube.update_video": {
		Method: http.MethodPut,
		Path:   "/videos",
	},
	"youtube.delete_video": {
		Method:       http.MethodDelete,
		Path:         "/videos",
		ExtraRequire: []string{"videoId"},
	},
	"youtube.get_video_rating": {
		Path:         "/videos/getRating",
		ExtraRequire: []string{"ids"},
	},
	"youtube.rate_video": {
		Method:       http.MethodPost,
		Path:         "/videos/rate",
		ExtraRequire: []string{"videoId", "rating"},
	},
	"youtube.set_thumbnail_from_url": {
		Method: http.MethodPost,
		Path:   "/thumbnails/set",
	},
	"youtube.download_caption": {
		Path:  "/captions/{captionId}",
		Query: []string{"tfmt", "tlang"},
	},
	"youtube.list_caption_tracks": {
		Path:         "/captions",
		Query:        []string{"videoId"},
		QueryCSV:     []string{"ids"},
		DefaultPart:  "snippet",
		ExtraRequire: []string{"ids|videoId"},
	},
	"youtube.upload_caption_from_url": {
		Method: http.MethodPost,
		Path:   "/captions",
	},
	"youtube.update_caption": {
		Method:     http.MethodPut,
		Path:       "/captions",
		FixedQuery: map[string]string{"part": "snippet"},
	},
	"youtube.delete_caption": {
		Method:       http.MethodDelete,
		Path:         "/captions",
		ExtraRequire: []string{"captionId"},
	},
	"youtube.list_video_categories": {
		Path:         "/videoCategories",
		Query:        []string{"regionCode"},
		QueryCSV:     []string{"ids"},
		DefaultPart:  "snippet",
		ExtraRequire: []string{"ids|regionCode"},
	},
	"youtube.list_i18n_languages": {
		Path:        "/i18nLanguages",
		Query:       []string{"hl"},
		DefaultPart: "snippet",
	},
	"youtube.list_i18n_regions": {
		Path:        "/i18nRegions",
		Query:       []string{"hl"},
		DefaultPart: "snippet",
	},
}

type YoutubeExecutor struct {
	client   *http.Client
	baseURL  string
	tokenURL string
}

func NewYoutubeExecutor() *YoutubeExecutor {
	return &YoutubeExecutor{client: http.DefaultClient, baseURL: youtubeAPIBaseURL, tokenURL: youtubeTokenURL}
}

func (e *YoutubeExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := youtubeRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	credential, err := providers.ReadOAuth2Credential(req.Credentials, "YouTube")
	if err != nil {
		return nil, err
	}
	secrets := credential.Secrets()
	tokenEndpoint := e.tokenURL
	if credential.TokenURL != "" {
		tokenEndpoint = credential.TokenURL
	}
	token, err := providers.OAuth2AccessToken(ctx, e.client, "YouTube", providers.OAuth2TokenExchange{
		URL: tokenEndpoint, AuthMethod: "form", GrantType: "client_credentials",
	}, credential)
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range youtubeRequiredFields[req.ActionID] {
		if err := youtubeRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequire {
		group := strings.Split(field, "|")
		if len(group) > 1 {
			if err := youtubeRequireOneOf(input, group); err != nil {
				return nil, err
			}
			continue
		}
		if err := youtubeRequireField(input, field); err != nil {
			return nil, err
		}
	}
	if err := youtubeValidateExtra(req.ActionID, input); err != nil {
		return nil, err
	}

	headers := map[string]string{"accept": "application/json", "authorization": "Bearer " + token}
	query := youtubeQuery(input, route)
	if route.Method == http.MethodDelete {
		if id := youtubeDeleteID(route.Path, input); id != "" {
			query.Set("id", id)
		}
	}
	target := providers.ProviderURL(e.baseURL, routePath(route.Path, input), query)

	switch req.ActionID {
	case "youtube.upload_video_from_url":
		return youtubeUploadVideoFromURL(ctx, e, token, input, secrets...)
	case "youtube.set_thumbnail_from_url":
		return youtubeSetThumbnailFromURL(ctx, e, token, input, secrets...)
	case "youtube.upload_caption_from_url":
		return youtubeUploadCaptionFromURL(ctx, e, token, input, secrets...)
	case "youtube.download_caption":
		return youtubeDownloadCaption(ctx, e, token, input, secrets...)
	}

	method := route.Method
	if method == "" {
		method = http.MethodGet
	}
	body, err := youtubeBody(req.ActionID, input)
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secrets...)
	}
	call := providers.ProviderCall{Method: method, URL: target, Headers: headers}
	if body != nil {
		call.Body = body
		call.Headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secrets...)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactAll(providers.ProviderUpstreamError(raw, status, "", "YouTube"), secrets...)
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return map[string]any{}, nil
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if parseErr != nil {
		return nil, providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "YouTube returned invalid JSON."), secrets...)
	}
	return payload, nil
}

func youtubeQuery(input map[string]any, route YoutubeRoute) url.Values {
	query := url.Values{}
	for key, value := range route.FixedQuery {
		query.Set(key, value)
	}
	if route.DefaultPart != "" {
		query.Set("part", youtubePart(input, route.DefaultPart))
	}
	for _, key := range route.Query {
		value, ok := input[key]
		if !ok || value == nil {
			continue
		}
		if key == "mine" {
			if providers.ProviderStringValue(value) == "true" {
				query.Set("mine", "true")
			}
			continue
		}
		if text := providers.ProviderStringValue(value); text != "" {
			query.Set(youtubeQueryKey(key), text)
		}
	}
	for _, key := range route.QueryCSV {
		items, ok, err := providers.ProviderStringList(input, key)
		if err == nil && ok && len(items) > 0 {
			query.Set(youtubeQueryKey(key), strings.Join(items, ","))
		}
	}
	if route.Path == "/videos/rate" {
		query.Set("id", providers.ProviderStringValue(input["videoId"]))
		query.Set("rating", providers.ProviderStringValue(input["rating"]))
	}
	if route.Path == "/videos/getRating" {
		query.Set("id", providers.ProviderStringValue(input["ids"]))
	}
	if route.Path == "/playlists" && route.Method == http.MethodPut {
		query.Set("part", youtubePlaylistMutationPart(input))
	}
	if (route.Path == "/playlistItems" || route.Path == "/captions") && route.Method != http.MethodGet {
		query.Set("part", "snippet")
	}
	if route.Path == "/videos" && route.Method == http.MethodPut {
		query.Set("part", "snippet,status")
	}
	return query
}

func youtubeQueryKey(field string) string {
	if field == "ids" {
		return "id"
	}
	return field
}

func youtubePlaylistMutationPart(input map[string]any) string {
	parts := make([]string, 0, 2)
	if input["title"] != nil || input["description"] != nil {
		parts = append(parts, "snippet")
	}
	if input["privacyStatus"] != nil {
		parts = append(parts, "status")
	}
	if len(parts) == 0 {
		return "snippet"
	}
	return strings.Join(parts, ",")
}

func youtubeDeleteID(apiPath string, input map[string]any) string {
	switch apiPath {
	case "/videos":
		return providers.ProviderStringValue(input["videoId"])
	case "/playlists":
		return providers.ProviderStringValue(input["playlistId"])
	case "/playlistItems":
		return providers.ProviderStringValue(input["playlistItemId"])
	case "/captions":
		return providers.ProviderStringValue(input["captionId"])
	}
	return ""
}

func routePath(apiPath string, input map[string]any) string {
	return strings.ReplaceAll(apiPath, "{captionId}", url.PathEscape(providers.ProviderStringValue(input["captionId"])))
}

func youtubePart(input map[string]any, fallback string) string {
	items, ok, err := providers.ProviderStringList(input, "part")
	if err == nil && ok && len(items) > 0 {
		return strings.Join(items, ",")
	}
	return fallback
}

func youtubeBody(action string, input map[string]any) (any, error) {
	switch action {
	case "youtube.create_playlist", "youtube.update_playlist":
		return youtubePlaylistBody(input, action == "youtube.update_playlist")
	case "youtube.add_video_to_playlist", "youtube.update_playlist_item":
		return youtubePlaylistItemBody(input, action == "youtube.update_playlist_item")
	case "youtube.post_comment":
		videoID, err := providers.ProviderInputString(input, "videoId")
		if err != nil {
			return nil, err
		}
		channelID, err := providers.ProviderInputString(input, "channelId")
		if err != nil {
			return nil, err
		}
		text, err := providers.ProviderInputString(input, "textOriginal")
		if err != nil {
			return nil, err
		}
		return map[string]any{"snippet": map[string]any{
			"videoId": videoID, "channelId": channelID,
			"topLevelComment": map[string]any{"snippet": map[string]any{"textOriginal": text}},
		}}, nil
	case "youtube.create_comment_reply":
		parentID, err := providers.ProviderInputString(input, "parentId")
		if err != nil {
			return nil, err
		}
		text, err := providers.ProviderInputString(input, "textOriginal")
		if err != nil {
			return nil, err
		}
		return map[string]any{"snippet": map[string]any{"parentId": parentID, "textOriginal": text}}, nil
	case "youtube.update_video":
		videoID, err := providers.ProviderInputString(input, "videoId")
		if err != nil {
			return nil, err
		}
		title, err := providers.ProviderInputString(input, "title")
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"id": videoID,
			"snippet": youtubeCompact(map[string]any{
				"title": title, "description": input["description"], "tags": input["tags"], "categoryId": input["categoryId"],
			}),
			"status": youtubeCompact(map[string]any{"privacyStatus": input["privacyStatus"]}),
		}, nil
	case "youtube.update_caption":
		snippet := youtubeCompact(map[string]any{"name": input["name"], "isDraft": input["isDraft"]})
		if len(snippet) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "name or isDraft is required.")
		}
		captionID, err := providers.ProviderInputString(input, "captionId")
		if err != nil {
			return nil, err
		}
		return map[string]any{"id": captionID, "snippet": snippet}, nil
	}
	return nil, nil
}

func youtubePlaylistBody(input map[string]any, update bool) (any, error) {
	snippet := youtubeCompact(map[string]any{
		"title": input["title"], "description": input["description"],
	})
	status := youtubeCompact(map[string]any{"privacyStatus": input["privacyStatus"]})
	if !update {
		if title, err := providers.ProviderInputString(input, "title"); err != nil {
			return nil, err
		} else {
			snippet["title"] = title
		}
		if status["privacyStatus"] == nil {
			status["privacyStatus"] = "private"
		}
		return map[string]any{"snippet": snippet, "status": status}, nil
	}
	playlistID, err := providers.ProviderInputString(input, "playlistId")
	if err != nil {
		return nil, err
	}
	body := map[string]any{"id": playlistID}
	parts := make([]string, 0, 2)
	if len(snippet) > 0 {
		body["snippet"] = snippet
		parts = append(parts, "snippet")
	}
	if len(status) > 0 {
		body["status"] = status
		parts = append(parts, "status")
	}
	return body, nil
}

func youtubePlaylistItemBody(input map[string]any, update bool) (any, error) {
	playlistID, err := providers.ProviderInputString(input, "playlistId")
	if err != nil {
		return nil, err
	}
	videoID, err := providers.ProviderInputString(input, "videoId")
	if err != nil {
		return nil, err
	}
	snippet := youtubeCompact(map[string]any{
		"playlistId": playlistID,
		"resourceId": map[string]any{"kind": "youtube#video", "videoId": videoID},
		"position":   input["position"],
		"note":       input["note"],
	})
	if !update {
		return map[string]any{"snippet": snippet}, nil
	}
	itemID, err := providers.ProviderInputString(input, "playlistItemId")
	if err != nil {
		return nil, err
	}
	return map[string]any{"id": itemID, "snippet": snippet}, nil
}

func youtubeCompact(values map[string]any) map[string]any {
	out := map[string]any{}
	for key, value := range values {
		if value == nil {
			continue
		}
		if text, ok := value.(string); ok && strings.TrimSpace(text) == "" {
			continue
		}
		out[key] = value
	}
	return out
}

func youtubeValidateExtra(action string, input map[string]any) error {
	switch action {
	case "youtube.update_playlist", "youtube.update_playlist_item", "youtube.add_video_to_playlist", "youtube.update_video", "youtube.post_comment", "youtube.create_comment_reply", "youtube.update_caption", "youtube.rate_video", "youtube.get_video_rating", "youtube.delete_playlist", "youtube.delete_playlist_item", "youtube.delete_video", "youtube.delete_caption":
		for _, field := range youtubeRoutes[action].ExtraRequire {
			if !strings.Contains(field, "|") {
				if err := youtubeRequireField(input, field); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func youtubeRequireField(input map[string]any, name string) error {
	value, ok := input[name]
	if !ok || value == nil {
		return contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
	}
	if text, ok := value.(string); ok && strings.TrimSpace(text) == "" {
		return contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
	}
	return nil
}

func youtubeRequireOneOf(input map[string]any, fields []string) error {
	for _, field := range fields {
		if value, ok := input[field]; ok && value != nil {
			if items, isList := value.([]any); isList {
				if len(items) > 0 {
					return nil
				}
				continue
			}
			if text, isString := value.(string); isString && strings.TrimSpace(text) == "" {
				continue
			}
			return nil
		}
	}
	return contract.Errorf(contract.ErrInvalidInput, "one of %s is required.", strings.Join(fields, ", "))
}

func youtubeUploadBase(base string) string {
	base = strings.TrimRight(base, "/")
	if strings.HasSuffix(base, "/youtube/v3") {
		return strings.TrimSuffix(base, "/youtube/v3") + "/upload/youtube/v3"
	}
	return base + "/upload/youtube/v3"
}

func youtubeFetchMedia(ctx context.Context, client *http.Client, input map[string]any, urlField string) ([]byte, string, string, error) {
	link, err := providers.ProviderInputString(input, urlField)
	if err != nil {
		return nil, "", "", err
	}
	parsed, err := url.Parse(link)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return nil, "", "", contract.Errorf(contract.ErrInvalidInput, "%s must be an http(s) URL.", urlField)
	}
	if strings.EqualFold(parsed.Hostname(), "169.254.169.254") || strings.EqualFold(parsed.Hostname(), "metadata.google.internal") {
		return nil, "", "", contract.Errorf(contract.ErrInvalidInput, "%s must not target cloud metadata hosts.", urlField)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
	if err != nil {
		return nil, "", "", contract.Errorf(contract.ErrInvalidInput, "%s must be a valid URL.", urlField)
	}
	response, err := providers.ProviderHTTPClient(ctx, client).Do(request)
	if err != nil {
		return nil, "", "", contract.Errorf(contract.ErrProviderRequest, "YouTube could not fetch %s.", urlField)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, "", "", contract.Errorf(contract.ErrProviderRequest, "YouTube could not fetch %s (HTTP %d).", urlField, response.StatusCode)
	}
	data, err := readBounded(response.Body, youtubeMaxMediaBytes)
	if err != nil {
		return nil, "", "", contract.Errorf(contract.ErrProviderRequest, "YouTube %s exceeds the upload limit.", urlField)
	}
	mimeType := providers.ProviderOptionalString(input, "mimeType")
	if mimeType == "" {
		mimeType = response.Header.Get("content-type")
	}
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	fileName := providers.ProviderOptionalString(input, "fileName")
	if fileName == "" {
		fileName = path.Base(parsed.Path)
	}
	if fileName == "" || fileName == "." || fileName == "/" {
		fileName = "upload"
	}
	return data, mimeType, fileName, nil
}

func readBounded(body io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(body, limit+1))
	if err != nil || int64(len(data)) > limit {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Upload source exceeds the limit.")
	}
	return data, nil
}

func youtubeUploadVideoFromURL(ctx context.Context, e *YoutubeExecutor, token string, input map[string]any, secrets ...string) (any, error) {
	data, mimeType, _, err := youtubeFetchMedia(ctx, e.client, input, "mediaUrl")
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secrets...)
	}
	title, err := providers.ProviderInputString(input, "title")
	if err != nil {
		return nil, err
	}
	metadata := map[string]any{
		"snippet": youtubeCompact(map[string]any{
			"title": title, "description": input["description"], "tags": input["tags"], "categoryId": input["categoryId"],
		}),
		"status": youtubeCompact(map[string]any{"privacyStatus": input["privacyStatus"]}),
	}
	metadata["status"].(map[string]any)["privacyStatus"] = providers.ProviderOptionalString(input, "privacyStatus")
	if metadata["status"].(map[string]any)["privacyStatus"] == "" {
		metadata["status"].(map[string]any)["privacyStatus"] = "private"
	}
	query := url.Values{"uploadType": {"resumable"}, "part": {"snippet,status"}}
	if value, ok := input["notifySubscribers"]; ok && value != nil {
		query.Set("notifySubscribers", providers.ProviderStringValue(value))
	}
	var location http.Header
	session := providers.ProviderCall{
		Method:         http.MethodPost,
		URL:            providers.ProviderURL(youtubeUploadBase(e.baseURL), "/videos", query),
		Headers:        map[string]string{"accept": "application/json", "authorization": "Bearer " + token, "content-type": "application/json; charset=UTF-8", "x-upload-content-length": strconv.Itoa(len(data)), "x-upload-content-type": mimeType},
		Body:           metadata,
		ResponseHeader: &location,
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, session)
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secrets...)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactAll(providers.ProviderUpstreamError(raw, status, "", "YouTube"), secrets...)
	}
	uploadURL := strings.TrimSpace(location.Get("location"))
	if uploadURL == "" {
		return nil, providers.ProviderRedactAll(providers.ProviderStatusError(http.StatusBadGateway, "YouTube resumable upload session is missing."), secrets...)
	}
	if !strings.HasPrefix(uploadURL, "http://") && !strings.HasPrefix(uploadURL, "https://") {
		uploadURL = strings.TrimRight(e.baseURL, "/") + "/" + strings.TrimPrefix(uploadURL, "/")
	}
	upload := providers.ProviderCall{
		Method:  http.MethodPut,
		URL:     uploadURL,
		Headers: map[string]string{"accept": "application/json", "authorization": "Bearer " + token, "content-length": strconv.Itoa(len(data)), "content-type": mimeType},
		RawBody: string(data),
	}
	raw, status, err = providers.DoProviderCall(ctx, e.client, upload)
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secrets...)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactAll(providers.ProviderUpstreamError(raw, status, "", "YouTube"), secrets...)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if parseErr != nil {
		return nil, providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "YouTube returned invalid JSON."), secrets...)
	}
	return payload, nil
}

func youtubeSetThumbnailFromURL(ctx context.Context, e *YoutubeExecutor, token string, input map[string]any, secrets ...string) (any, error) {
	data, mimeType, _, err := youtubeFetchMedia(ctx, e.client, input, "imageUrl")
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secrets...)
	}
	videoID, err := providers.ProviderInputString(input, "videoId")
	if err != nil {
		return nil, err
	}
	query := url.Values{"uploadType": {"media"}, "videoId": {videoID}}
	call := providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     providers.ProviderURL(youtubeUploadBase(e.baseURL), "/thumbnails/set", query),
		Headers: map[string]string{"accept": "application/json", "authorization": "Bearer " + token, "content-type": mimeType},
		RawBody: string(data),
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secrets...)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactAll(providers.ProviderUpstreamError(raw, status, "", "YouTube"), secrets...)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if parseErr != nil {
		return nil, providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "YouTube returned invalid JSON."), secrets...)
	}
	return payload, nil
}

func youtubeUploadCaptionFromURL(ctx context.Context, e *YoutubeExecutor, token string, input map[string]any, secrets ...string) (any, error) {
	data, mimeType, fileName, err := youtubeFetchMedia(ctx, e.client, input, "captionUrl")
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secrets...)
	}
	videoID, err := providers.ProviderInputString(input, "videoId")
	if err != nil {
		return nil, err
	}
	language, err := providers.ProviderInputString(input, "language")
	if err != nil {
		return nil, err
	}
	metadata, err := json.Marshal(map[string]any{"snippet": youtubeCompact(map[string]any{
		"videoId": videoID, "language": language, "name": input["name"], "isDraft": input["isDraft"],
	})})
	if err != nil {
		return nil, providers.ProviderRedactAll(contract.Errorf(contract.ErrInvalidInput, "caption metadata must be JSON-serializable."), secrets...)
	}
	boundary := "youtube-caption-boundary"
	var buffer bytes.Buffer
	buffer.WriteString("--" + boundary + "\r\nContent-Type: application/json; charset=UTF-8\r\n\r\n")
	buffer.Write(metadata)
	buffer.WriteString("\r\n--" + boundary + "\r\nContent-Disposition: form-data; name=\"file\"; filename=\"" + strings.ReplaceAll(fileName, "\"", "") + "\"\r\nContent-Type: " + mimeType + "\r\n\r\n")
	buffer.Write(data)
	buffer.WriteString("\r\n--" + boundary + "--\r\n")
	query := url.Values{"uploadType": {"multipart"}, "part": {"snippet"}}
	call := providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     providers.ProviderURL(youtubeUploadBase(e.baseURL), "/captions", query),
		Headers: map[string]string{"accept": "application/json", "authorization": "Bearer " + token, "content-type": "multipart/related; boundary=" + boundary},
		RawBody: buffer.String(),
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secrets...)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactAll(providers.ProviderUpstreamError(raw, status, "", "YouTube"), secrets...)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if parseErr != nil {
		return nil, providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "YouTube returned invalid JSON."), secrets...)
	}
	return payload, nil
}

func youtubeDownloadCaption(ctx context.Context, e *YoutubeExecutor, token string, input map[string]any, secrets ...string) (any, error) {
	captionID, err := providers.ProviderInputString(input, "captionId")
	if err != nil {
		return nil, err
	}
	query := url.Values{}
	for _, key := range []string{"tfmt", "tlang"} {
		if value := providers.ProviderOptionalString(input, key); value != "" {
			query.Set(key, value)
		}
	}
	call := providers.ProviderCall{
		Method:           http.MethodGet,
		URL:              providers.ProviderURL(e.baseURL, "/captions/"+url.PathEscape(captionID), query),
		Headers:          map[string]string{"accept": "*/*", "authorization": "Bearer " + token},
		MaxResponseBytes: youtubeMaxMediaBytes,
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secrets...)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactAll(providers.ProviderUpstreamError(raw, status, "", "YouTube"), secrets...)
	}
	mimeType := providers.ProviderOptionalString(input, "mimeType")
	if mimeType == "" {
		mimeType = "text/plain"
	}
	fileName := providers.ProviderOptionalString(input, "fileName")
	if fileName == "" {
		fileName = captionID + ".vtt"
	}
	return map[string]any{"caption": map[string]any{
		"id": captionID, "name": fileName, "mimeType": mimeType, "content": string(raw),
	}}, nil
}
