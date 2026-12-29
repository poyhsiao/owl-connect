package social

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const twitterAPIBaseURL = "https://api.x.com/2"

const twitterRequiredAuthorizationScopes = "tweet.read, users.read, offline.access"

type twitterCredential struct {
	AppBearerToken  string `json:"appBearerToken"`
	UserAccessToken string `json:"userAccessToken"`
	AccessToken     string `json:"accessToken"`
}

// twitterExecutor implements the Twitter/X API actions. This file covers the
// read surface: users, posts, timelines, engagements, lists, spaces, archive
// search, and compliance jobs.
type twitterExecutor struct {
	client              *http.Client
	apiURL              string
	mediaUploadURL      string
	AllowPrivateNetwork bool
}

func NewTwitterExecutor() *twitterExecutor {
	return &twitterExecutor{
		client:              http.DefaultClient,
		apiURL:              twitterAPIBaseURL,
		mediaUploadURL:      twitterMediaUploadURL,
		AllowPrivateNetwork: providers.AllowPrivateNetwork(),
	}
}

func (e *twitterExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	credential, err := readTwitterCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	userToken := strings.TrimSpace(credential.UserAccessToken)
	if out, handled, err := e.writeActions(ctx, req, credential); handled {
		return out, err
	}
	if out, handled, err := e.mediaActions(ctx, req, credential); handled {
		return out, err
	}

	switch req.ActionID {
	case "twitter.user_lookup_me":
		if userToken == "" {
			return nil, twitterMissingToken()
		}
		query := url.Values{}
		twitterAppendUserFields(query, req.Input)
		payload, err := e.requestJSON(ctx, userToken, http.MethodGet, "/users/me", query, nil, false)
		if err != nil {
			return nil, err
		}
		return twitterSingleUserResult(payload), nil
	case "twitter.user_lookup_by_username":
		if userToken == "" {
			return nil, twitterMissingToken()
		}
		username, err := twitterRequiredString(req.Input["username"], "username")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		twitterAppendUserFields(query, req.Input)
		payload, err := e.requestJSON(ctx, userToken, http.MethodGet, "/users/by/username/"+url.PathEscape(twitterNormalizeUsername(username)), query, nil, false)
		if err != nil {
			return nil, err
		}
		return twitterSingleUserResult(payload), nil
	case "twitter.get_user_by_id":
		if userToken == "" {
			return nil, twitterMissingToken()
		}
		id, err := twitterRequiredString(req.Input["id"], "id")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		twitterAppendUserFields(query, req.Input)
		payload, err := e.requestJSON(ctx, userToken, http.MethodGet, "/users/"+url.PathEscape(id), query, nil, false)
		if err != nil {
			return nil, err
		}
		return twitterSingleUserResult(payload), nil
	case "twitter.get_users_by_ids":
		if userToken == "" {
			return nil, twitterMissingToken()
		}
		query := url.Values{}
		twitterSetArrayQuery(query, "ids", req.Input["ids"])
		twitterAppendUserFields(query, req.Input)
		payload, err := e.requestJSON(ctx, userToken, http.MethodGet, "/users", query, nil, false)
		if err != nil {
			return nil, err
		}
		return twitterUsersResult(payload), nil
	case "twitter.user_lookup_by_usernames":
		if userToken == "" {
			return nil, twitterMissingToken()
		}
		query := url.Values{}
		usernames := []any{}
		for _, username := range twitterStringArray(req.Input["usernames"]) {
			usernames = append(usernames, twitterNormalizeUsername(username))
		}
		twitterSetArrayQuery(query, "usernames", usernames)
		twitterAppendUserFields(query, req.Input)
		payload, err := e.requestJSON(ctx, userToken, http.MethodGet, "/users/by", query, nil, false)
		if err != nil {
			return nil, err
		}
		return twitterUsersResult(payload), nil
	case "twitter.recent_search":
		if userToken == "" {
			return nil, twitterMissingToken()
		}
		query := url.Values{}
		twitterAppendSearchQuery(query, req.Input)
		payload, err := e.requestJSON(ctx, userToken, http.MethodGet, "/tweets/search/recent", query, nil, false)
		if err != nil {
			return nil, err
		}
		return twitterPostsResult(payload), nil
	case "twitter.search_recent_counts":
		if userToken == "" {
			return nil, twitterMissingToken()
		}
		query := url.Values{}
		for field, name := range map[string]string{
			"query": "query", "startTime": "start_time", "endTime": "end_time", "sinceId": "since_id",
			"untilId": "until_id", "nextToken": "next_token", "paginationToken": "pagination_token",
			"granularity": "granularity",
		} {
			twitterSetQuery(query, name, req.Input[field])
		}
		twitterSetArrayQuery(query, "search_count.fields", req.Input["searchCountFields"])
		payload, err := e.requestJSON(ctx, userToken, http.MethodGet, "/tweets/counts/recent", query, nil, false)
		if err != nil {
			return nil, err
		}
		return twitterCountsResult(payload), nil
	case "twitter.post_lookup_by_post_id":
		if userToken == "" {
			return nil, twitterMissingToken()
		}
		id, err := twitterRequiredString(req.Input["id"], "id")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		twitterAppendTweetFields(query, req.Input)
		payload, err := e.requestJSON(ctx, userToken, http.MethodGet, "/tweets/"+url.PathEscape(id), query, nil, false)
		if err != nil {
			return nil, err
		}
		return twitterSinglePostResult(payload), nil
	case "twitter.post_lookup_by_post_ids":
		if userToken == "" {
			return nil, twitterMissingToken()
		}
		query := url.Values{}
		twitterSetArrayQuery(query, "ids", req.Input["ids"])
		twitterAppendTweetFields(query, req.Input)
		payload, err := e.requestJSON(ctx, userToken, http.MethodGet, "/tweets", query, nil, false)
		if err != nil {
			return nil, err
		}
		return twitterPostsResult(payload), nil
	case "twitter.user_home_timeline_by_user_id":
		if userToken == "" {
			return nil, twitterMissingToken()
		}
		userID, err := twitterRequiredString(req.Input["userId"], "userId")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		for field, name := range map[string]string{"sinceId": "since_id", "untilId": "until_id", "maxResults": "max_results", "paginationToken": "pagination_token"} {
			twitterSetQuery(query, name, req.Input[field])
		}
		twitterAppendTweetFields(query, req.Input)
		payload, err := e.requestJSON(ctx, userToken, http.MethodGet, "/users/"+url.PathEscape(userID)+"/timelines/reverse_chronological", query, nil, false)
		if err != nil {
			return nil, err
		}
		return twitterPostsResult(payload), nil
	case "twitter.retrieve_posts_that_quote_a_post", "twitter.get_post_retweets":
		if userToken == "" {
			return nil, twitterMissingToken()
		}
		id, err := twitterRequiredString(req.Input["id"], "id")
		if err != nil {
			return nil, err
		}
		suffix := "/quote_tweets"
		if req.ActionID == "twitter.get_post_retweets" {
			suffix = "/retweets"
		}
		query := url.Values{}
		twitterSetQuery(query, "max_results", req.Input["maxResults"])
		twitterSetQuery(query, "pagination_token", req.Input["paginationToken"])
		twitterAppendTweetFields(query, req.Input)
		payload, err := e.requestJSON(ctx, userToken, http.MethodGet, "/tweets/"+url.PathEscape(id)+suffix, query, nil, false)
		if err != nil {
			return nil, err
		}
		return twitterPostsResult(payload), nil
	case "twitter.get_space_posts":
		if userToken == "" {
			return nil, twitterMissingToken()
		}
		spaceID, err := twitterRequiredString(req.Input["spaceId"], "spaceId")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		twitterSetQuery(query, "max_results", req.Input["maxResults"])
		twitterAppendTweetFields(query, req.Input)
		payload, err := e.requestJSON(ctx, userToken, http.MethodGet, "/spaces/"+url.PathEscape(spaceID)+"/tweets", query, nil, false)
		if err != nil {
			return nil, err
		}
		return twitterPostsResult(payload), nil
	case "twitter.bookmarks_by_user":
		if userToken == "" {
			return nil, twitterMissingToken()
		}
		userID, err := twitterRequiredString(req.Input["userId"], "userId")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		twitterSetQuery(query, "max_results", req.Input["maxResults"])
		twitterSetQuery(query, "pagination_token", req.Input["paginationToken"])
		twitterAppendTweetFields(query, req.Input)
		payload, err := e.requestJSON(ctx, userToken, http.MethodGet, "/users/"+url.PathEscape(userID)+"/bookmarks", query, nil, false)
		if err != nil {
			return nil, err
		}
		return twitterPostsResult(payload), nil
	case "twitter.returns_post_objects_liked_by_the_provided_user_id":
		if userToken == "" {
			return nil, twitterMissingToken()
		}
		userID, err := twitterRequiredString(req.Input["userId"], "userId")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		twitterSetQuery(query, "max_results", req.Input["maxResults"])
		twitterSetQuery(query, "pagination_token", req.Input["paginationToken"])
		twitterAppendTweetFields(query, req.Input)
		payload, err := e.requestJSON(ctx, userToken, http.MethodGet, "/users/"+url.PathEscape(userID)+"/liked_tweets", query, nil, false)
		if err != nil {
			return nil, err
		}
		return twitterPostsResult(payload), nil
	case "twitter.followers_by_user_id", "twitter.following_by_user_id", "twitter.get_muted_users":
		if userToken == "" {
			return nil, twitterMissingToken()
		}
		userID, err := twitterRequiredString(req.Input["userId"], "userId")
		if err != nil {
			return nil, err
		}
		suffix := map[string]string{
			"twitter.followers_by_user_id": "/followers",
			"twitter.following_by_user_id": "/following",
			"twitter.get_muted_users":      "/muting",
		}[req.ActionID]
		return e.userList(ctx, userToken, "/users/"+url.PathEscape(userID)+suffix, req.Input)
	case "twitter.get_post_retweeters_action", "twitter.list_post_likers":
		if userToken == "" {
			return nil, twitterMissingToken()
		}
		id, err := twitterRequiredString(req.Input["id"], "id")
		if err != nil {
			return nil, err
		}
		suffix := "/retweeted_by"
		if req.ActionID == "twitter.list_post_likers" {
			suffix = "/liking_users"
		}
		return e.userList(ctx, userToken, "/tweets/"+url.PathEscape(id)+suffix, req.Input)
	case "twitter.get_list_followers", "twitter.get_list_members":
		if userToken == "" {
			return nil, twitterMissingToken()
		}
		listID, err := twitterRequiredString(req.Input["listId"], "listId")
		if err != nil {
			return nil, err
		}
		suffix := "/followers"
		if req.ActionID == "twitter.get_list_members" {
			suffix = "/members"
		}
		return e.userList(ctx, userToken, "/lists/"+url.PathEscape(listID)+suffix, req.Input)
	case "twitter.get_space_ticket_buyers":
		if userToken == "" {
			return nil, twitterMissingToken()
		}
		spaceID, err := twitterRequiredString(req.Input["spaceId"], "spaceId")
		if err != nil {
			return nil, err
		}
		return e.userList(ctx, userToken, "/spaces/"+url.PathEscape(spaceID)+"/buyers", req.Input)
	case "twitter.full_archive_search":
		token, err := twitterAppToken(credential)
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		twitterAppendArchiveSearchQuery(query, req.Input)
		payload, err := e.requestJSON(ctx, token, http.MethodGet, "/tweets/search/all", query, nil, false)
		if err != nil {
			return nil, err
		}
		return twitterPostsResult(payload), nil
	case "twitter.search_full_archive_counts":
		token, err := twitterAppToken(credential)
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		for field, name := range map[string]string{
			"query": "query", "startTime": "start_time", "endTime": "end_time",
			"nextToken": "next_token", "granularity": "granularity",
		} {
			twitterSetQuery(query, name, req.Input[field])
		}
		payload, err := e.requestJSON(ctx, token, http.MethodGet, "/tweets/counts/all", query, nil, false)
		if err != nil {
			return nil, err
		}
		return twitterCountsResult(payload), nil
	case "twitter.get_compliance_job":
		token, err := twitterAppToken(credential)
		if err != nil {
			return nil, err
		}
		id, err := twitterRequiredString(req.Input["id"], "id")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		twitterSetArrayQuery(query, "compliance_job.fields", req.Input["complianceJobFields"])
		payload, err := e.requestJSON(ctx, token, http.MethodGet, "/compliance/jobs/"+url.PathEscape(id), query, nil, false)
		if err != nil {
			return nil, err
		}
		return map[string]any{"job": twitterComplianceJob(payload["data"]), "raw": payload}, nil
	case "twitter.get_compliance_jobs":
		token, err := twitterAppToken(credential)
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		twitterSetQuery(query, "type", req.Input["type"])
		twitterSetQuery(query, "status", req.Input["status"])
		twitterSetArrayQuery(query, "compliance_job.fields", req.Input["complianceJobFields"])
		payload, err := e.requestJSON(ctx, token, http.MethodGet, "/compliance/jobs", query, nil, false)
		if err != nil {
			return nil, err
		}
		jobs := []any{}
		if array, ok := payload["data"].([]any); ok {
			for _, item := range array {
				jobs = append(jobs, twitterComplianceJob(item))
			}
		}
		out := map[string]any{"jobs": jobs}
		if payload["meta"] != nil {
			out["meta"] = payload["meta"]
		}
		return out, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

// QueryOAuthIdentity resolves the provider account of an OAuth2 credential.
func (e *twitterExecutor) QueryOAuthIdentity(ctx context.Context, credential string) (string, error) {
	return e.QueryIdentity(ctx, credential)
}

// QueryIdentity reads /users/me to prove the user access token works.
func (e *twitterExecutor) QueryIdentity(ctx context.Context, credential string) (string, error) {
	parsed, err := readTwitterCredential(credential)
	if err != nil {
		return "", err
	}
	token := strings.TrimSpace(parsed.UserAccessToken)
	if token == "" {
		return "", twitterMissingToken()
	}
	query := url.Values{"user.fields": {"id,name,username,profile_image_url"}}
	payload, err := e.requestJSON(ctx, token, http.MethodGet, "/users/me", query, nil, true)
	if err != nil {
		return "", err
	}
	account, _ := payload["data"].(map[string]any)
	id, _ := account["id"].(string)
	username, _ := account["username"].(string)
	if id == "" || username == "" {
		return "", contract.Errorf(contract.ErrProviderRequest, "twitter current user response is missing id or username")
	}

	return id, nil
}

func readTwitterCredential(credentials string) (twitterCredential, error) {
	if strings.TrimSpace(credentials) == "" {
		return twitterCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Twitter Connection credential is required.")
	}
	var credential twitterCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return twitterCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Twitter Connection credential must be a JSON object.")
	}
	if credential.UserAccessToken == "" {
		credential.UserAccessToken = credential.AccessToken
	}
	if strings.TrimSpace(credential.UserAccessToken) == "" && strings.TrimSpace(credential.AppBearerToken) == "" {
		return twitterCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Twitter Connection credential needs userAccessToken or appBearerToken.")
	}

	return credential, nil
}

func twitterMissingToken() error {
	return contract.Errorf(contract.ErrProviderRequest, "twitter request token is missing")
}

func twitterAppToken(credential twitterCredential) (string, error) {
	token := strings.TrimSpace(credential.AppBearerToken)
	if token == "" {
		return "", contract.Errorf(contract.ErrProviderRequest, "twitter app bearer token is required")
	}

	return token, nil
}

func (e *twitterExecutor) userList(ctx context.Context, token, path string, input map[string]any) (any, error) {
	query := url.Values{}
	twitterSetQuery(query, "max_results", input["maxResults"])
	twitterSetQuery(query, "pagination_token", input["paginationToken"])
	twitterAppendUserFields(query, input)
	payload, err := e.requestJSON(ctx, token, http.MethodGet, path, query, nil, false)
	if err != nil {
		return nil, err
	}

	return twitterUsersResult(payload), nil
}

func (e *twitterExecutor) requestJSON(ctx context.Context, token, method, path string, query url.Values, body any, validate bool) (map[string]any, error) {
	target := e.apiURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{"authorization": "Bearer " + token, "accept": "application/json"}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{Method: method, URL: target, Body: body, Headers: headers})
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "twitter request failed: %s", err)
	}
	payload, parseErr := twitterPayload(raw)
	if status < 200 || status >= 300 {
		return nil, twitterAPIError(status, payload, validate)
	}
	if parseErr != nil {
		return nil, parseErr
	}
	envelope, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "twitter returned an invalid response")
	}

	return envelope, nil
}

