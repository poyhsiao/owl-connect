package social

import (
	"context"
	"encoding/xml"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

var (
	linuxDoTopicIDPattern    = regexp.MustCompile(`topic-(\d+)`)
	linuxDoTopicPathPattern  = regexp.MustCompile(`/t/[^/]+/(\d+)`)
	linuxDoPostHashPattern   = regexp.MustCompile(`#post[_-](\d+)`)
	linuxDoPostPathPattern   = regexp.MustCompile(`/t/[^/]+/\d+/(\d+)`)
	linuxDoPostGUIDPattern   = regexp.MustCompile(`post-(\d+)(?:-(\d+))?$`)
	linuxDoUsernamePattern   = regexp.MustCompile(`[?&]username=([^&]+)`)
	linuxDoHTMLTagPattern    = regexp.MustCompile(`(?s)<[^>]*>`)
	linuxDoWhitespacePattern = regexp.MustCompile(`\s+`)
)

// linuxDoExecutor implements the Linux DO Discourse RSS actions.
type linuxDoExecutor struct {
	client  *http.Client
	baseURL string
}

func NewLinuxDoExecutor() *linuxDoExecutor {
	return &linuxDoExecutor{client: http.DefaultClient, baseURL: "https://linux.do"}
}

func (e *linuxDoExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "linux_do.list_latest_topics":
		return e.topicFeed(ctx, req.Input, "/latest.rss", nil)
	case "linux_do.list_top_topics":
		query, err := linuxDoPeriodQuery(req.Input)
		if err != nil {
			return nil, err
		}

		return e.topicFeed(ctx, req.Input, "/top.rss", query)
	case "linux_do.list_hot_topics":
		return e.topicFeed(ctx, req.Input, "/hot.rss", nil)
	case "linux_do.list_category_topics":
		slug, err := linuxDoRequiredString(req.Input, "slug")
		if err != nil {
			return nil, err
		}
		id, err := linuxDoPositiveInt(req.Input, "id")
		if err != nil {
			return nil, err
		}

		return e.topicFeed(ctx, req.Input, "/c/"+url.PathEscape(slug)+"/"+strconv.Itoa(id)+".rss", nil)
	case "linux_do.list_tag_topics":
		tag, err := linuxDoRequiredString(req.Input, "tag")
		if err != nil {
			return nil, err
		}

		return e.topicFeed(ctx, req.Input, "/tag/"+url.PathEscape(tag)+".rss", nil)
	case "linux_do.list_user_topics":
		username, err := linuxDoRequiredString(req.Input, "username")
		if err != nil {
			return nil, err
		}

		return e.topicFeed(ctx, req.Input, "/u/"+url.PathEscape(username)+"/activity/topics.rss", nil)
	case "linux_do.list_category_tag_topics":
		categorySlug, err := linuxDoRequiredString(req.Input, "categorySlug")
		if err != nil {
			return nil, err
		}
		categoryID, err := linuxDoPositiveInt(req.Input, "categoryId")
		if err != nil {
			return nil, err
		}
		tag, err := linuxDoRequiredString(req.Input, "tag")
		if err != nil {
			return nil, err
		}

		return e.topicFeed(ctx, req.Input, "/tags/c/"+url.PathEscape(categorySlug)+"/"+strconv.Itoa(categoryID)+"/"+url.PathEscape(tag)+".rss", nil)
	case "linux_do.list_latest_posts":
		return e.postFeed(ctx, req.Input, "/posts.rss")
	case "linux_do.list_topic_posts":
		topicID, err := linuxDoPositiveInt(req.Input, "topicId")
		if err != nil {
			return nil, err
		}
		slug := strings.TrimSpace(providers.ProviderOptionalString(req.Input, "slug"))
		if slug == "" {
			slug = "topic"
		}

		return e.postFeed(ctx, req.Input, "/t/"+url.PathEscape(slug)+"/"+strconv.Itoa(topicID)+".rss")
	case "linux_do.list_user_posts":
		username, err := linuxDoRequiredString(req.Input, "username")
		if err != nil {
			return nil, err
		}

		return e.postFeed(ctx, req.Input, "/u/"+url.PathEscape(username)+"/activity.rss")
	case "linux_do.list_group_posts":
		name, err := linuxDoRequiredString(req.Input, "name")
		if err != nil {
			return nil, err
		}

		return e.postFeed(ctx, req.Input, "/g/"+url.PathEscape(name)+"/posts.rss")
	case "linux_do.list_group_mentions":
		name, err := linuxDoRequiredString(req.Input, "name")
		if err != nil {
			return nil, err
		}

		return e.postFeed(ctx, req.Input, "/g/"+url.PathEscape(name)+"/mentions.rss")
	case "linux_do.list_badge_grants":
		id, err := linuxDoPositiveInt(req.Input, "id")
		if err != nil {
			return nil, err
		}

		return e.badgeFeed(ctx, req.Input, "/badges/"+strconv.Itoa(id)+".rss")
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *linuxDoExecutor) topicFeed(ctx context.Context, input map[string]any, path string, query url.Values) (any, error) {
	limit, hasLimit, err := linuxDoLimit(input)
	if err != nil {
		return nil, err
	}
	channel, err := e.fetchFeed(ctx, path, query)
	if err != nil {
		return nil, err
	}

	items := linuxDoApplyLimit(channel.Items, limit, hasLimit)
	topics := make([]any, 0, len(items))
	for _, item := range items {
		topics = append(topics, linuxDoTopic(item))
	}

	return map[string]any{"feed": linuxDoFeedMeta(channel), "topics": topics, "count": len(topics)}, nil
}

func (e *linuxDoExecutor) postFeed(ctx context.Context, input map[string]any, path string) (any, error) {
	limit, hasLimit, err := linuxDoLimit(input)
	if err != nil {
		return nil, err
	}
	channel, err := e.fetchFeed(ctx, path, nil)
	if err != nil {
		return nil, err
	}

	items := linuxDoApplyLimit(channel.Items, limit, hasLimit)
	posts := make([]any, 0, len(items))
	for _, item := range items {
		posts = append(posts, linuxDoPost(item))
	}

	return map[string]any{"feed": linuxDoFeedMeta(channel), "posts": posts, "count": len(posts)}, nil
}

func (e *linuxDoExecutor) badgeFeed(ctx context.Context, input map[string]any, path string) (any, error) {
	limit, hasLimit, err := linuxDoLimit(input)
	if err != nil {
		return nil, err
	}
	channel, err := e.fetchFeed(ctx, path, nil)
	if err != nil {
		return nil, err
	}

	items := linuxDoApplyLimit(channel.Items, limit, hasLimit)
	grants := make([]any, 0, len(items))
	for _, item := range items {
		grants = append(grants, linuxDoBadgeGrant(item))
	}

	return map[string]any{"feed": linuxDoFeedMeta(channel), "grants": grants, "count": len(grants)}, nil
}

func (e *linuxDoExecutor) fetchFeed(ctx context.Context, path string, query url.Values) (linuxDoRSSChannel, error) {
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"accept": "application/rss+xml, application/xml;q=0.9"},
	})
	if err != nil {
		return linuxDoRSSChannel{}, err
	}
	body := string(raw)

	if linuxDoIsChallenge(body) {
		challengeStatus := status
		if challengeStatus < 400 {
			challengeStatus = http.StatusBadGateway
		}

		return linuxDoRSSChannel{}, linuxDoStatusError(challengeStatus,
			"linux_do RSS request was blocked by a Cloudflare anti-bot challenge (status="+strconv.Itoa(status)+"; body="+linuxDoSnippet(body)+")")
	}
	if status < 200 || status >= 300 {
		return linuxDoRSSChannel{}, linuxDoHTTPError(status, body)
	}
	if !linuxDoLooksLikeRSS(body) {
		return linuxDoRSSChannel{}, contract.Errorf(contract.ErrProviderRequest,
			"linux_do RSS endpoint returned a non-RSS response (status=%d; body=%s)", status, linuxDoSnippet(body))
	}

	var feed linuxDoRSS
	if err := xml.Unmarshal(raw, &feed); err != nil {
		return linuxDoRSSChannel{}, contract.Errorf(contract.ErrProviderRequest, "linux_do RSS parse failed (body=%s)", linuxDoSnippet(body))
	}

	return feed.Channel, nil
}

