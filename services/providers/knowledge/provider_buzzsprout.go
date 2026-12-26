package knowledge

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

// Official Buzzsprout API base URL; paths are /podcasts, /:podcast_id/... (no version segment).
const buzzsproutBaseURL = "https://www.buzzsprout.com/api"

// buzzsproutExecutor implements the Buzzsprout podcast and episode API.
type buzzsproutExecutor struct {
	client  *http.Client
	baseURL string
}

func NewBuzzsproutExecutor() *buzzsproutExecutor {
	return &buzzsproutExecutor{client: http.DefaultClient, baseURL: buzzsproutBaseURL}
}

func (e *buzzsproutExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, apiKey, err := providers.ResolveAPIKeySecret(req.Credentials, "Buzzsprout", providers.APIKeyHeader("Authorization", "Token token="))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "buzzsprout.list_podcasts":
		payload, err := e.request(ctx, auth, apiKey, http.MethodGet, "/podcasts", nil, nil)
		if err != nil {
			return nil, err
		}
		items, err := buzzsproutObjects(payload, "Buzzsprout podcasts")
		if err != nil {
			return nil, err
		}
		podcasts := make([]any, 0, len(items))
		for _, item := range items {
			podcast, err := buzzsproutPodcast(item)
			if err != nil {
				return nil, err
			}
			podcasts = append(podcasts, podcast)
		}

		return map[string]any{"podcasts": podcasts}, nil

	case "buzzsprout.get_podcast":
		podcastID, err := buzzsproutID(req.Input, "podcastId")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, apiKey, http.MethodGet, "/podcasts/"+strconv.Itoa(podcastID), nil, nil)
		if err != nil {
			return nil, err
		}
		podcast, err := buzzsproutPodcast(payload)
		if err != nil {
			return nil, err
		}

		return map[string]any{"podcast": podcast}, nil

	case "buzzsprout.update_podcast":
		podcastID, err := buzzsproutID(req.Input, "podcastId")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, apiKey, http.MethodPatch, "/podcasts/"+strconv.Itoa(podcastID), buzzsproutPodcastBody(req.Input), nil)
		if err != nil {
			return nil, err
		}
		podcast, err := buzzsproutPodcast(payload)
		if err != nil {
			return nil, err
		}

		return map[string]any{"podcast": podcast}, nil

	case "buzzsprout.list_episodes":
		podcastID, err := buzzsproutID(req.Input, "podcastId")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, apiKey, http.MethodGet, "/"+strconv.Itoa(podcastID)+"/episodes", nil, nil)
		if err != nil {
			return nil, err
		}
		items, err := buzzsproutObjects(payload, "Buzzsprout episodes")
		if err != nil {
			return nil, err
		}
		episodes := make([]any, 0, len(items))
		for _, item := range items {
			episode, err := buzzsproutEpisode(item)
			if err != nil {
				return nil, err
			}
			episodes = append(episodes, episode)
		}

		return map[string]any{"episodes": episodes}, nil

	case "buzzsprout.get_episode":
		podcastID, err := buzzsproutID(req.Input, "podcastId")
		if err != nil {
			return nil, err
		}
		episodeID, err := buzzsproutID(req.Input, "episodeId")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, apiKey, http.MethodGet, buzzsproutEpisodePath(podcastID, episodeID), nil, nil)
		if err != nil {
			return nil, err
		}
		episode, err := buzzsproutEpisode(payload)
		if err != nil {
			return nil, err
		}

		return map[string]any{"episode": episode}, nil

	case "buzzsprout.create_episode":
		podcastID, err := buzzsproutID(req.Input, "podcastId")
		if err != nil {
			return nil, err
		}
		if _, err := providers.ProviderInputString(req.Input, "title"); err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, apiKey, http.MethodPost, "/"+strconv.Itoa(podcastID)+"/episodes", buzzsproutEpisodeBody(req.Input), nil)
		if err != nil {
			return nil, err
		}
		episode, err := buzzsproutEpisode(payload)
		if err != nil {
			return nil, err
		}

		return map[string]any{"episode": episode}, nil

	case "buzzsprout.update_episode":
		podcastID, err := buzzsproutID(req.Input, "podcastId")
		if err != nil {
			return nil, err
		}
		episodeID, err := buzzsproutID(req.Input, "episodeId")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, apiKey, http.MethodPatch, buzzsproutEpisodePath(podcastID, episodeID), buzzsproutEpisodeBody(req.Input), nil)
		if err != nil {
			return nil, err
		}
		episode, err := buzzsproutEpisode(payload)
		if err != nil {
			return nil, err
		}

		return map[string]any{"episode": episode}, nil

	case "buzzsprout.list_podcast_downloads":
		podcastID, err := buzzsproutID(req.Input, "podcastId")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		if date := providers.ProviderOptionalString(req.Input, "date"); date != "" {
			query.Set("date", date)
		}
		payload, err := e.request(ctx, auth, apiKey, http.MethodGet, "/"+strconv.Itoa(podcastID)+"/downloads", nil, query)
		if err != nil {
			return nil, err
		}
		items, err := buzzsproutObjects(payload, "Buzzsprout podcast downloads")
		if err != nil {
			return nil, err
		}
		downloads := make([]any, 0, len(items))
		for _, item := range items {
			record, err := buzzsproutRecord(item, "podcast download")
			if err != nil {
				return nil, err
			}
			episodeID, err := buzzsproutPositive(record["episode_id"], "Buzzsprout download episode_id")
			if err != nil {
				return nil, err
			}
			total, err := buzzsproutNonNegative(record["total"], "Buzzsprout download total")
			if err != nil {
				return nil, err
			}
			downloads = append(downloads, map[string]any{"episodeId": episodeID, "total": total})
		}

		return map[string]any{"downloads": downloads}, nil

	case "buzzsprout.list_episode_downloads":
		podcastID, err := buzzsproutID(req.Input, "podcastId")
		if err != nil {
			return nil, err
		}
		episodeID, err := buzzsproutID(req.Input, "episodeId")
		if err != nil {
			return nil, err
		}
		date, err := providers.ProviderInputString(req.Input, "date")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		query.Set("date", date)
		if page, ok, err := providers.ProviderOptionalInt(req.Input, "page"); err != nil {
			return nil, err
		} else if ok {
			query.Set("page", strconv.Itoa(page))
		}
		if perPage, ok, err := providers.ProviderOptionalInt(req.Input, "perPage"); err != nil {
			return nil, err
		} else if ok {
			query.Set("per_page", strconv.Itoa(perPage))
		}
		payload, err := e.request(ctx, auth, apiKey, http.MethodGet, "/"+strconv.Itoa(podcastID)+"/"+strconv.Itoa(episodeID)+"/downloads", nil, query)
		if err != nil {
			return nil, err
		}
		record, err := buzzsproutRecord(payload, "episode downloads")
		if err != nil {
			return nil, err
		}
		episodes, err := buzzsproutObjects(record["episodes"], "Buzzsprout episode downloads episodes")
		if err != nil {
			return nil, err
		}
		if len(episodes) == 0 {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Buzzsprout episode downloads response is empty.")
		}
		episode, err := buzzsproutRecord(episodes[0], "episode download")
		if err != nil {
			return nil, err
		}
		pagination, err := buzzsproutRecord(record["pagination"], "pagination")
		if err != nil {
			return nil, err
		}
		normalizedEpisodeID, err := buzzsproutPositive(episode["id"], "Buzzsprout episode id")
		if err != nil {
			return nil, err
		}
		downloadItems, err := buzzsproutObjects(episode["downloads"], "Buzzsprout downloads")
		if err != nil {
			return nil, err
		}
		downloads := make([]any, 0, len(downloadItems))
		for _, item := range downloadItems {
			download, err := buzzsproutDownload(item)
			if err != nil {
				return nil, err
			}
			downloads = append(downloads, download)
		}
		page, err := buzzsproutPositive(pagination["page"], "Buzzsprout pagination page")
		if err != nil {
			return nil, err
		}
		perPage, err := buzzsproutPositive(pagination["per_page"], "Buzzsprout pagination per_page")
		if err != nil {
			return nil, err
		}
		hasMore, err := buzzsproutRequiredBool(pagination["has_more"], "Buzzsprout pagination has_more")
		if err != nil {
			return nil, err
		}
		var nextPage any
		if pagination["next_page"] != nil {
			nextPage, err = buzzsproutPositive(pagination["next_page"], "Buzzsprout pagination next_page")
			if err != nil {
				return nil, err
			}
		}

		return map[string]any{
			"episodeId": normalizedEpisodeID,
			"downloads": downloads,
			"page":      page,
			"perPage":   perPage,
			"hasMore":   hasMore,
			"nextPage":  nextPage,
		}, nil

	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func buzzsproutEpisodePath(podcastID, episodeID int) string {
	return "/" + strconv.Itoa(podcastID) + "/episodes/" + strconv.Itoa(episodeID)
}

