package social

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"

	"app/services/contract"
	"app/services/providers"
)

const blueskyAPIBaseURL = "https://bsky.social"

const blueskyCreateSessionPath = "/xrpc/com.atproto.server.createSession"

const (
	blueskyPostTextMaxBytes     = 3000
	blueskyPostTextMaxGraphemes = 300
)

// blueskyExecutor implements the profile, search, timeline and text post
// actions against the AT Protocol API.
type blueskyExecutor struct {
	client  *http.Client
	baseURL string
}

func NewBlueskyExecutor() *blueskyExecutor {
	return &blueskyExecutor{client: http.DefaultClient, baseURL: blueskyAPIBaseURL}
}

type blueskySession struct {
	AccessJWT  string
	RefreshJWT string
	Handle     string
	DID        string
}

func (e *blueskyExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "bluesky.get_profile", "bluesky.search_posts", "bluesky.get_timeline", "bluesky.create_text_post":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Bluesky", providers.APIKeyJSONBody("password"))
	if err != nil {
		return nil, err
	}
	handle, err := blueskyCredentialHandle(req.Credentials)
	if err != nil {
		return nil, err
	}
	session, err := e.createSession(ctx, handle, auth.BodyValue, secret)
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "bluesky.get_profile":
		return e.getProfile(ctx, req.Input, session, secret)
	case "bluesky.search_posts":
		return e.searchPosts(ctx, req.Input, session, secret)
	case "bluesky.get_timeline":
		return e.getTimeline(ctx, req.Input, session, secret)
	default:
		return e.createTextPost(ctx, req.Input, session, secret)
	}
}

func blueskyCredentialHandle(credentials string) (string, error) {
	var credential struct {
		Handle string `json:"handle"`
	}
	_ = json.Unmarshal([]byte(credentials), &credential)
	handle := strings.TrimSpace(credential.Handle)
	if handle == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Bluesky Connection credential needs handle.")
	}

	return handle, nil
}

func (e *blueskyExecutor) createSession(ctx context.Context, identifier, appPassword, secret string) (*blueskySession, error) {
	payload, err := e.request(ctx, http.MethodPost, blueskyCreateSessionPath, nil, map[string]any{
		"identifier": identifier,
		"password":   appPassword,
	}, "", secret)
	if err != nil {
		return nil, err
	}
	record, err := blueskyRecord(payload, "Bluesky session response")
	if err != nil {
		return nil, err
	}
	accessJWT, err := blueskyResponseString(record["accessJwt"], "accessJwt")
	if err != nil {
		return nil, err
	}
	refreshJWT, err := blueskyResponseString(record["refreshJwt"], "refreshJwt")
	if err != nil {
		return nil, err
	}
	handle, err := blueskyResponseString(record["handle"], "handle")
	if err != nil {
		return nil, err
	}
	did, err := blueskyResponseString(record["did"], "did")
	if err != nil {
		return nil, err
	}

	return &blueskySession{AccessJWT: accessJWT, RefreshJWT: refreshJWT, Handle: handle, DID: did}, nil
}

func (e *blueskyExecutor) getProfile(ctx context.Context, input map[string]any, session *blueskySession, secret string) (any, error) {
	actor, err := providers.ProviderInputString(input, "actor")
	if err != nil {
		return nil, err
	}
	query := url.Values{"actor": {actor}}
	payload, err := e.request(ctx, http.MethodGet, "/xrpc/app.bsky.actor.getProfile", query, nil, session.AccessJWT, secret)
	if err != nil {
		return nil, err
	}
	profile, err := blueskyRecord(payload, "Bluesky profile response")
	if err != nil {
		return nil, err
	}

	return map[string]any{"profile": profile}, nil
}

