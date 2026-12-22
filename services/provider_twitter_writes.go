package services

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
)

var twitterWriteActions = map[string]bool{
	"twitter.creation_of_a_post":              true,
	"twitter.post_delete_by_post_id":          true,
	"twitter.hide_replies":                    true,
	"twitter.follow_user":                     true,
	"twitter.unfollow_user":                   true,
	"twitter.user_like_post":                  true,
	"twitter.unlike_post":                     true,
	"twitter.add_post_to_bookmarks":           true,
	"twitter.remove_post_from_bookmarks":      true,
	"twitter.retweet_post":                    true,
	"twitter.unretweet_post":                  true,
	"twitter.mute_user":                       true,
	"twitter.unmute_user":                     true,
	"twitter.create_list":                     true,
	"twitter.get_list":                        true,
	"twitter.get_user_followed_lists":         true,
	"twitter.get_user_list_memberships":       true,
	"twitter.get_user_owned_lists":            true,
	"twitter.get_user_pinned_lists":           true,
	"twitter.list_posts_timeline_by_list_id":  true,
	"twitter.delete_list":                     true,
	"twitter.update_list":                     true,
	"twitter.add_list_member":                 true,
	"twitter.remove_list_member":              true,
	"twitter.follow_list":                     true,
	"twitter.unfollow_list":                   true,
	"twitter.pin_list":                        true,
	"twitter.unpin_list":                      true,
	"twitter.search_spaces":                   true,
	"twitter.get_space_by_id":                 true,
	"twitter.get_spaces_by_ids":               true,
	"twitter.get_spaces_by_creators":          true,
	"twitter.get_recent_dm_events":            true,
	"twitter.get_dm_event":                    true,
	"twitter.get_dm_conversation_events":      true,
	"twitter.retrieve_dm_conversation_events": true,
	"twitter.send_a_new_message_to_a_user":    true,
	"twitter.send_dm_to_conversation":         true,
	"twitter.create_dm_conversation":          true,
	"twitter.delete_dm":                       true,
	"twitter.create_compliance_job":           true,
}

