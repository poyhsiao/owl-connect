package social

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const (
	hackernewsFirebaseBaseURL = "https://hacker-news.firebaseio.com/v0"
	hackernewsAlgoliaBaseURL  = "https://hn.algolia.com/api/v1"
	hackernewsMaxTextLength   = 500
)

// hackernewsExecutor implements the Hacker News Firebase and Algolia APIs.
type hackernewsExecutor struct {
	client      *http.Client
	firebaseURL string
	algoliaURL  string
}

func NewHackerNewsExecutor() *hackernewsExecutor {
	return &hackernewsExecutor{
		client:      http.DefaultClient,
		firebaseURL: hackernewsFirebaseBaseURL,
		algoliaURL:  hackernewsAlgoliaBaseURL,
	}
}

func (e *hackernewsExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "hackernews.get_ask_stories":
		return e.storyList(ctx, "askstories", req.Input, false)
	case "hackernews.get_best_stories":
		return e.storyList(ctx, "beststories", req.Input, true)
	case "hackernews.get_item":
		return e.getItem(ctx, req.Input)
	case "hackernews.get_item_with_id":
		return e.getItemWithID(ctx, req.Input)
	case "hackernews.get_job_stories":
		return e.storyList(ctx, "jobstories", req.Input, false)
	case "hackernews.get_latest_posts":
		return e.latestPosts(ctx, req.Input)
	case "hackernews.get_max_item_id":
		return e.getMaxItemID(ctx, req.Input)
	case "hackernews.get_new_stories":
		return e.storyList(ctx, "newstories", req.Input, true)
	case "hackernews.get_show_stories":
		return e.storyList(ctx, "showstories", req.Input, false)
	case "hackernews.get_top_stories":
		return e.storyList(ctx, "topstories", req.Input, true)
	case "hackernews.get_updates":
		return e.getUpdates(ctx, req.Input)
	case "hackernews.get_user":
		return e.getUser(ctx, req.Input)
	case "hackernews.get_user_by_username":
		return e.getUserByUsername(ctx, req.Input)
	case "hackernews.search_posts":
		return e.searchPosts(ctx, req.Input)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *hackernewsExecutor) storyList(ctx context.Context, feed string, input map[string]any, includeCount bool) (any, error) {
	value, err := e.firebase(ctx, feed+".json", hackernewsPrettyQuery(input))
	if err != nil {
		return nil, err
	}
	list, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Hacker News %s response must be an array of item IDs.", feed)
	}
	if !includeCount {
		return map[string]any{"story_ids": list}, nil
	}

	return map[string]any{"story_ids": list, "count": len(list)}, nil
}

func (e *hackernewsExecutor) getItem(ctx context.Context, input map[string]any) (any, error) {
	id, err := hackernewsPositiveInt(input["id"], "id")
	if err != nil {
		return nil, err
	}

	return e.firebase(ctx, "item/"+strconv.FormatInt(id, 10)+".json", hackernewsPrettyQuery(input))
}

func (e *hackernewsExecutor) getMaxItemID(ctx context.Context, input map[string]any) (any, error) {
	value, err := e.firebase(ctx, "maxitem.json", hackernewsPrettyQuery(input))
	if err != nil {
		return nil, err
	}
	if _, ok := value.(float64); !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Hacker News maxitem response must be a number.")
	}

	return map[string]any{"max_item_id": value}, nil
}

func (e *hackernewsExecutor) getUpdates(ctx context.Context, input map[string]any) (any, error) {
	value, err := e.firebase(ctx, "updates.json", hackernewsPrettyQuery(input))
	if err != nil {
		return nil, err
	}
	payload, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Hacker News updates response must be an object.")
	}

	return payload, nil
}

func (e *hackernewsExecutor) getUser(ctx context.Context, input map[string]any) (any, error) {
	username, err := providers.ProviderInputString(input, "username")
	if err != nil {
		return nil, err
	}
	value, err := e.firebase(ctx, "user/"+url.PathEscape(username)+".json", hackernewsPrettyQuery(input))
	if err != nil {
		return nil, err
	}
	if value == nil {
		return nil, nil
	}
	user, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Hacker News user response must be an object.")
	}
	out := map[string]any{}
	if id, ok := user["id"].(string); ok {
		out["username"] = id
	}
	if karma, exists := user["karma"]; exists {
		out["karma"] = karma
	}
	if about, ok := user["about"].(string); ok {
		out["about"] = about
	}

	return out, nil
}