func twitterPayload(raw []byte) (any, error) {
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return map[string]any{}, nil
	}
	var payload any
	if err := json.Unmarshal([]byte(text), &payload); err != nil {
		return text, contract.Errorf(contract.ErrProviderRequest, "twitter returned invalid JSON response")
	}

	return payload, nil
}

func twitterAPIError(status int, payload any, validate bool) error {
	record, _ := payload.(map[string]any)
	message := ""
	for _, field := range []string{"detail", "error", "message", "title"} {
		if text, ok := record[field].(string); ok && text != "" {
			message = text
			break
		}
	}
	details := []string{}
	if errors, ok := record["errors"].([]any); ok {
		for _, item := range errors {
			errorRecord, _ := item.(map[string]any)
			for _, field := range []string{"detail", "message", "title"} {
				if text, ok := errorRecord[field].(string); ok && text != "" {
					details = append(details, text)
					break
				}
			}
		}
	}
	if message == "" {
		message = "twitter request failed with status " + strconv.Itoa(status)
	}
	if len(details) > 0 {
		message += ": " + strings.Join(details, "; ")
	}
	switch status {
	case http.StatusUnauthorized:
		if validate {
			return contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
		}
		return providers.ProviderStatusError(http.StatusUnauthorized, message)
	case http.StatusForbidden:
		return providers.ProviderStatusError(http.StatusForbidden, message+". Check that the Twitter OAuth grant includes these scopes: "+twitterRequiredAuthorizationScopes)
	case http.StatusTooManyRequests:
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	default:
		return contract.Errorf(contract.ErrProviderRequest, "%s", message)
	}
}

