package productivity

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const cannyAPIBaseURL = "https://canny.io/api"

// cannyExecutor implements the Canny board, user, post and comment actions.
type cannyExecutor struct {
	client  *http.Client
	baseURL string
}

func NewCannyExecutor() *cannyExecutor {
	return &cannyExecutor{client: http.DefaultClient, baseURL: cannyAPIBaseURL}
}

func (e *cannyExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "canny.list_boards",
		"canny.retrieve_board",
		"canny.list_users",
		"canny.retrieve_user",
		"canny.create_or_update_user",
		"canny.list_posts",
		"canny.retrieve_post",
		"canny.create_post",
		"canny.update_post",
		"canny.list_comments",
		"canny.create_comment":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	_, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Canny", providers.APIKeyJSONBody("apiKey"))
	if err != nil {
		return nil, err
	}
	output, err := e.run(ctx, req, secret)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	return output, nil
}

func (e *cannyExecutor) run(ctx context.Context, req contract.ExecuteRequest, apiKey string) (any, error) {
	input := req.Input
	body := map[string]any{"apiKey": apiKey}

	switch req.ActionID {
	case "canny.list_boards":
		payload, err := e.request(ctx, "/v1/boards/list", body)
		if err != nil {
			return nil, err
		}
		record, err := cannyRecord(payload, "board list")
		if err != nil {
			return nil, err
		}
		boards, err := cannyArrayField(record["boards"], "boards")
		if err != nil {
			return nil, err
		}

		return map[string]any{"boards": boards}, nil

	case "canny.retrieve_board":
		boardID, err := providers.ProviderInputString(input, "boardID")
		if err != nil {
			return nil, err
		}
		body["id"] = boardID
		payload, err := e.request(ctx, "/v1/boards/retrieve", body)
		if err != nil {
			return nil, err
		}
		board, err := cannyRecord(payload, "board")
		if err != nil {
			return nil, err
		}

		return map[string]any{"board": board}, nil

	case "canny.list_users":
		if limit, ok, err := providers.ProviderOptionalInt(input, "limit"); err != nil {
			return nil, err
		} else if ok {
			body["limit"] = limit
		}
		cannySetString(body, input, "cursor", "cursor")
		payload, err := e.request(ctx, "/v2/users/list", body)
		if err != nil {
			return nil, err
		}
		record, err := cannyRecord(payload, "user list")
		if err != nil {
			return nil, err
		}
		users, err := cannyArrayField(record["users"], "users")
		if err != nil {
			return nil, err
		}
		output := map[string]any{"users": users, "hasNextPage": record["hasNextPage"] == true}
		if cursor, ok := record["cursor"].(string); ok {
			output["cursor"] = cursor
		}

		return output, nil

	case "canny.retrieve_user":
		if err := cannyExactlyOneIdentifier(input); err != nil {
			return nil, err
		}
		cannySetString(body, input, "id", "id")
		cannySetString(body, input, "userID", "userID")
		cannySetString(body, input, "email", "email")
		payload, err := e.request(ctx, "/v1/users/retrieve", body)
		if err != nil {
			return nil, err
		}
		user, err := cannyRecord(payload, "user")
		if err != nil {
			return nil, err
		}

		return map[string]any{"user": user}, nil

	case "canny.create_or_update_user":
		if err := cannyAtLeastOneIdentifier(input); err != nil {
			return nil, err
		}
		name, err := providers.ProviderInputString(input, "name")
		if err != nil {
			return nil, err
		}
		cannySetString(body, input, "id", "id")
		cannySetString(body, input, "userID", "userID")
		cannySetString(body, input, "email", "email")
		body["name"] = name
		cannySetString(body, input, "alias", "alias")
		cannySetString(body, input, "created", "created")
		cannySetString(body, input, "avatarURL", "avatarURL")
		if companies, ok := input["companies"].([]any); ok {
			body["companies"] = companies
		}
		if customFields, ok := input["customFields"].(map[string]any); ok {
			body["customFields"] = customFields
		}
		payload, err := e.request(ctx, "/v1/users/create_or_update", body)
		if err != nil {
			return nil, err
		}
		user, err := cannyRecord(payload, "created user")
		if err != nil {
			return nil, err
		}
		id, err := providers.ProviderInputString(user, "id")
		if err != nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "malformed canny created user payload")
		}

		return map[string]any{"user": map[string]any{"id": id}}, nil

	case "canny.list_posts":
		cannySetString(body, input, "boardID", "boardID")
		cannySetString(body, input, "authorID", "authorID")
		cannySetString(body, input, "companyID", "companyID")
		cannySetString(body, input, "search", "search")
		cannySetString(body, input, "sort", "sort")
		cannySetString(body, input, "status", "status")
		if tagIDs := cannyStringList(input["tagIDs"]); len(tagIDs) > 0 {
			body["tagIDs"] = tagIDs
		}
		if limit, ok, err := providers.ProviderOptionalInt(input, "limit"); err != nil {
			return nil, err
		} else if ok {
			body["limit"] = limit
		}
		if skip, ok, err := providers.ProviderOptionalInt(input, "skip"); err != nil {
			return nil, err
		} else if ok {
			body["skip"] = skip
		}
		payload, err := e.request(ctx, "/v1/posts/list", body)
		if err != nil {
			return nil, err
		}
		record, err := cannyRecord(payload, "post list")
		if err != nil {
			return nil, err
		}
		posts, err := cannyArrayField(record["posts"], "posts")
		if err != nil {
			return nil, err
		}

		return map[string]any{"posts": posts, "hasMore": record["hasMore"] == true}, nil

	case "canny.retrieve_post":
		postID, err := providers.ProviderInputString(input, "postID")
		if err != nil {
			return nil, err
		}
		body["id"] = postID
		payload, err := e.request(ctx, "/v1/posts/retrieve", body)
		if err != nil {
			return nil, err
		}
		post, err := cannyRecord(payload, "post")
		if err != nil {
			return nil, err
		}

		return map[string]any{"post": post}, nil

	case "canny.create_post":
		boardID, err := providers.ProviderInputString(input, "boardID")
		if err != nil {
			return nil, err
		}
		title, err := providers.ProviderInputString(input, "title")
		if err != nil {
			return nil, err
		}
		details, err := providers.ProviderInputString(input, "details")
		if err != nil {
			return nil, err
		}
		authorID, err := providers.ProviderInputString(input, "authorID")
		if err != nil {
			return nil, err
		}
		body["boardID"] = boardID
		body["title"] = title
		body["details"] = details
		body["authorID"] = authorID
		for _, field := range []string{"byID", "ownerID", "categoryID", "createdAt", "eta"} {
			cannySetString(body, input, field, field)
		}
		if etaPublic, ok := input["etaPublic"].(bool); ok {
			body["etaPublic"] = etaPublic
		}
		if imageURLs := cannyStringList(input["imageURLs"]); len(imageURLs) > 0 {
			body["imageURLs"] = imageURLs
		}
		if customFields, ok := input["customFields"].(map[string]any); ok {
			body["customFields"] = customFields
		}
		payload, err := e.request(ctx, "/v1/posts/create", body)
		if err != nil {
			return nil, err
		}
		record, err := cannyRecord(payload, "created post")
		if err != nil {
			return nil, err
		}
		id, err := providers.ProviderInputString(record, "id")
		if err != nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "malformed canny created post payload")
		}
		post := map[string]any{"id": id}
		if url, ok := record["url"].(string); ok {
			post["url"] = url
		}

		return map[string]any{"post": post}, nil

	case "canny.update_post":
		if !cannyHasMutablePostField(input) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "At least one mutable field is required.")
		}
		postID, err := providers.ProviderInputString(input, "postID")
		if err != nil {
			return nil, err
		}
		body["postID"] = postID
		for _, field := range []string{"title", "details", "eta"} {
			cannySetString(body, input, field, field)
		}
		if etaPublic, ok := input["etaPublic"].(bool); ok {
			body["etaPublic"] = etaPublic
		}
		if imageURLs := cannyStringList(input["imageURLs"]); len(imageURLs) > 0 {
			body["imageURLs"] = imageURLs
		}
		if customFields, ok := input["customFields"].(map[string]any); ok {
			body["customFields"] = customFields
		}
		payload, err := e.request(ctx, "/v1/posts/update", body)
		if err != nil {
			return nil, err
		}
		if text, ok := payload.(string); ok && text == "success" {
			return map[string]any{"success": true}, nil
		}
		record, err := cannyRecord(payload, "updated post")
		if err != nil {
			return nil, err
		}

		return map[string]any{"success": record["success"] == true}, nil

	case "canny.list_comments":
		cannySetString(body, input, "postID", "postID")
		cannySetString(body, input, "boardID", "boardID")
		cannySetString(body, input, "authorID", "authorID")
		cannySetString(body, input, "companyID", "companyID")
		if limit, ok, err := providers.ProviderOptionalInt(input, "limit"); err != nil {
			return nil, err
		} else if ok {
			body["limit"] = limit
		}
		if skip, ok, err := providers.ProviderOptionalInt(input, "skip"); err != nil {
			return nil, err
		} else if ok {
			body["skip"] = skip
		}
		payload, err := e.request(ctx, "/v1/comments/list", body)
		if err != nil {
			return nil, err
		}
		record, err := cannyRecord(payload, "comment list")
		if err != nil {
			return nil, err
		}
		comments, err := cannyArrayField(record["comments"], "comments")
		if err != nil {
			return nil, err
		}

		return map[string]any{"comments": comments, "hasMore": record["hasMore"] == true}, nil

	default: // canny.create_comment
		value := strings.TrimSpace(providers.ProviderOptionalString(input, "value"))
		imageURLs := cannyStringList(input["imageURLs"])
		if value == "" && len(imageURLs) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Either value or imageURLs is required.")
		}
		postID, err := providers.ProviderInputString(input, "postID")
		if err != nil {
			return nil, err
		}
		authorID, err := providers.ProviderInputString(input, "authorID")
		if err != nil {
			return nil, err
		}
		body["postID"] = postID
		body["authorID"] = authorID
		cannySetString(body, input, "value", "value")
		cannySetString(body, input, "parentID", "parentID")
		cannySetString(body, input, "createdAt", "createdAt")
		if internal, ok := input["internal"].(bool); ok {
			body["internal"] = internal
		}
		if len(imageURLs) > 0 {
			body["imageURLs"] = imageURLs
		}
		if shouldNotifyVoters, ok := input["shouldNotifyVoters"].(bool); ok {
			body["shouldNotifyVoters"] = shouldNotifyVoters
		}
		payload, err := e.request(ctx, "/v1/comments/create", body)
		if err != nil {
			return nil, err
		}
		record, err := cannyRecord(payload, "created comment")
		if err != nil {
			return nil, err
		}
		id, err := providers.ProviderInputString(record, "id")
		if err != nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "malformed canny created comment payload")
		}

		return map[string]any{"comment": map[string]any{"id": id}}, nil
	}
}