// writeActions covers the Twitter write, list, space, DM, and compliance
// creation actions.
func (e *twitterExecutor) writeActions(ctx context.Context, req contract.ExecuteRequest, credential twitterCredential) (any, bool, error) {
	action := req.ActionID
	if !twitterWriteActions[action] {
		return nil, false, nil
	}
	token := strings.TrimSpace(credential.UserAccessToken)
	if token == "" && action != "twitter.create_compliance_job" {
		return nil, true, twitterMissingToken()
	}

	switch action {
	case "twitter.creation_of_a_post":
		body, err := twitterCreatePostBody(req.Input)
		if err != nil {
			return nil, true, err
		}
		payload, err := e.requestJSON(ctx, token, http.MethodPost, "/tweets", nil, body, false)
		if err != nil {
			return nil, true, err
		}
		data := twitterObjectValue(payload["data"])
		out := map[string]any{"id": twitterString(data["id"]), "text": twitterString(data["text"]), "raw": payload}
		if ids, ok := data["edit_history_tweet_ids"].([]any); ok {
			out["editHistoryTweetIds"] = ids
		}
		return out, true, nil
	case "twitter.post_delete_by_post_id":
		id, err := twitterRequiredString(req.Input["id"], "id")
		if err != nil {
			return nil, true, err
		}
		payload, err := e.requestJSON(ctx, token, http.MethodDelete, "/tweets/"+url.PathEscape(id), nil, nil, false)
		if err != nil {
			return nil, true, err
		}
		deleted, _ := twitterObjectValue(payload["data"])["deleted"].(bool)
		return map[string]any{"deleted": deleted, "raw": payload}, true, nil
	case "twitter.hide_replies":
		id, err := twitterRequiredString(req.Input["id"], "id")
		if err != nil {
			return nil, true, err
		}
		hidden, _ := req.Input["hidden"].(bool)
		payload, err := e.requestJSON(ctx, token, http.MethodPut, "/tweets/"+url.PathEscape(id)+"/hidden", nil, map[string]any{"hidden": hidden}, false)
		if err != nil {
			return nil, true, err
		}
		hiddenResult, _ := twitterObjectValue(payload["data"])["hidden"].(bool)
		return map[string]any{"hidden": hiddenResult, "raw": payload}, true, nil
	case "twitter.follow_user", "twitter.unfollow_user", "twitter.mute_user", "twitter.unmute_user":
		userID, err := twitterRequiredString(req.Input["userId"], "userId")
		if err != nil {
			return nil, true, err
		}
		targetID, err := twitterRequiredString(req.Input["targetUserId"], "targetUserId")
		if err != nil {
			return nil, true, err
		}
		following := action == "twitter.follow_user" || action == "twitter.unfollow_user"
		collection, outputKey := "following", "following"
		responseKey := "following"
		if !following {
			collection, outputKey, responseKey = "muting", "muted", "muted"
		}
		path := "/users/" + url.PathEscape(userID) + "/" + collection
		method := http.MethodDelete
		var body map[string]any
		if action == "twitter.follow_user" || action == "twitter.mute_user" {
			method = http.MethodPost
			body = map[string]any{"target_user_id": targetID}
		} else {
			path += "/" + url.PathEscape(targetID)
		}
		out, err := e.booleanMutation(ctx, token, method, path, body, responseKey, outputKey)
		return out, true, err
	case "twitter.user_like_post", "twitter.unlike_post", "twitter.add_post_to_bookmarks", "twitter.remove_post_from_bookmarks", "twitter.retweet_post", "twitter.unretweet_post":
		userID, err := twitterRequiredString(req.Input["userId"], "userId")
		if err != nil {
			return nil, true, err
		}
		tweetID, err := twitterRequiredString(req.Input["tweetId"], "tweetId")
		if err != nil {
			return nil, true, err
		}
		path := "/users/" + url.PathEscape(userID)
		responseKey := map[string]string{
			"twitter.user_like_post":             "liked",
			"twitter.unlike_post":                "liked",
			"twitter.add_post_to_bookmarks":      "bookmarked",
			"twitter.remove_post_from_bookmarks": "bookmarked",
			"twitter.retweet_post":               "retweeted",
			"twitter.unretweet_post":             "retweeted",
		}[action]
		suffix := map[string]string{
			"twitter.user_like_post":             "/likes",
			"twitter.unlike_post":                "/likes/" + url.PathEscape(tweetID),
			"twitter.add_post_to_bookmarks":      "/bookmarks",
			"twitter.remove_post_from_bookmarks": "/bookmarks/" + url.PathEscape(tweetID),
			"twitter.retweet_post":               "/retweets",
			"twitter.unretweet_post":             "/retweets/" + url.PathEscape(tweetID),
		}[action]
		method := http.MethodPost
		var body map[string]any
		if action == "twitter.user_like_post" || action == "twitter.add_post_to_bookmarks" || action == "twitter.retweet_post" {
			body = map[string]any{"tweet_id": tweetID}
		} else {
			method = http.MethodDelete
		}
		out, err := e.booleanMutation(ctx, token, method, path+suffix, body, responseKey, responseKey)
		return out, true, err
	case "twitter.create_list":
		name, err := twitterRequiredString(req.Input["name"], "name")
		if err != nil {
			return nil, true, err
		}
		body := map[string]any{"name": name}
		if description, ok := req.Input["description"].(string); ok {
			body["description"] = description
		}
		if private, ok := req.Input["private"].(bool); ok {
			body["private"] = private
		}
		payload, err := e.requestJSON(ctx, token, http.MethodPost, "/lists", nil, body, false)
		if err != nil {
			return nil, true, err
		}
		return twitterSingleListResult(payload), true, nil
	case "twitter.get_list":
		id, err := twitterRequiredString(req.Input["id"], "id")
		if err != nil {
			return nil, true, err
		}
		query := url.Values{}
		twitterAppendListFields(query, req.Input)
		payload, err := e.requestJSON(ctx, token, http.MethodGet, "/lists/"+url.PathEscape(id), query, nil, false)
		if err != nil {
			return nil, true, err
		}
		return twitterSingleListResult(payload), true, nil
	case "twitter.get_user_followed_lists", "twitter.get_user_list_memberships", "twitter.get_user_owned_lists", "twitter.get_user_pinned_lists":
		userID, err := twitterRequiredString(req.Input["userId"], "userId")
		if err != nil {
			return nil, true, err
		}
		suffix := map[string]string{
			"twitter.get_user_followed_lists":   "/followed_lists",
			"twitter.get_user_list_memberships": "/list_memberships",
			"twitter.get_user_owned_lists":      "/owned_lists",
			"twitter.get_user_pinned_lists":     "/pinned_lists",
		}[action]
		query := url.Values{}
		twitterSetQuery(query, "max_results", req.Input["maxResults"])
		twitterSetQuery(query, "pagination_token", req.Input["paginationToken"])
		twitterAppendListFields(query, req.Input)
		payload, err := e.requestJSON(ctx, token, http.MethodGet, "/users/"+url.PathEscape(userID)+suffix, query, nil, false)
		if err != nil {
			return nil, true, err
		}
		return twitterListsResult(payload), true, nil
	case "twitter.list_posts_timeline_by_list_id":
		listID, err := twitterRequiredString(req.Input["listId"], "listId")
		if err != nil {
			return nil, true, err
		}
		query := url.Values{}
		for field, name := range map[string]string{"sinceId": "since_id", "untilId": "until_id", "maxResults": "max_results", "paginationToken": "pagination_token"} {
			twitterSetQuery(query, name, req.Input[field])
		}
		twitterAppendTweetFields(query, req.Input)
		payload, err := e.requestJSON(ctx, token, http.MethodGet, "/lists/"+url.PathEscape(listID)+"/tweets", query, nil, false)
		if err != nil {
			return nil, true, err
		}
		return twitterPostsResult(payload), true, nil
	case "twitter.delete_list":
		id, err := twitterRequiredString(req.Input["id"], "id")
		if err != nil {
			return nil, true, err
		}
		out, err := e.booleanMutation(ctx, token, http.MethodDelete, "/lists/"+url.PathEscape(id), nil, "deleted", "deleted")
		return out, true, err
	case "twitter.update_list":
		id, err := twitterRequiredString(req.Input["id"], "id")
		if err != nil {
			return nil, true, err
		}
		body := map[string]any{}
		if name, ok := req.Input["name"].(string); ok {
			body["name"] = name
		}
		if description, ok := req.Input["description"].(string); ok {
			body["description"] = description
		}
		if private, ok := req.Input["private"].(bool); ok {
			body["private"] = private
		}
		out, err := e.booleanMutation(ctx, token, http.MethodPut, "/lists/"+url.PathEscape(id), body, "updated", "updated")
		return out, true, err
	case "twitter.add_list_member", "twitter.remove_list_member":
		listID, err := twitterRequiredString(req.Input["listId"], "listId")
		if err != nil {
			return nil, true, err
		}
		userID, err := twitterRequiredString(req.Input["userId"], "userId")
		if err != nil {
			return nil, true, err
		}
		path := "/lists/" + url.PathEscape(listID) + "/members"
		method := http.MethodPost
		var body map[string]any
		if action == "twitter.add_list_member" {
			body = map[string]any{"user_id": userID}
		} else {
			method = http.MethodDelete
			path += "/" + url.PathEscape(userID)
		}
		out, err := e.booleanMutation(ctx, token, method, path, body, "is_member", "isMember")
		return out, true, err
	case "twitter.follow_list", "twitter.unfollow_list", "twitter.pin_list", "twitter.unpin_list":
		userID, err := twitterRequiredString(req.Input["userId"], "userId")
		if err != nil {
			return nil, true, err
		}
		listID, err := twitterRequiredString(req.Input["listId"], "listId")
		if err != nil {
			return nil, true, err
		}
		following := action == "twitter.follow_list" || action == "twitter.unfollow_list"
		collection := "pinned_lists"
		if following {
			collection = "followed_lists"
		}
		path := "/users/" + url.PathEscape(userID) + "/" + collection
		method := http.MethodPost
		var body map[string]any
		if action == "twitter.follow_list" || action == "twitter.pin_list" {
			body = map[string]any{"list_id": listID}
		} else {
			method = http.MethodDelete
			path += "/" + url.PathEscape(listID)
		}
		responseKey := "pinned"
		if following {
			responseKey = "following"
		}
		out, err := e.booleanMutation(ctx, token, method, path, body, responseKey, responseKey)
		return out, true, err
	case "twitter.search_spaces":
		query := url.Values{}
		twitterSetQuery(query, "query", req.Input["query"])
		twitterSetQuery(query, "state", req.Input["state"])
		twitterSetQuery(query, "max_results", req.Input["maxResults"])
		twitterAppendSpaceFields(query, req.Input)
		payload, err := e.requestJSON(ctx, token, http.MethodGet, "/spaces/search", query, nil, false)
		if err != nil {
			return nil, true, err
		}
		return twitterSpacesResult(payload), true, nil
	case "twitter.get_space_by_id":
		id, err := twitterRequiredString(req.Input["id"], "id")
		if err != nil {
			return nil, true, err
		}
		query := url.Values{}
		twitterAppendSpaceFields(query, req.Input)
		payload, err := e.requestJSON(ctx, token, http.MethodGet, "/spaces/"+url.PathEscape(id), query, nil, false)
		if err != nil {
			return nil, true, err
		}
		return twitterSingleSpaceResult(payload), true, nil
	case "twitter.get_spaces_by_ids", "twitter.get_spaces_by_creators":
		query := url.Values{}
		if action == "twitter.get_spaces_by_ids" {
			twitterSetArrayQuery(query, "ids", req.Input["ids"])
		} else {
			twitterSetArrayQuery(query, "user_ids", req.Input["userIds"])
		}
		twitterAppendSpaceFields(query, req.Input)
		path := "/spaces"
		if action == "twitter.get_spaces_by_creators" {
			path = "/spaces/by/creator_ids"
		}
		payload, err := e.requestJSON(ctx, token, http.MethodGet, path, query, nil, false)
		if err != nil {
			return nil, true, err
		}
		return twitterSpacesResult(payload), true, nil
	case "twitter.get_recent_dm_events":
		query := url.Values{}
		twitterAppendDmFields(query, req.Input)
		twitterSetArrayQuery(query, "event_types", req.Input["eventTypes"])
		twitterSetQuery(query, "max_results", req.Input["maxResults"])
		twitterSetQuery(query, "pagination_token", req.Input["paginationToken"])
		payload, err := e.requestJSON(ctx, token, http.MethodGet, "/dm_events", query, nil, false)
		if err != nil {
			return nil, true, err
		}
		return twitterDmEventsResult(payload), true, nil
	case "twitter.get_dm_event":
		eventID, err := twitterRequiredString(req.Input["eventId"], "eventId")
		if err != nil {
			return nil, true, err
		}
		query := url.Values{}
		twitterAppendDmFields(query, req.Input)
		payload, err := e.requestJSON(ctx, token, http.MethodGet, "/dm_events/"+url.PathEscape(eventID), query, nil, false)
		if err != nil {
			return nil, true, err
		}
		return twitterSingleDmEventResult(payload), true, nil
	case "twitter.get_dm_conversation_events", "twitter.retrieve_dm_conversation_events":
		query := url.Values{}
		twitterAppendDmFields(query, req.Input)
		twitterSetArrayQuery(query, "event_types", req.Input["eventTypes"])
		twitterSetQuery(query, "max_results", req.Input["maxResults"])
		twitterSetQuery(query, "pagination_token", req.Input["paginationToken"])
		path := ""
		if action == "twitter.get_dm_conversation_events" {
			participantID, err := twitterRequiredString(req.Input["participantId"], "participantId")
			if err != nil {
				return nil, true, err
			}
			path = "/dm_conversations/with/" + url.PathEscape(participantID) + "/dm_events"
		} else {
			conversationID, err := twitterRequiredString(req.Input["dmConversationId"], "dmConversationId")
			if err != nil {
				return nil, true, err
			}
			path = "/dm_conversations/" + url.PathEscape(conversationID) + "/dm_events"
		}
		payload, err := e.requestJSON(ctx, token, http.MethodGet, path, query, nil, false)
		if err != nil {
			return nil, true, err
		}
		return twitterDmEventsResult(payload), true, nil
	case "twitter.send_a_new_message_to_a_user", "twitter.send_dm_to_conversation":
		body, err := twitterDmMessageBody(req.Input)
		if err != nil {
			return nil, true, err
		}
		path := ""
		if action == "twitter.send_a_new_message_to_a_user" {
			participantID, err := twitterRequiredString(req.Input["participantId"], "participantId")
			if err != nil {
				return nil, true, err
			}
			path = "/dm_conversations/with/" + url.PathEscape(participantID) + "/messages"
		} else {
			conversationID, err := twitterRequiredString(req.Input["dmConversationId"], "dmConversationId")
			if err != nil {
				return nil, true, err
			}
			path = "/dm_conversations/" + url.PathEscape(conversationID) + "/messages"
		}
		payload, err := e.requestJSON(ctx, token, http.MethodPost, path, nil, body, false)
		if err != nil {
			return nil, true, err
		}
		return twitterDmMutationResult(payload), true, nil
	case "twitter.create_dm_conversation":
		body, err := twitterCreateDmConversationBody(req.Input)
		if err != nil {
			return nil, true, err
		}
		payload, err := e.requestJSON(ctx, token, http.MethodPost, "/dm_conversations", nil, body, false)
		if err != nil {
			return nil, true, err
		}
		return twitterDmMutationResult(payload), true, nil
	case "twitter.delete_dm":
		eventID, err := twitterRequiredString(req.Input["eventId"], "eventId")
		if err != nil {
			return nil, true, err
		}
		out, err := e.booleanMutation(ctx, token, http.MethodDelete, "/dm_events/"+url.PathEscape(eventID), nil, "deleted", "deleted")
		return out, true, err
	case "twitter.create_compliance_job":
		appToken, err := twitterAppToken(credential)
		if err != nil {
			return nil, true, err
		}
		jobType, err := twitterRequiredString(req.Input["type"], "type")
		if err != nil {
			return nil, true, err
		}
		body := map[string]any{"type": jobType}
		if name := strings.TrimSpace(twitterOptionalText(req.Input["name"])); name != "" {
			body["name"] = name
		}
		if resumable, ok := req.Input["resumable"].(bool); ok {
			body["resumable"] = resumable
		}
		payload, err := e.requestJSON(ctx, appToken, http.MethodPost, "/compliance/jobs", nil, body, false)
		if err != nil {
			return nil, true, err
		}
		return map[string]any{"job": twitterComplianceJob(payload["data"]), "raw": payload}, true, nil
	}

	return nil, false, nil
}