func (e *buzzsproutExecutor) request(
	ctx context.Context,
	auth providers.APIKeyAuth,
	apiKey, method, path string,
	body map[string]any,
	query url.Values,
) (any, error) {
	baseURL := e.baseURL
	if strings.TrimSpace(baseURL) == "" {
		baseURL = buzzsproutBaseURL
	}
	target := strings.TrimRight(baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{}
	if auth.HeaderName != "" {
		headers[auth.HeaderName] = auth.HeaderValue
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	payload, parseErr := buzzsproutPayload(raw)
	if status >= 200 && status < 300 {
		if parseErr != nil {
			return nil, parseErr
		}

		return payload, nil
	}
	message := buzzsproutErrorMessage(payload)
	if message == "" {
		message = "Buzzsprout request failed with status " + strconv.Itoa(status)
	}

	return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(message, apiKey))
}

func buzzsproutPayload(raw []byte) (any, error) {
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return nil, nil
	}
	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return text, contract.Errorf(contract.ErrProviderRequest, "Buzzsprout returned invalid JSON.")
	}

	return payload, nil
}

func buzzsproutErrorMessage(payload any) string {
	switch value := payload.(type) {
	case string:
		return strings.TrimSpace(value)
	case map[string]any:
		if nested, ok := value["error"].(map[string]any); ok {
			if message, ok := nested["message"].(string); ok && message != "" {
				return message
			}
		}
		if message, ok := value["message"].(string); ok && message != "" {
			return message
		}
		if message, ok := value["error"].(string); ok && message != "" {
			return message
		}
	}

	return ""
}