func twitterSetQuery(query url.Values, key string, value any) {
	if value == nil {
		return
	}
	text := strings.TrimSpace(fmt.Sprint(value))
	if text == "" {
		return
	}
	query.Set(key, text)
}

func twitterSetArrayQuery(query url.Values, key string, value any) {
	items := twitterStringArray(value)
	if len(items) == 0 {
		return
	}
	query.Set(key, strings.Join(items, ","))
}

func twitterStringArray(value any) []string {
	array, ok := value.([]any)
	if !ok {
		return nil
	}
	items := make([]string, 0, len(array))
	for _, item := range array {
		if text, ok := item.(string); ok {
			text = strings.TrimSpace(text)
			if text != "" {
				items = append(items, text)
			}
		}
	}

	return items
}

func twitterNormalizeUsername(value string) string {
	return strings.TrimLeft(strings.TrimSpace(value), "@")
}

func twitterRequiredString(value any, field string) (string, error) {
	text, ok := value.(string)
	if !ok || strings.TrimSpace(text) == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s is required", field)
	}

	return strings.TrimSpace(text), nil
}

func twitterAppendUserFields(query url.Values, input map[string]any) {
	twitterSetArrayQuery(query, "expansions", input["expansions"])
	twitterSetArrayQuery(query, "user.fields", input["userFields"])
	twitterSetArrayQuery(query, "tweet.fields", input["tweetFields"])
}