func (e *twitterExecutor) booleanMutation(ctx context.Context, token, method, path string, body map[string]any, responseKey, outputKey string) (any, error) {
	payload, err := e.requestJSON(ctx, token, method, path, nil, body, false)
	if err != nil {
		return nil, err
	}
	value, _ := twitterObjectValue(payload["data"])[responseKey].(bool)

	return map[string]any{outputKey: value, "raw": payload}, nil
}

func twitterOptionalText(value any) string {
	text, _ := value.(string)

	return text
}

func twitterAppendListFields(query url.Values, input map[string]any) {
	twitterSetArrayQuery(query, "list.fields", input["listFields"])
	twitterSetArrayQuery(query, "expansions", input["expansions"])
	twitterSetArrayQuery(query, "user.fields", input["userFields"])
}

func twitterAppendSpaceFields(query url.Values, input map[string]any) {
	twitterSetArrayQuery(query, "space.fields", input["spaceFields"])
	twitterSetArrayQuery(query, "expansions", input["expansions"])
	twitterSetArrayQuery(query, "user.fields", input["userFields"])
}

func twitterAppendDmFields(query url.Values, input map[string]any) {
	twitterSetArrayQuery(query, "dm_event.fields", input["dmEventFields"])
	twitterSetArrayQuery(query, "expansions", input["expansions"])
	twitterSetArrayQuery(query, "media.fields", input["mediaFields"])
	twitterSetArrayQuery(query, "user.fields", input["userFields"])
	twitterSetArrayQuery(query, "tweet.fields", input["tweetFields"])
}