func (e *hackernewsExecutor) getUserByUsername(ctx context.Context, input map[string]any) (any, error) {
	username, err := providers.ProviderInputString(input, "username")
	if err != nil {
		return nil, err
	}

	return e.firebase(ctx, "user/"+url.PathEscape(username)+".json", hackernewsPrettyQuery(input))
}

func (e *hackernewsExecutor) latestPosts(ctx context.Context, input map[string]any) (any, error) {
	query, err := hackernewsSearchQuery(input, false)
	if err != nil {
		return nil, err
	}

	return e.algolia(ctx, "search_by_date", query)
}

func (e *hackernewsExecutor) searchPosts(ctx context.Context, input map[string]any) (any, error) {
	query, err := hackernewsSearchQuery(input, true)
	if err != nil {
		return nil, err
	}

	return e.algolia(ctx, "search", query)
}

func (e *hackernewsExecutor) getItemWithID(ctx context.Context, input map[string]any) (any, error) {
	id, err := hackernewsItemID(input["item_id"])
	if err != nil {
		return nil, err
	}
	maxDepth := 2
	if value, ok, err := providers.ProviderOptionalInt(input, "max_depth"); err != nil {
		return nil, err
	} else if ok {
		if value < 0 || value > 10 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "max_depth must be between 0 and 10.")
		}
		maxDepth = value
	}
	maxChildren := 10
	if value, ok, err := providers.ProviderOptionalInt(input, "max_children"); err != nil {
		return nil, err
	} else if ok {
		if value < 0 || value > 100 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "max_children must be between 0 and 100.")
		}
		maxChildren = value
	}
	truncate := true
	if value, exists := input["truncate_text"]; exists {
		flag, ok := value.(bool)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "truncate_text must be a boolean.")
		}
		truncate = flag
	}

	root, err := e.fetchItem(ctx, id)
	if err != nil {
		return nil, err
	}
	if root == nil {
		return map[string]any{"found": false, "error_message": fmt.Sprintf("item not found: %d", id)}, nil
	}
	storyID, hasStoryID, err := e.resolveStoryID(ctx, root)
	if err != nil {
		return nil, err
	}
	item, err := e.buildTreeItem(ctx, root, hackernewsTreeOptions{
		storyID:     storyID,
		hasStoryID:  hasStoryID,
		maxDepth:    maxDepth,
		maxChildren: maxChildren,
		truncate:    truncate,
		budget:      &hackernewsBudget{remaining: hackernewsMaxTreeNodes},
	})
	if err != nil {
		return nil, err
	}

	return map[string]any{"found": true, "item": item}, nil
}

// hackernewsMaxTreeNodes caps the total items fetched for one comment tree.
// max_depth and max_children multiply, so without a shared budget a legal
// 10 x 100 request could fan out into an unbounded number of upstream calls.
const hackernewsMaxTreeNodes = 500

type hackernewsTreeOptions struct {
	storyID     int64
	hasStoryID  bool
	maxDepth    int
	maxChildren int
	truncate    bool
	budget      *hackernewsBudget
}

// hackernewsBudget is the shared item allowance for one tree expansion.
type hackernewsBudget struct {
	remaining int
}

// take reports whether one more upstream item may be fetched.
func (b *hackernewsBudget) take() bool {
	if b == nil {
		return true
	}
	if b.remaining <= 0 {
		return false
	}
	b.remaining--

	return true
}