func twitterAppendTweetFields(query url.Values, input map[string]any) {
	twitterSetArrayQuery(query, "expansions", input["expansions"])
	twitterSetArrayQuery(query, "poll.fields", input["pollFields"])
	twitterSetArrayQuery(query, "user.fields", input["userFields"])
	twitterSetArrayQuery(query, "media.fields", input["mediaFields"])
	twitterSetArrayQuery(query, "place.fields", input["placeFields"])
	twitterSetArrayQuery(query, "tweet.fields", input["tweetFields"])
}

func twitterAppendSearchQuery(query url.Values, input map[string]any) {
	for field, name := range map[string]string{
		"query": "query", "startTime": "start_time", "endTime": "end_time", "sinceId": "since_id",
		"untilId": "until_id", "maxResults": "max_results", "nextToken": "next_token",
		"paginationToken": "pagination_token", "sortOrder": "sort_order",
	} {
		twitterSetQuery(query, name, input[field])
	}
	twitterAppendTweetFields(query, input)
}

func twitterAppendArchiveSearchQuery(query url.Values, input map[string]any) {
	for field, name := range map[string]string{
		"query": "query", "startTime": "start_time", "endTime": "end_time", "sinceId": "since_id",
		"untilId": "until_id", "maxResults": "max_results", "nextToken": "next_token", "sortOrder": "sort_order",
	} {
		twitterSetQuery(query, name, input[field])
	}
	twitterAppendTweetFields(query, input)
}