func twitterCreatePostBody(input map[string]any) (map[string]any, error) {
	body := map[string]any{}
	for field, name := range map[string]string{
		"text": "text", "cardUri": "card_uri", "quoteTweetId": "quote_tweet_id",
		"replySettings": "reply_settings", "directMessageDeepLink": "direct_message_deep_link",
	} {
		if text, ok := input[field].(string); ok && strings.TrimSpace(text) != "" {
			body[name] = strings.TrimSpace(text)
		}
	}
	for field, name := range map[string]string{"nullcast": "nullcast", "forSuperFollowersOnly": "for_super_followers_only"} {
		if flag, ok := input[field].(bool); ok {
			body[name] = flag
		}
	}
	if placeID := strings.TrimSpace(twitterOptionalText(input["geoPlaceId"])); placeID != "" {
		body["geo"] = map[string]any{"place_id": placeID}
	}
	mediaIDs := twitterStringArray(input["mediaMediaIds"])
	taggedUserIDs := twitterStringArray(input["mediaTaggedUserIds"])
	if len(mediaIDs) > 0 || len(taggedUserIDs) > 0 {
		media := map[string]any{}
		if len(mediaIDs) > 0 {
			media["media_ids"] = mediaIDs
		}
		if len(taggedUserIDs) > 0 {
			media["tagged_user_ids"] = taggedUserIDs
		}
		body["media"] = media
	}
	pollOptions := twitterStringArray(input["pollOptions"])
	if len(pollOptions) > 0 || input["pollDurationMinutes"] != nil || input["pollReplySettings"] != nil {
		poll := map[string]any{}
		if len(pollOptions) > 0 {
			poll["options"] = pollOptions
		}
		if minutes, ok := input["pollDurationMinutes"].(float64); ok {
			poll["duration_minutes"] = minutes
		}
		if settings := strings.TrimSpace(twitterOptionalText(input["pollReplySettings"])); settings != "" {
			poll["reply_settings"] = settings
		}
		body["poll"] = poll
	}
	replyID := strings.TrimSpace(twitterOptionalText(input["replyInReplyToTweetId"]))
	excludeIDs := twitterStringArray(input["replyExcludeReplyUserIds"])
	if replyID != "" || len(excludeIDs) > 0 {
		reply := map[string]any{}
		if replyID != "" {
			reply["in_reply_to_tweet_id"] = replyID
		}
		if len(excludeIDs) > 0 {
			reply["exclude_reply_user_ids"] = excludeIDs
		}
		body["reply"] = reply
	}

	return body, nil
}