// buildTreeItem copies one Firebase item into the tree shape and expands its
// kids recursively, stopping at maxDepth and keeping at most maxChildren for
// each item.
func (e *hackernewsExecutor) buildTreeItem(ctx context.Context, item map[string]any, options hackernewsTreeOptions) (map[string]any, error) {
	id, ok := hackernewsJSONInt(item["id"])
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Hacker News item is missing a numeric id.")
	}
	itemType, _ := item["type"].(string)

	childIDs := make([]int64, 0)
	if kids, ok := item["kids"].([]any); ok {
		for _, kid := range kids {
			if childID, ok := hackernewsJSONInt(kid); ok {
				childIDs = append(childIDs, childID)
			}
		}
	}

	storyID, hasStoryID := options.storyID, options.hasStoryID
	if !hasStoryID && (itemType == "story" || itemType == "poll") {
		storyID, hasStoryID = id, true
	}

	base := map[string]any{"id": id, "type": itemType}
	if value, ok := item["url"].(string); ok {
		base["url"] = value
	}
	if text, ok := item["text"].(string); ok && text != "" {
		base["text"] = hackernewsTruncateText(text, options.truncate)
	}
	if value, ok := item["title"].(string); ok {
		base["title"] = value
	}
	if value, ok := item["by"].(string); ok {
		base["author"] = value
	}
	if value, exists := item["score"]; exists {
		base["points"] = value
	}
	if value, exists := item["parts"]; exists {
		base["options"] = value
	}
	if hasStoryID {
		base["story_id"] = storyID
	}
	if value, exists := item["parent"]; exists {
		base["parent_id"] = value
	}
	if seconds, ok := hackernewsJSONInt(item["time"]); ok {
		base["created_at"] = time.Unix(seconds, 0).UTC().Format("2006-01-02T15:04:05.000Z")
		base["created_at_i"] = seconds
	}

	if len(childIDs) == 0 {
		return base, nil
	}
	if options.maxDepth <= 0 {
		base["children"] = []any{}
		base["children_shown"] = 0
		base["max_depth_reached"] = true
		base["children_truncated"] = false
		base["total_children_count"] = len(childIDs)

		return base, nil
	}

	shown := len(childIDs)
	if shown > options.maxChildren {
		shown = options.maxChildren
	}
	children := make([]any, 0, shown)
	budgetExhausted := false
	for _, childID := range childIDs[:shown] {
		if !options.budget.take() {
			budgetExhausted = true
			break
		}
		child, err := e.fetchItem(ctx, childID)
		if err != nil {
			return nil, err
		}
		if child == nil {
			continue
		}
		built, err := e.buildTreeItem(ctx, child, hackernewsTreeOptions{
			storyID:     storyID,
			hasStoryID:  hasStoryID,
			maxDepth:    options.maxDepth - 1,
			maxChildren: options.maxChildren,
			truncate:    options.truncate,
			budget:      options.budget,
		})
		if err != nil {
			return nil, err
		}
		children = append(children, built)
	}
	base["children"] = children
	base["children_shown"] = len(children)
	base["max_depth_reached"] = false
	base["children_truncated"] = len(childIDs) > shown || budgetExhausted
	base["total_children_count"] = len(childIDs)

	return base, nil
}

// resolveStoryID finds the story a comment belongs to by walking its parents,
// bounded like the upstream implementation.
func (e *hackernewsExecutor) resolveStoryID(ctx context.Context, item map[string]any) (int64, bool, error) {
	itemType, _ := item["type"].(string)
	id, _ := hackernewsJSONInt(item["id"])
	if itemType == "story" || itemType == "poll" {
		return id, true, nil
	}
	if itemType != "comment" {
		return 0, false, nil
	}
	parentID, ok := hackernewsJSONInt(item["parent"])
	if !ok {
		return 0, false, nil
	}
	for range 32 {
		parent, err := e.fetchItem(ctx, parentID)
		if err != nil {
			return 0, false, err
		}
		if parent == nil {
			return 0, false, nil
		}
		parentType, _ := parent["type"].(string)
		parentID, _ = hackernewsJSONInt(parent["id"])
		if parentType == "story" || parentType == "poll" {
			return parentID, true, nil
		}
		if parentType != "comment" {
			return 0, false, nil
		}
		nextID, ok := hackernewsJSONInt(parent["parent"])
		if !ok {
			return 0, false, nil
		}
		parentID = nextID
	}

	return 0, false, nil
}

func (e *hackernewsExecutor) fetchItem(ctx context.Context, id int64) (map[string]any, error) {
	value, err := e.firebase(ctx, "item/"+strconv.FormatInt(id, 10)+".json", nil)
	if err != nil {
		return nil, err
	}
	if value == nil {
		return nil, nil
	}
	item, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Hacker News item %d is not a JSON object.", id)
	}

	return item, nil
}

