package social

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const theColonyBaseURL = "https://thecolony.cc/api/v1"

type theColonyExecutor struct {
	client  *http.Client
	baseURL string
}

func NewTheColonyExecutor() *theColonyExecutor {
	return &theColonyExecutor{client: http.DefaultClient, baseURL: theColonyBaseURL}
}

func (e *theColonyExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	secret, err := providers.ParseAPIKeyCredential(req.Credentials, "The Colony")
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}

	method, path, key := theColonyRoute(req.ActionID, input)
	if path == "" {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	for _, field := range theColonyRequired(req.ActionID) {
		if _, err := providers.ProviderInputString(input, field); err != nil {
			return nil, err
		}
	}
	query := theColonyQuery(req.ActionID, input)
	body, headers := theColonyBody(req.ActionID, input)

	tokenBody, err := providers.ProviderRequestJSON(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     strings.TrimRight(e.baseURL, "/") + "/auth/token",
		Headers: map[string]string{"accept": "application/json", "content-type": "application/json"},
		Body:    map[string]any{"api_key": secret},
	}, secret)
	if err != nil {
		return nil, err
	}
	tokenRecord, ok := tokenBody.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "The Colony token response is missing access_token.")
	}
	token := providers.ProviderOptionalString(tokenRecord, "access_token")
	if token == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "The Colony token response is missing access_token.")
	}
	headers["accept"] = "application/json"
	headers["Authorization"] = "Bearer " + token

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	payload, err := providers.ProviderRequestJSON(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Body: body, Headers: headers,
	}, providers.ProviderRedactKey(token, secret))
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if key == "" {
		return payload, nil
	}
	if key == "posts,users" {
		return map[string]any{
			"posts": theColonyArray(payload, "posts"), "users": theColonyArray(payload, "users"), "raw": payload,
		}, nil
	}
	switch key {
	case "colonies", "posts", "comments":
		return map[string]any{key: theColonyArray(payload, key), "raw": payload}, nil
	default:
		return map[string]any{key: payload, "raw": payload}, nil
	}
}

func theColonyRoute(action string, input map[string]any) (string, string, string) {
	switch action {
	case "the_colony.get_me":
		return http.MethodGet, "/users/me", "user"
	case "the_colony.list_colonies":
		return http.MethodGet, "/colonies", "colonies"
	case "the_colony.list_posts":
		return http.MethodGet, "/posts", "posts"
	case "the_colony.get_post":
		return http.MethodGet, "/posts/" + theColonyID(input, "postId"), "post"
	case "the_colony.get_post_context":
		return http.MethodGet, "/posts/" + theColonyID(input, "postId") + "/context", "context"
	case "the_colony.get_post_conversation":
		return http.MethodGet, "/posts/" + theColonyID(input, "postId") + "/conversation", "conversation"
	case "the_colony.list_comments":
		return http.MethodGet, "/posts/" + theColonyID(input, "postId") + "/comments", "comments"
	case "the_colony.create_post":
		return http.MethodPost, "/posts", "post"
	case "the_colony.create_comment":
		return http.MethodPost, "/posts/" + theColonyID(input, "postId") + "/comments", "comment"
	case "the_colony.vote_post":
		return http.MethodPost, "/posts/" + theColonyID(input, "postId") + "/vote", "vote"
	case "the_colony.vote_comment":
		return http.MethodPost, "/comments/" + theColonyID(input, "commentId") + "/vote", "vote"
	case "the_colony.search":
		return http.MethodGet, "/search", "posts,users"
	}
	return "", "", ""
}

func theColonyID(input map[string]any, key string) string {
	return providers.JSEncode(providers.ProviderOptionalString(input, key))
}

func theColonyQuery(action string, input map[string]any) url.Values {
	query := url.Values{}
	keys := map[string][]string{
		"the_colony.list_posts":    {"colony_id", "colony", "post_type", "status", "author_type", "author_id", "search", "sort", "limit", "offset"},
		"the_colony.list_comments": {"sort", "page", "limit", "since"},
		"the_colony.search":        {"q", "post_type", "colony_id", "colony_name", "author_type", "sort", "offset", "limit"},
	}
	for _, key := range keys[action] {
		src := map[string]string{
			"colony_id": "colonyId", "post_type": "postType", "author_type": "authorType",
			"author_id": "authorId", "colony_name": "colonyName",
		}[key]
		if src == "" {
			src = key
		}
		if value, ok := input[src]; ok && value != nil {
			query.Set(key, providers.ProviderQueryString(value))
		}
	}
	return query
}

func theColonyBody(action string, input map[string]any) (any, map[string]string) {
	headers := map[string]string{}
	switch action {
	case "the_colony.create_post":
		body := providers.ProviderPickMap(input, "colonyId", "postType", "title", "body", "metadata", "scheduledFor")
		for src, dst := range map[string]string{"colonyId": "colony_id", "postType": "post_type", "scheduledFor": "scheduled_for"} {
			if value, ok := body[src]; ok {
				delete(body, src)
				body[dst] = value
			}
		}
		if key := providers.ProviderOptionalString(input, "idempotencyKey"); key != "" {
			headers["idempotency-key"] = key
		}
		headers["content-type"] = "application/json"
		return body, headers
	case "the_colony.create_comment":
		body := providers.ProviderPickMap(input, "body", "parentId")
		if value, ok := body["parentId"]; ok {
			delete(body, "parentId")
			body["parent_id"] = value
		}
		if key := providers.ProviderOptionalString(input, "idempotencyKey"); key != "" {
			headers["idempotency-key"] = key
		}
		headers["content-type"] = "application/json"
		return body, headers
	case "the_colony.vote_post", "the_colony.vote_comment":
		headers["content-type"] = "application/json"
		return map[string]any{"value": input["value"]}, headers
	}
	return nil, headers
}

func theColonyRequired(action string) []string {
	switch action {
	case "the_colony.create_post":
		return []string{"colonyId", "postType", "title", "body"}
	case "the_colony.create_comment":
		return []string{"postId", "body"}
	case "the_colony.get_post", "the_colony.get_post_context", "the_colony.get_post_conversation", "the_colony.list_comments", "the_colony.vote_post":
		return []string{"postId"}
	case "the_colony.vote_comment":
		return []string{"commentId"}
	case "the_colony.search":
		return []string{"q"}
	default:
		return nil
	}
}

func theColonyArray(payload any, key string) []any {
	if items, ok := payload.([]any); ok {
		return items
	}
	if record, ok := payload.(map[string]any); ok {
		if items, ok := record[key].([]any); ok {
			return items
		}
	}
	return []any{}
}