func twitterDmMessageBody(input map[string]any) (map[string]any, error) {
	body := map[string]any{}
	if text, ok := input["text"].(string); ok && strings.TrimSpace(text) != "" {
		body["text"] = strings.TrimSpace(text)
	}
	attachmentIDs := twitterStringArray(input["attachmentMediaIds"])
	if len(attachmentIDs) > 0 {
		attachments := make([]any, 0, len(attachmentIDs))
		for _, mediaID := range attachmentIDs {
			attachments = append(attachments, map[string]any{"media_id": mediaID})
		}
		body["attachments"] = attachments
	}

	return body, nil
}

func twitterCreateDmConversationBody(input map[string]any) (map[string]any, error) {
	conversationType, err := twitterRequiredString(input["conversationType"], "conversationType")
	if err != nil {
		return nil, err
	}
	message, err := twitterDmMessageBody(input)
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"conversation_type": conversationType,
		"participant_ids":   twitterStringArray(input["participantIds"]),
		"message":           message,
	}, nil
}

func twitterList(value any) map[string]any {
	record, _ := value.(map[string]any)
	if record == nil {
		record = map[string]any{}
	}
	out := map[string]any{"id": twitterString(record["id"]), "name": twitterString(record["name"]), "raw": record}
	if record["description"] != nil {
		out["description"] = twitterRawString(record["description"])
	}
	if flag, ok := record["private"].(bool); ok {
		out["private"] = flag
	}
	for field, name := range map[string]string{"followerCount": "follower_count", "memberCount": "member_count"} {
		if record[name] != nil {
			out[field] = twitterNumber(record[name])
		}
	}
	for field, name := range map[string]string{"ownerId": "owner_id", "createdAt": "created_at"} {
		if record[name] != nil {
			out[field] = twitterRawString(record[name])
		}
	}

	return out
}