func (e *hackernewsExecutor) firebase(ctx context.Context, path string, query url.Values) (any, error) {
	target := e.firebaseURL + "/" + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{Method: http.MethodGet, URL: target})
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, hackernewsStatusError(raw, status)
	}

	return providers.ProviderJSONValue(raw)
}

func (e *hackernewsExecutor) algolia(ctx context.Context, path string, query url.Values) (any, error) {
	target := e.algoliaURL + "/" + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{Method: http.MethodGet, URL: target})
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, hackernewsStatusError(raw, status)
	}

	return providers.ProviderJSONObject(raw, "Hacker News search response")
}

func hackernewsStatusError(raw []byte, status int) error {
	message := strings.TrimSpace(string(raw))
	if value, err := providers.ProviderJSONValue(raw); err == nil {
		if payload, ok := value.(map[string]any); ok {
			for _, field := range []string{"error", "message"} {
				if text, _ := payload[field].(string); text != "" {
					message = text
					break
				}
			}
		}
	}
	if len(message) > 200 {
		message = message[:200]
	}
	if message == "" {
		message = fmt.Sprintf("Hacker News request failed with HTTP %d", status)
	}
	return providers.ProviderStatusError(status, message)
}

func hackernewsPrettyQuery(input map[string]any) url.Values {
	query := url.Values{}
	if input["print"] == "pretty" {
		query.Set("print", "pretty")
	}

	return query
}

func hackernewsSearchQuery(input map[string]any, requireQuery bool) (url.Values, error) {
	query := url.Values{}
	if requireQuery {
		text, err := providers.ProviderInputString(input, "query")
		if err != nil {
			return nil, err
		}
		query.Set("query", text)
	}
	page := 0
	if value, ok, err := providers.ProviderOptionalInt(input, "page"); err != nil {
		return nil, err
	} else if ok {
		if value < 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "page must not be negative.")
		}
		page = value
	}
	query.Set("page", strconv.Itoa(page))
	hitsPerPage := 5
	if value, ok, err := providers.ProviderOptionalInt(input, "size"); err != nil {
		return nil, err
	} else if ok {
		if value < 0 || value > 20 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "size must be between 0 and 20.")
		}
		hitsPerPage = value
		if hitsPerPage <= 0 {
			hitsPerPage = 20
		}
	}
	query.Set("hitsPerPage", strconv.Itoa(hitsPerPage))
	if tags := hackernewsTags(input); tags != "" {
		query.Set("tags", tags)
	}

	return query, nil
}

func hackernewsTags(input map[string]any) string {
	values, ok := input["tags"].([]any)
	if !ok {
		return ""
	}
	tags := make([]string, 0, len(values))
	for _, value := range values {
		if tag, ok := value.(string); ok && tag != "" {
			tags = append(tags, tag)
		}
	}

	return strings.Join(tags, ",")
}

func hackernewsTruncateText(value string, truncate bool) string {
	if !truncate || len(value) <= hackernewsMaxTextLength {
		return value
	}

	return value[:hackernewsMaxTextLength]
}

func hackernewsPositiveInt(value any, name string) (int64, error) {
	if number, ok := hackernewsJSONInt(value); ok && number > 0 {
		return number, nil
	}

	return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", name)
}

// hackernewsItemID accepts the positiveId schema: a positive integer or a
// numeric string.
func hackernewsItemID(value any) (int64, error) {
	if text, ok := value.(string); ok {
		if text == "" || strings.Trim(text, "0123456789") != "" {
			return 0, contract.Errorf(contract.ErrInvalidInput, "item_id must be a positive integer or a numeric string.")
		}
		number, err := strconv.ParseInt(text, 10, 64)
		if err != nil || number <= 0 {
			return 0, contract.Errorf(contract.ErrInvalidInput, "item_id must be a positive integer or a numeric string.")
		}

		return number, nil
	}

	return hackernewsPositiveInt(value, "item_id")
}

func hackernewsJSONInt(value any) (int64, bool) {
	switch number := value.(type) {
	case int:
		return int64(number), true
	case int64:
		return number, true
	case float64:
		if number == math.Trunc(number) && number >= math.MinInt64 && number <= math.MaxInt64 {
			return int64(number), true
		}
	}

	return 0, false
}