func twitterSingleUserResult(payload map[string]any) map[string]any {
	out := map[string]any{"user": twitterUser(payload["data"])}
	if payload["includes"] != nil {
		out["includes"] = payload["includes"]
	}

	return out
}

func twitterUsersResult(payload map[string]any) map[string]any {
	users := []any{}
	if array, ok := payload["data"].([]any); ok {
		for _, item := range array {
			users = append(users, twitterUser(item))
		}
	}
	out := map[string]any{"users": users}
	if payload["includes"] != nil {
		out["includes"] = payload["includes"]
	}
	if payload["meta"] != nil {
		out["meta"] = twitterPaginationMeta(payload["meta"])
	}

	return out
}

func twitterSinglePostResult(payload map[string]any) map[string]any {
	out := map[string]any{"post": twitterPost(payload["data"])}
	if payload["includes"] != nil {
		out["includes"] = payload["includes"]
	}

	return out
}

func twitterPostsResult(payload map[string]any) map[string]any {
	posts := []any{}
	if array, ok := payload["data"].([]any); ok {
		for _, item := range array {
			posts = append(posts, twitterPost(item))
		}
	}
	out := map[string]any{"posts": posts}
	if payload["includes"] != nil {
		out["includes"] = payload["includes"]
	}
	if payload["meta"] != nil {
		out["meta"] = twitterPaginationMeta(payload["meta"])
	}

	return out
}