func twitterSingleListResult(payload map[string]any) map[string]any {
	out := map[string]any{"list": twitterList(payload["data"]), "raw": payload}
	if payload["includes"] != nil {
		out["includes"] = payload["includes"]
	}

	return out
}

func twitterListsResult(payload map[string]any) map[string]any {
	lists := []any{}
	if array, ok := payload["data"].([]any); ok {
		for _, item := range array {
			lists = append(lists, twitterList(item))
		}
	}
	out := map[string]any{"lists": lists}
	if payload["includes"] != nil {
		out["includes"] = payload["includes"]
	}
	if payload["meta"] != nil {
		out["meta"] = twitterPaginationMeta(payload["meta"])
	}

	return out
}

func twitterSpace(value any) map[string]any {
	record, _ := value.(map[string]any)
	if record == nil {
		record = map[string]any{}
	}
	out := map[string]any{"id": twitterString(record["id"]), "raw": record}
	for field, name := range map[string]string{
		"title": "title", "state": "state", "creatorId": "creator_id",
		"scheduledStart": "scheduled_start", "startedAt": "started_at", "endedAt": "ended_at",
	} {
		if record[name] != nil {
			out[field] = twitterRawString(record[name])
		}
	}
	for field, name := range map[string]string{"hostIds": "host_ids", "speakerIds": "speaker_ids", "topicIds": "topic_ids"} {
		if array, ok := record[name].([]any); ok {
			values := make([]any, 0, len(array))
			for _, item := range array {
				values = append(values, twitterString(item))
			}
			out[field] = values
		}
	}
	for field, name := range map[string]string{"participantCount": "participant_count", "subscriberCount": "subscriber_count"} {
		if record[name] != nil {
			out[field] = twitterNumber(record[name])
		}
	}
	if flag, ok := record["is_ticketed"].(bool); ok {
		out["isTicketed"] = flag
	}

	return out
}