func linuxDoHTTPError(status int, body string) error {
	if status == http.StatusNotFound {
		return linuxDoStatusError(status,
			"linux_do RSS endpoint returned 404 - the category, tag, topic, user, or group may be private or not "+
				"accessible anonymously, which does not necessarily mean it does not exist")
	}

	return linuxDoStatusError(status,
		"linux_do RSS request failed with "+strconv.Itoa(status)+" (body="+linuxDoSnippet(body)+")")
}

// linuxDoStatusError maps upstream statuses onto /v1 codes.
func linuxDoStatusError(status int, message string) error {
	return providers.ProviderStatusError(status, message)
}

func linuxDoIsChallenge(body string) bool {
	return strings.Contains(strings.ToLower(body), "just a moment")
}

func linuxDoLooksLikeRSS(body string) bool {
	head := strings.ToLower(strings.TrimSpace(body))
	if runes := []rune(head); len(runes) > 200 {
		head = string(runes[:200])
	}

	return strings.HasPrefix(head, "<?xml") || strings.Contains(head, "<rss")
}

func linuxDoSnippet(body string) string {
	snippet := strings.TrimSpace(linuxDoWhitespacePattern.ReplaceAllString(body, " "))
	if runes := []rune(snippet); len(runes) > 200 {
		snippet = string(runes[:200])
	}

	return snippet
}