func buzzsproutID(input map[string]any, name string) (int, error) {
	value, ok, err := providers.ProviderOptionalInt(input, name)
	if err != nil {
		return 0, err
	}
	if !ok || value <= 0 {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", name)
	}

	return value, nil
}

func buzzsproutPodcastBody(input map[string]any) map[string]any {
	return buzzsproutBody(input, []buzzsproutField{
		{"title", "title"},
		{"description", "description"},
		{"keywords", "keywords"},
		{"author", "author"},
		{"explicit", "explicit"},
		{"language", "language"},
		{"timezone", "timezone"},
		{"websiteAddress", "website_address"},
		{"contactEmail", "contact_email"},
		{"category", "category"},
		{"category2", "category2"},
		{"category3", "category3"},
		{"artworkUrl", "artwork_url"},
	})
}

func buzzsproutEpisodeBody(input map[string]any) map[string]any {
	return buzzsproutBody(input, []buzzsproutField{
		{"title", "title"},
		{"description", "description"},
		{"artist", "artist"},
		{"tags", "tags"},
		{"publishedAt", "published_at"},
		{"seasonNumber", "season_number"},
		{"episodeNumber", "episode_number"},
		{"episodeType", "episode_type"},
		{"explicit", "explicit"},
		{"private", "private"},
		{"customUrl", "custom_url"},
		{"artworkUrl", "artwork_url"},
	})
}

type buzzsproutField struct {
	input    string
	upstream string
}