func (e *blueskyExecutor) searchPosts(ctx context.Context, input map[string]any, session *blueskySession, secret string) (any, error) {
	query, err := blueskySearchPostsQuery(input)
	if err != nil {
		return nil, err
	}
	payload, err := e.request(ctx, http.MethodGet, "/xrpc/app.bsky.feed.searchPosts", query, nil, session.AccessJWT, secret)
	if err != nil {
		return nil, err
	}
	record, err := blueskyRecord(payload, "Bluesky search response")
	if err != nil {
		return nil, err
	}
	items, err := blueskyArray(record["posts"], "posts")
	if err != nil {
		return nil, err
	}
	posts := make([]any, 0, len(items))
	for _, item := range items {
		post, err := blueskyRecord(item, "Bluesky post")
		if err != nil {
			return nil, err
		}
		posts = append(posts, post)
	}

	return map[string]any{
		"posts":     posts,
		"cursor":    blueskyOptionalString(record["cursor"]),
		"hitsTotal": blueskyOptionalInteger(record["hitsTotal"]),
	}, nil
}

func blueskySearchPostsQuery(input map[string]any) (url.Values, error) {
	q, err := providers.ProviderInputString(input, "q")
	if err != nil {
		return nil, err
	}
	query := url.Values{"q": {q}}
	for _, name := range []string{"sort", "since", "until", "mentions", "author", "lang", "domain", "url", "cursor"} {
		if value := providers.ProviderOptionalString(input, name); value != "" {
			query.Set(name, value)
		}
	}
	if limit, ok, err := providers.ProviderOptionalInt(input, "limit"); err != nil {
		return nil, err
	} else if ok {
		if limit < 1 || limit > 100 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "limit must be between 1 and 100.")
		}
		query.Set("limit", strconv.Itoa(limit))
	}
	if tags, ok := input["tag"].([]any); ok {
		for _, tag := range tags {
			query.Add("tag", fmt.Sprint(tag))
		}
	} else if tags, ok := input["tag"].([]string); ok {
		for _, tag := range tags {
			query.Add("tag", tag)
		}
	}

	return query, nil
}

func (e *blueskyExecutor) getTimeline(ctx context.Context, input map[string]any, session *blueskySession, secret string) (any, error) {
	query := url.Values{}
	if algorithm := providers.ProviderOptionalString(input, "algorithm"); algorithm != "" {
		query.Set("algorithm", algorithm)
	}
	if limit, ok, err := providers.ProviderOptionalInt(input, "limit"); err != nil {
		return nil, err
	} else if ok {
		if limit < 1 || limit > 100 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "limit must be between 1 and 100.")
		}
		query.Set("limit", strconv.Itoa(limit))
	}
	if cursor := providers.ProviderOptionalString(input, "cursor"); cursor != "" {
		query.Set("cursor", cursor)
	}
	payload, err := e.request(ctx, http.MethodGet, "/xrpc/app.bsky.feed.getTimeline", query, nil, session.AccessJWT, secret)
	if err != nil {
		return nil, err
	}
	record, err := blueskyRecord(payload, "Bluesky timeline response")
	if err != nil {
		return nil, err
	}
	items, err := blueskyArray(record["feed"], "feed")
	if err != nil {
		return nil, err
	}
	feed := make([]any, 0, len(items))
	for _, item := range items {
		entry, err := blueskyRecord(item, "Bluesky timeline item")
		if err != nil {
			return nil, err
		}
		feed = append(feed, entry)
	}

	return map[string]any{"feed": feed, "cursor": blueskyOptionalString(record["cursor"])}, nil
}