type linuxDoRSS struct {
	Channel linuxDoRSSChannel `xml:"channel"`
}

type linuxDoRSSChannel struct {
	Title       string           `xml:"title"`
	Link        string           `xml:"link"`
	Description string           `xml:"description"`
	Items       []linuxDoRSSItem `xml:"item"`
}

type linuxDoRSSItem struct {
	Title          string   `xml:"title"`
	Link           string   `xml:"link"`
	GUID           string   `xml:"guid"`
	Creator        string   `xml:"creator"`
	Categories     []string `xml:"category"`
	Description    string   `xml:"description"`
	ContentEncoded string   `xml:"encoded"`
	PubDate        string   `xml:"pubDate"`
	TopicPinned    string   `xml:"topicPinned"`
	TopicClosed    string   `xml:"topicClosed"`
	TopicArchived  string   `xml:"topicArchived"`
	GrantedAt      string   `xml:"grantedAt"`
	GrantedBy      string   `xml:"grantedBy"`
}

func linuxDoFeedMeta(channel linuxDoRSSChannel) map[string]any {
	return map[string]any{
		"title":       linuxDoNonEmpty(channel.Title),
		"link":        linuxDoNonEmpty(channel.Link),
		"description": linuxDoNonEmpty(channel.Description),
	}
}

func linuxDoTopic(item linuxDoRSSItem) map[string]any {
	content := linuxDoContent(item)

	return map[string]any{
		"id":              linuxDoExtractTopicID(item.Link, item.GUID),
		"title":           linuxDoNonEmpty(item.Title),
		"url":             linuxDoNonEmpty(item.Link),
		"author":          linuxDoNonEmpty(item.Creator),
		"category":        linuxDoFirstCategory(item.Categories),
		"excerpt":         linuxDoContentSnippet(content),
		"descriptionHtml": linuxDoNonEmpty(content),
		"pubDate":         linuxDoISODate(item.PubDate),
		"pinned":          linuxDoYesNo(item.TopicPinned),
		"closed":          linuxDoYesNo(item.TopicClosed),
		"archived":        linuxDoYesNo(item.TopicArchived),
		"raw":             linuxDoRawItem(item),
	}
}

func linuxDoPost(item linuxDoRSSItem) map[string]any {
	postID, topicID, postNumber := linuxDoExtractPostRef(item.Link, item.GUID)
	content := linuxDoContent(item)

	return map[string]any{
		"id":          postID,
		"topicId":     topicID,
		"postNumber":  postNumber,
		"title":       linuxDoNonEmpty(item.Title),
		"url":         linuxDoNonEmpty(item.Link),
		"author":      linuxDoNonEmpty(item.Creator),
		"excerpt":     linuxDoContentSnippet(content),
		"contentHtml": linuxDoNonEmpty(content),
		"pubDate":     linuxDoISODate(item.PubDate),
		"raw":         linuxDoRawItem(item),
	}
}

func linuxDoBadgeGrant(item linuxDoRSSItem) map[string]any {
	return map[string]any{
		"grantee":   linuxDoNonEmpty(item.Title),
		"username":  linuxDoUsernameFromGUID(item.GUID),
		"grantedAt": linuxDoNonEmpty(item.GrantedAt),
		"grantedBy": linuxDoNonEmpty(item.GrantedBy),
		"url":       linuxDoNonEmpty(item.GUID),
		"raw":       linuxDoRawItem(item),
	}
}

func linuxDoContent(item linuxDoRSSItem) string {
	if strings.TrimSpace(item.ContentEncoded) != "" {
		return item.ContentEncoded
	}

	return item.Description
}

func linuxDoContentSnippet(content string) any {
	if content == "" {
		return nil
	}
	text := linuxDoHTMLTagPattern.ReplaceAllString(content, "")
	text = strings.Join(strings.Fields(html.UnescapeString(text)), " ")
	if text == "" {
		return nil
	}

	return text
}

func linuxDoNonEmpty(value string) any {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return nil
	}

	return trimmed
}

func linuxDoFirstCategory(categories []string) any {
	if len(categories) == 0 {
		return nil
	}

	return linuxDoNonEmpty(categories[0])
}

func linuxDoExtractTopicID(link, guid string) any {
	if match := linuxDoTopicIDPattern.FindStringSubmatch(guid); match != nil {
		return linuxDoInt(match[1])
	}
	if match := linuxDoTopicPathPattern.FindStringSubmatch(link); match != nil {
		return linuxDoInt(match[1])
	}

	return nil
}