func twitterSingleSpaceResult(payload map[string]any) map[string]any {
	out := map[string]any{"space": twitterSpace(payload["data"])}
	if payload["includes"] != nil {
		out["includes"] = payload["includes"]
	}

	return out
}

func twitterSpacesResult(payload map[string]any) map[string]any {
	spaces := []any{}
	if array, ok := payload["data"].([]any); ok {
		for _, item := range array {
			spaces = append(spaces, twitterSpace(item))
		}
	}
	out := map[string]any{"spaces": spaces}
	if payload["includes"] != nil {
		out["includes"] = payload["includes"]
	}
	if payload["meta"] != nil {
		out["meta"] = twitterPaginationMeta(payload["meta"])
	}

	return out
}

func twitterDmEvent(value any) map[string]any {
	record, _ := value.(map[string]any)
	if record == nil {
		record = map[string]any{}
	}
	out := map[string]any{"id": twitterString(record["id"]), "raw": record}
	eventType := record["event_type"]
	if eventType == nil {
		eventType = record["type"]
	}
	if eventType != nil {
		out["eventType"] = twitterRawString(eventType)
	}
	for field, name := range map[string]string{
		"dmConversationId": "dm_conversation_id", "senderId": "sender_id", "text": "text",
	} {
		if record[name] != nil {
			out[field] = twitterRawString(record[name])
		}
	}
	createdAt := record["created_at"]
	if createdAt == nil {
		createdAt = record["created_timestamp"]
	}
	if createdAt != nil {
		out["createdAt"] = twitterRawString(createdAt)
	}
	if array, ok := record["participant_ids"].([]any); ok {
		values := make([]any, 0, len(array))
		for _, item := range array {
			values = append(values, twitterString(item))
		}
		out["participantIds"] = values
	}
	if record["attachments"] != nil {
		out["attachments"] = twitterObjectValue(record["attachments"])
	}
	if record["referenced_tweets"] != nil {
		out["referencedTweets"] = twitterObjectValue(record["referenced_tweets"])
	}

	return out
}

func twitterSingleDmEventResult(payload map[string]any) map[string]any {
	out := map[string]any{"event": twitterDmEvent(payload["data"])}
	if payload["includes"] != nil {
		out["includes"] = payload["includes"]
	}

	return out
}

func twitterDmEventsResult(payload map[string]any) map[string]any {
	events := []any{}
	if array, ok := payload["data"].([]any); ok {
		for _, item := range array {
			events = append(events, twitterDmEvent(item))
		}
	}
	out := map[string]any{"events": events}
	if payload["includes"] != nil {
		out["includes"] = payload["includes"]
	}
	if payload["meta"] != nil {
		out["meta"] = twitterPaginationMeta(payload["meta"])
	}

	return out
}

func twitterDmMutationResult(payload map[string]any) map[string]any {
	data := twitterObjectValue(payload["data"])

	return map[string]any{
		"dmConversationId": twitterString(data["dm_conversation_id"]),
		"dmEventId":        twitterString(data["dm_event_id"]),
		"raw":              payload,
	}
}