func (e *blueskyExecutor) createTextPost(ctx context.Context, input map[string]any, session *blueskySession, secret string) (any, error) {
	record, err := blueskyTextPostRecord(input)
	if err != nil {
		return nil, err
	}
	payload, err := e.request(ctx, http.MethodPost, "/xrpc/com.atproto.repo.createRecord", nil, map[string]any{
		"repo":       session.DID,
		"collection": "app.bsky.feed.post",
		"record":     record,
	}, session.AccessJWT, secret)
	if err != nil {
		return nil, err
	}
	response, err := blueskyRecord(payload, "Bluesky create record response")
	if err != nil {
		return nil, err
	}
	uri, err := blueskyResponseString(response["uri"], "uri")
	if err != nil {
		return nil, err
	}
	cid, err := blueskyResponseString(response["cid"], "cid")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"uri":              uri,
		"cid":              cid,
		"validationStatus": blueskyOptionalString(response["validationStatus"]),
		"commit":           blueskyOptionalRecord(response["commit"]),
	}, nil
}

func blueskyTextPostRecord(input map[string]any) (map[string]any, error) {
	text, ok := input["text"].(string)
	if !ok || text == "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "text is required.")
	}
	if len(text) > blueskyPostTextMaxBytes {
		return nil, contract.Errorf(contract.ErrInvalidInput, "text must be at most %d UTF-8 bytes.", blueskyPostTextMaxBytes)
	}
	if blueskyGraphemeCount(text) > blueskyPostTextMaxGraphemes {
		return nil, contract.Errorf(contract.ErrInvalidInput, "text must be at most %d grapheme clusters.", blueskyPostTextMaxGraphemes)
	}

	record := map[string]any{
		"$type":     "app.bsky.feed.post",
		"text":      text,
		"createdAt": blueskyPostCreatedAt(input),
	}
	if langs := blueskyStringArray(input["langs"]); langs != nil {
		record["langs"] = langs
	}
	if tags := blueskyStringArray(input["tags"]); tags != nil {
		record["tags"] = tags
	}
	if facets, err := blueskyRecordArray(input["facets"]); err != nil {
		return nil, err
	} else if facets != nil {
		record["facets"] = facets
	}
	if reply := blueskyOptionalRecord(input["reply"]); reply != nil {
		record["reply"] = reply
	}
	if labels := blueskyOptionalRecord(input["labels"]); labels != nil {
		record["labels"] = labels
	}

	return record, nil
}

func blueskyPostCreatedAt(input map[string]any) string {
	if createdAt := providers.ProviderOptionalString(input, "createdAt"); createdAt != "" {
		return createdAt
	}

	return time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
}

// blueskyGraphemeCount approximates the extended grapheme clusters of UAX #29:
// combining marks, variation selectors, emoji modifiers, tags, keycaps and
// ZWJ-joined pictographic sequences attach to the preceding cluster, and
// consecutive regional indicator pairs count as one.
func blueskyGraphemeCount(text string) int {
	count := 0
	zwj := false
	pictographic := false
	regionalIndicators := 0
	previous := rune(0)
	for _, r := range text {
		if r == '\n' && previous == '\r' {
			previous = r
			continue
		}
		if blueskyGraphemeExtend(r) {
			previous = r
			continue
		}
		if r == '\u200d' {
			zwj = pictographic
			regionalIndicators = 0
			previous = r
			continue
		}
		if zwj && blueskyIsPictographic(r) {
			zwj = false
			pictographic = true
			previous = r
			continue
		}
		zwj = false
		if r >= 0x1F1E6 && r <= 0x1F1FF {
			if regionalIndicators%2 == 0 {
				count++
			}
			regionalIndicators++
			pictographic = false
		} else {
			count++
			regionalIndicators = 0
			pictographic = blueskyIsPictographic(r)
		}
		previous = r
	}

	return count
}

func blueskyGraphemeExtend(r rune) bool {
	return unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Mc, r) || unicode.Is(unicode.Me, r) ||
		(r >= 0xFE00 && r <= 0xFE0F) || (r >= 0xE0100 && r <= 0xE01EF) ||
		(r >= 0x1F3FB && r <= 0x1F3FF) || r == 0x20E3 || (r >= 0xE0020 && r <= 0xE007F)
}

func blueskyIsPictographic(r rune) bool {
	return (r >= 0x1F000 && r <= 0x1FAFF) || (r >= 0x2600 && r <= 0x27BF)
}