func (e *cannyExecutor) request(ctx context.Context, path string, body map[string]any) (any, error) {
	base := e.baseURL
	if strings.TrimSpace(base) == "" {
		base = cannyAPIBaseURL
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     strings.TrimRight(base, "/") + path,
		Body:    body,
		Headers: map[string]string{"content-type": "application/json"},
	})
	if err != nil {
		return nil, err
	}
	payload := cannyPayload(raw)
	if status < 200 || status >= 300 {
		message := cannyErrorMessage(payload)
		if message == "" {
			message = "canny request failed with status " + strconv.Itoa(status)
		}

		return nil, providers.ProviderStatusError(status, message)
	}

	return payload, nil
}

func cannyPayload(raw []byte) any {
	text := bytes.TrimSpace(raw)
	if len(text) == 0 {
		return nil
	}
	var payload any
	if err := json.Unmarshal(text, &payload); err != nil {
		return string(text)
	}

	return payload
}

func cannyErrorMessage(payload any) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return text
	}
	object, _ := payload.(map[string]any)
	for _, key := range []string{"error", "message"} {
		if text, ok := object[key].(string); ok && strings.TrimSpace(text) != "" {
			return text
		}
	}

	return ""
}

func cannyRecord(payload any, subject string) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "malformed canny %s payload", subject)
	}

	return record, nil
}