func linuxDoExtractPostRef(link, guid string) (any, any, any) {
	var topicID any
	if match := linuxDoTopicPathPattern.FindStringSubmatch(link); match != nil {
		topicID = linuxDoInt(match[1])
	}

	hashMatch := linuxDoPostHashPattern.FindStringSubmatch(link)
	pathMatch := linuxDoPostPathPattern.FindStringSubmatch(link)
	guidMatch := linuxDoPostGUIDPattern.FindStringSubmatch(guid)

	var postNumber any
	switch {
	case hashMatch != nil:
		postNumber = linuxDoInt(hashMatch[1])
	case pathMatch != nil:
		postNumber = linuxDoInt(pathMatch[1])
	case len(guidMatch) > 2 && guidMatch[2] != "":
		postNumber = linuxDoInt(guidMatch[2])
	}

	var postID any
	if len(guidMatch) > 1 && (len(guidMatch) < 3 || guidMatch[2] == "") {
		postID = linuxDoInt(guidMatch[1])
	}

	return postID, topicID, postNumber
}

func linuxDoUsernameFromGUID(guid string) any {
	match := linuxDoUsernamePattern.FindStringSubmatch(guid)
	if match == nil || match[1] == "" {
		return nil
	}
	decoded, err := url.PathUnescape(match[1])
	if err != nil {
		return match[1]
	}

	return decoded
}

func linuxDoYesNo(value string) any {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "yes", "true":
		return true
	case "no", "false":
		return false
	}

	return nil
}

func linuxDoISODate(value string) any {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return nil
	}
	for _, layout := range []string{
		time.RFC1123Z,
		time.RFC1123,
		time.RFC822Z,
		time.RFC822,
		time.RFC3339,
		"Mon, 2 Jan 2006 15:04:05 -0700",
		"Mon, 2 Jan 2006 15:04:05 MST",
	} {
		if parsed, err := time.Parse(layout, trimmed); err == nil {
			return parsed.UTC().Format(time.RFC3339)
		}
	}

	return nil
}

func linuxDoRawItem(item linuxDoRSSItem) map[string]any {
	raw := map[string]any{}
	add := func(key string, value any) {
		switch typed := value.(type) {
		case nil:
			return
		case string:
			if typed == "" {
				return
			}
		}
		raw[key] = value
	}

	add("title", item.Title)
	add("link", item.Link)
	add("guid", item.GUID)
	add("creator", item.Creator)
	if len(item.Categories) > 0 {
		raw["categories"] = item.Categories
	}
	add("content", linuxDoContent(item))
	add("contentSnippet", linuxDoContentSnippet(linuxDoContent(item)))
	add("isoDate", linuxDoISODate(item.PubDate))
	add("topicPinned", item.TopicPinned)
	add("topicClosed", item.TopicClosed)
	add("topicArchived", item.TopicArchived)
	add("grantedAt", item.GrantedAt)
	add("grantedBy", item.GrantedBy)

	return raw
}

func linuxDoInt(value string) any {
	number, err := strconv.Atoi(value)
	if err != nil {
		return nil
	}

	return number
}

func linuxDoPeriodQuery(input map[string]any) (url.Values, error) {
	period := strings.TrimSpace(providers.ProviderOptionalString(input, "period"))
	switch period {
	case "", "daily", "weekly", "monthly", "quarterly", "yearly", "all":
	default:
		return nil, contract.Errorf(contract.ErrInvalidInput, "period must be one of daily, weekly, monthly, quarterly, yearly, all.")
	}

	query := url.Values{}
	if period != "" {
		query.Set("period", period)
	}

	return query, nil
}

func linuxDoLimit(input map[string]any) (int, bool, error) {
	value, ok, err := providers.ProviderOptionalInt(input, "limit")
	if err != nil {
		return 0, false, err
	}
	if !ok {
		return 0, false, nil
	}
	if value < 1 || value > 100 {
		return 0, false, contract.Errorf(contract.ErrInvalidInput, "limit must be between 1 and 100.")
	}

	return value, true, nil
}

func linuxDoApplyLimit[T any](items []T, limit int, hasLimit bool) []T {
	if !hasLimit || limit >= len(items) {
		return items
	}

	return items[:limit]
}

func linuxDoRequiredString(input map[string]any, name string) (string, error) {
	value, err := providers.ProviderInputString(input, name)
	if err != nil {
		return "", err
	}

	return strings.TrimSpace(value), nil
}

func linuxDoPositiveInt(input map[string]any, name string) (int, error) {
	value, ok, err := providers.ProviderOptionalInt(input, name)
	if err != nil {
		return 0, err
	}
	if !ok || value <= 0 {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", name)
	}

	return value, nil
}