func buzzsproutBody(input map[string]any, fields []buzzsproutField) map[string]any {
	body := map[string]any{}
	for _, field := range fields {
		if value, ok := input[field.input]; ok {
			body[field.upstream] = value
		}
	}

	return body
}

func buzzsproutPodcast(value any) (map[string]any, error) {
	record, err := buzzsproutRecord(value, "podcast")
	if err != nil {
		return nil, err
	}
	id, err := buzzsproutPositive(record["id"], "podcast id")
	if err != nil {
		return nil, err
	}
	title, err := buzzsproutRequiredString(record["title"], "podcast title")
	if err != nil {
		return nil, err
	}
	explicit, err := buzzsproutRequiredBool(record["explicit"], "podcast explicit")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"id":             id,
		"title":          title,
		"author":         buzzsproutRawString(record["author"]),
		"description":    buzzsproutRawString(record["description"]),
		"websiteAddress": buzzsproutRawString(record["website_address"]),
		"websiteUrl":     buzzsproutRawString(record["website_url"]),
		"contactEmail":   buzzsproutRawString(record["contact_email"]),
		"keywords":       buzzsproutRawString(record["keywords"]),
		"explicit":       explicit,
		"mainCategory":   buzzsproutRawString(record["main_category"]),
		"subCategory":    buzzsproutRawString(record["sub_category"]),
		"mainCategory2":  buzzsproutRawString(record["main_category2"]),
		"subCategory2":   buzzsproutRawString(record["sub_category2"]),
		"mainCategory3":  buzzsproutRawString(record["main_category3"]),
		"subCategory3":   buzzsproutRawString(record["sub_category3"]),
		"language":       buzzsproutRawString(record["language"]),
		"timezone":       buzzsproutRawString(record["timezone"]),
		"artworkUrl":     buzzsproutRawString(record["artwork_url"]),
		"backgroundUrl":  buzzsproutRawString(record["background_url"]),
		"rssUrl":         buzzsproutRawString(record["rss_url"]),
		"raw":            record,
	}, nil
}

func buzzsproutEpisode(value any) (map[string]any, error) {
	record, err := buzzsproutRecord(value, "episode")
	if err != nil {
		return nil, err
	}
	id, err := buzzsproutPositive(record["id"], "episode id")
	if err != nil {
		return nil, err
	}
	title, err := buzzsproutRequiredString(record["title"], "episode title")
	if err != nil {
		return nil, err
	}
	explicit, err := buzzsproutRequiredBool(record["explicit"], "episode explicit")
	if err != nil {
		return nil, err
	}
	private, err := buzzsproutRequiredBool(record["private"], "episode private")
	if err != nil {
		return nil, err
	}
	duration, err := buzzsproutOptionalIntegerAtLeast(record["duration"], "episode duration", -1)
	if err != nil {
		return nil, err
	}
	episodeNumber, err := buzzsproutOptionalIntegerAtLeast(record["episode_number"], "episode number", 0)
	if err != nil {
		return nil, err
	}
	seasonNumber, err := buzzsproutOptionalIntegerAtLeast(record["season_number"], "season number", 0)
	if err != nil {
		return nil, err
	}
	totalPlays, err := buzzsproutOptionalIntegerAtLeast(record["total_plays"], "episode total plays", 0)
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"id":            id,
		"title":         title,
		"audioUrl":      buzzsproutRawString(record["audio_url"]),
		"artworkUrl":    buzzsproutRawString(record["artwork_url"]),
		"description":   buzzsproutRawString(record["description"]),
		"artist":        buzzsproutRawString(record["artist"]),
		"tags":          buzzsproutRawString(record["tags"]),
		"publishedAt":   buzzsproutRawString(record["published_at"]),
		"duration":      duration,
		"guid":          buzzsproutRawString(record["guid"]),
		"customUrl":     buzzsproutRawString(record["custom_url"]),
		"episodeNumber": episodeNumber,
		"seasonNumber":  seasonNumber,
		"episodeType":   buzzsproutRawString(record["episode_type"]),
		"explicit":      explicit,
		"private":       private,
		"totalPlays":    totalPlays,
		"raw":           record,
	}, nil
}