func cannyArrayField(value any, fieldName string) ([]any, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "malformed canny payload: %s", fieldName)
	}

	return items, nil
}

func cannyStringList(value any) []string {
	items, _ := value.([]any)
	result := make([]string, 0, len(items))
	for _, item := range items {
		text, ok := item.(string)
		if !ok {
			continue
		}
		if trimmed := strings.TrimSpace(text); trimmed != "" {
			result = append(result, text)
		}
	}

	return result
}

func cannySetString(body map[string]any, input map[string]any, field, name string) {
	if value := strings.TrimSpace(providers.ProviderOptionalString(input, field)); value != "" {
		body[name] = value
	}
}

func cannyIdentifierCount(input map[string]any) int {
	count := 0
	for _, field := range []string{"id", "userID", "email"} {
		if strings.TrimSpace(providers.ProviderOptionalString(input, field)) != "" {
			count++
		}
	}

	return count
}

func cannyExactlyOneIdentifier(input map[string]any) error {
	if cannyIdentifierCount(input) != 1 {
		return contract.Errorf(contract.ErrInvalidInput, "Exactly one of id, userID, or email is required.")
	}

	return nil
}

func cannyAtLeastOneIdentifier(input map[string]any) error {
	if cannyIdentifierCount(input) < 1 {
		return contract.Errorf(contract.ErrInvalidInput, "At least one of id, userID, or email is required.")
	}

	return nil
}

func cannyHasMutablePostField(input map[string]any) bool {
	for _, field := range []string{"title", "details", "eta", "etaPublic", "imageURLs", "customFields"} {
		if input[field] != nil {
			return true
		}
	}

	return false
}