func twitterCountsResult(payload map[string]any) map[string]any {
	counts := []any{}
	if array, ok := payload["data"].([]any); ok {
		for _, item := range array {
			counts = append(counts, twitterSearchCount(item))
		}
	}
	out := map[string]any{"counts": counts}
	if payload["meta"] != nil {
		out["meta"] = payload["meta"]
	}

	return out
}

func twitterUser(value any) map[string]any {
	record, _ := value.(map[string]any)
	if record == nil {
		record = map[string]any{}
	}
	out := map[string]any{
		"id":       twitterString(record["id"]),
		"name":     twitterString(record["name"]),
		"username": twitterString(record["username"]),
		"raw":      record,
	}
	for field, name := range map[string]string{
		"description": "description", "location": "location", "url": "url",
		"profileImageUrl": "profile_image_url", "profileBannerUrl": "profile_banner_url",
		"createdAt": "created_at", "verifiedType": "verified_type",
	} {
		if record[name] != nil {
			out[field] = twitterRawString(record[name])
		}
	}
	if value, ok := record["verified"].(bool); ok {
		out["verified"] = value
	}
	if value, ok := record["protected"].(bool); ok {
		out["protected"] = value
	}
	if record["public_metrics"] != nil {
		out["publicMetrics"] = twitterObjectValue(record["public_metrics"])
	}

	return out
}