func buzzsproutDownload(value any) (map[string]any, error) {
	record, err := buzzsproutRecord(value, "download")
	if err != nil {
		return nil, err
	}
	app, err := buzzsproutRequiredString(record["app"], "download app")
	if err != nil {
		return nil, err
	}
	device, err := buzzsproutRequiredString(record["device"], "download device")
	if err != nil {
		return nil, err
	}
	deviceType, err := buzzsproutRequiredString(record["device_type"], "download device_type")
	if err != nil {
		return nil, err
	}
	mediaType, err := buzzsproutRequiredString(record["media_type"], "download media_type")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"app":         app,
		"device":      device,
		"deviceType":  deviceType,
		"countryCode": buzzsproutRawString(record["country_code"]),
		"region":      buzzsproutRawString(record["region"]),
		"city":        buzzsproutRawString(record["city"]),
		"continent":   buzzsproutRawString(record["continent"]),
		"mediaType":   mediaType,
	}, nil
}

func buzzsproutObjects(value any, label string) ([]any, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s response was not an array.", label)
	}

	return items, nil
}

func buzzsproutRecord(value any, label string) (map[string]any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Buzzsprout %s was not an object.", label)
	}

	return record, nil
}

func buzzsproutRawString(value any) any {
	if text, ok := value.(string); ok {
		return text
	}

	return nil
}

func buzzsproutRequiredString(value any, label string) (string, error) {
	text, ok := value.(string)
	if !ok {
		return "", contract.Errorf(contract.ErrProviderRequest, "Buzzsprout %s must be a string.", label)
	}

	return text, nil
}

func buzzsproutRequiredBool(value any, label string) (bool, error) {
	boolean, ok := value.(bool)
	if !ok {
		return false, contract.Errorf(contract.ErrProviderRequest, "Buzzsprout %s must be a boolean.", label)
	}

	return boolean, nil
}

func buzzsproutNumber(value any) (float64, bool) {
	switch number := value.(type) {
	case float64:
		return number, true
	case int:
		return float64(number), true
	case int64:
		return float64(number), true
	case json.Number:
		parsed, err := number.Float64()

		return parsed, err == nil
	}

	return 0, false
}

func buzzsproutPositive(value any, label string) (float64, error) {
	number, ok := buzzsproutNumber(value)
	if !ok || number != float64(int64(number)) || number <= 0 {
		return 0, contract.Errorf(contract.ErrProviderRequest, "Buzzsprout %s must be a positive integer.", label)
	}

	return number, nil
}

func buzzsproutNonNegative(value any, label string) (float64, error) {
	number, ok := buzzsproutNumber(value)
	if !ok || number != float64(int64(number)) || number < 0 {
		return 0, contract.Errorf(contract.ErrProviderRequest, "Buzzsprout %s must be a non-negative integer.", label)
	}

	return number, nil
}

func buzzsproutOptionalIntegerAtLeast(value any, label string, minimum int) (any, error) {
	if value == nil {
		return nil, nil
	}
	number, ok := buzzsproutNumber(value)
	if !ok || number != float64(int64(number)) || number < float64(minimum) {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Buzzsprout %s must be an integer of at least %d.", label, minimum)
	}

	return number, nil
}

type buzzsproutProxy struct{}

func NewBuzzsproutProxy() *buzzsproutProxy {
	return &buzzsproutProxy{}
}

// Proxy forwards a caller request to the Buzzsprout API with the API token in
// the Authorization header.
func (p *buzzsproutProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "Buzzsprout")
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": buzzsproutBaseURL, "apiKey": apiKey})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Buzzsprout Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)
	forward := &providers.HTTPProxyExecutor{
		MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
		Authorize: func(apiKey string) (string, string) {
			return "Authorization", "Token token=" + apiKey
		},
		Headers: func(string) map[string]string {
			return map[string]string{"accept": "application/json"}
		},
	}

	return forward.Proxy(ctx, req)
}