func (e *blueskyExecutor) request(
	ctx context.Context,
	method, path string,
	query url.Values,
	body any,
	accessJWT, secret string,
) (any, error) {
	target := strings.TrimRight(e.baseURL, "/") + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	headers := map[string]string{}
	if accessJWT != "" {
		headers["authorization"] = "Bearer " + accessJWT
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Headers: headers,
		Body:    body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := fmt.Sprintf("Bluesky request failed with HTTP %d", status)
		if parseErr == nil {
			if record, ok := payload.(map[string]any); ok {
				if text, ok := record["message"].(string); ok && text != "" {
					message = text
				} else if text, ok := record["error"].(string); ok && text != "" {
					message = text
				}
			}
		}

		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	if parseErr != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "invalid Bluesky response.")
	}
	if payload == nil {
		return map[string]any{}, nil
	}

	return payload, nil
}

func blueskyRecord(value any, label string) (map[string]any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "invalid %s.", label)
	}

	return record, nil
}

func blueskyArray(value any, field string) ([]any, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Bluesky response is missing %s.", field)
	}

	return items, nil
}

func blueskyResponseString(value any, field string) (string, error) {
	text, ok := value.(string)
	if !ok || text == "" {
		return "", contract.Errorf(contract.ErrProviderRequest, "Bluesky response is missing %s.", field)
	}

	return text, nil
}

func blueskyOptionalString(value any) any {
	if text, ok := value.(string); ok && text != "" {
		return text
	}

	return nil
}

func blueskyOptionalInteger(value any) any {
	switch number := value.(type) {
	case float64:
		if number == math.Trunc(number) {
			return number
		}
	case int:
		return number
	}

	return nil
}

func blueskyOptionalRecord(value any) map[string]any {
	record, _ := value.(map[string]any)

	return record
}

func blueskyStringArray(value any) []string {
	items, ok := value.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		out = append(out, fmt.Sprint(item))
	}

	return out
}

func blueskyRecordArray(value any) ([]any, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, nil
	}
	out := make([]any, 0, len(items))
	for _, item := range items {
		record, err := blueskyRecord(item, "Bluesky record item")
		if err != nil {
			return nil, err
		}
		out = append(out, record)
	}

	return out, nil
}

// blueskyProxy forwards caller requests to the API with an AT Protocol session
// created from the Connection's app password.
type blueskyProxy struct {
	executor *blueskyExecutor
	forward  *providers.HTTPProxyExecutor
}

func NewBlueskyProxy() *blueskyProxy {
	return &blueskyProxy{
		executor: NewBlueskyExecutor(),
		forward: &providers.HTTPProxyExecutor{
			MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
			Headers: func(accessJWT string) map[string]string {
				return map[string]string{
					"authorization": "Bearer " + accessJWT,
					"user-agent":    providers.ProviderUserAgent,
				}
			},
		},
	}
}

func (p *blueskyProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Bluesky", providers.APIKeyJSONBody("password"))
	if err != nil {
		return nil, err
	}
	handle, err := blueskyCredentialHandle(req.Credentials)
	if err != nil {
		return nil, err
	}
	session, err := p.executor.createSession(ctx, handle, auth.BodyValue, secret)
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": p.executor.baseURL, "apiKey": session.AccessJWT})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Bluesky Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	response, err := p.forward.Proxy(ctx, req)
	if err != nil {
		err = providers.ProviderRedactError(err, secret)
		err = providers.ProviderRedactError(err, session.AccessJWT)

		return nil, providers.ProviderRedactError(err, session.RefreshJWT)
	}
	if response != nil {
		body := providers.ProviderRedactKey(string(response.Body), secret)
		body = providers.ProviderRedactKey(body, session.AccessJWT)
		body = providers.ProviderRedactKey(body, session.RefreshJWT)
		response.Body = []byte(body)
	}

	return response, nil
}