func twitterPost(value any) map[string]any {
	record, _ := value.(map[string]any)
	if record == nil {
		record = map[string]any{}
	}
	out := map[string]any{
		"id":   twitterString(record["id"]),
		"text": twitterString(record["text"]),
		"raw":  record,
	}
	for field, name := range map[string]string{"authorId": "author_id", "createdAt": "created_at", "lang": "lang"} {
		if record[name] != nil {
			out[field] = twitterRawString(record[name])
		}
	}
	if record["public_metrics"] != nil {
		out["publicMetrics"] = twitterObjectValue(record["public_metrics"])
	}

	return out
}

func twitterPaginationMeta(value any) map[string]any {
	record, _ := value.(map[string]any)
	if record == nil {
		record = map[string]any{}
	}
	out := map[string]any{"resultCount": twitterNumber(record["result_count"]), "raw": record}
	for field, name := range map[string]string{
		"nextToken": "next_token", "previousToken": "previous_token",
		"newestId": "newest_id", "oldestId": "oldest_id",
	} {
		if record[name] != nil {
			out[field] = twitterRawString(record[name])
		}
	}

	return out
}

func twitterSearchCount(value any) map[string]any {
	record, _ := value.(map[string]any)
	if record == nil {
		record = map[string]any{}
	}

	return map[string]any{
		"start":      twitterString(record["start"]),
		"end":        twitterString(record["end"]),
		"tweetCount": twitterNumber(record["tweet_count"]),
		"raw":        record,
	}
}

func twitterComplianceJob(value any) map[string]any {
	record, _ := value.(map[string]any)
	if record == nil {
		record = map[string]any{}
	}
	out := map[string]any{
		"id":     twitterString(record["id"]),
		"type":   twitterString(record["type"]),
		"status": twitterString(record["status"]),
		"raw":    record,
	}
	for field, name := range map[string]string{
		"name": "name", "createdAt": "created_at", "uploadUrl": "upload_url",
		"downloadUrl": "download_url", "uploadExpiresAt": "upload_expires_at",
		"downloadExpiresAt": "download_expires_at",
	} {
		if record[name] != nil {
			out[field] = twitterRawString(record[name])
		}
	}
	if value, ok := record["resumable"].(bool); ok {
		out["resumable"] = value
	}

	return out
}

func twitterString(value any) string {
	switch typed := value.(type) {
	case nil:
		return ""
	case string:
		return typed
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(typed)
	default:
		return fmt.Sprint(typed)
	}
}

func twitterRawString(value any) any {
	if text, ok := value.(string); ok {
		return text
	}

	return nil
}

func twitterNumber(value any) float64 {
	switch typed := value.(type) {
	case float64:
		return typed
	case string:
		if parsed, err := strconv.ParseFloat(strings.TrimSpace(typed), 64); err == nil {
			return parsed
		}
	}

	return 0
}

func twitterObjectValue(value any) map[string]any {
	record, ok := value.(map[string]any)
	if !ok {
		return map[string]any{}
	}

	return record
}

// twitterProxy forwards caller requests to the X API with the user token (or
// app bearer token when no user token exists), reusing the bounded proxy.
type twitterProxy struct {
	executor *twitterExecutor
}

func NewTwitterProxy() *twitterProxy {
	return &twitterProxy{executor: NewTwitterExecutor()}
}

func (p *twitterProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	credential, err := readTwitterCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	token := strings.TrimSpace(credential.UserAccessToken)
	if token == "" {
		token = strings.TrimSpace(credential.AppBearerToken)
	}
	if token == "" {
		return nil, twitterMissingToken()
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": p.executor.apiURL, "apiKey": token})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Twitter Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return (&providers.HTTPProxyExecutor{MaxResponseBytes: contract.DefaultProxyMaxResponseBytes}).Proxy(ctx, req)
}
