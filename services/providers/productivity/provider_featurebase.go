package productivity

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const featurebaseDefaultBaseURL = "https://do.featurebase.app"

type featurebaseExecutor struct {
	client  *http.Client
	baseURL string
}

func NewFeaturebaseExecutor() *featurebaseExecutor {
	return &featurebaseExecutor{client: http.DefaultClient, baseURL: featurebaseDefaultBaseURL}
}

func (e *featurebaseExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Featurebase", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	method := http.MethodGet
	path := ""
	query := url.Values{}
	var body map[string]any
	mode := ""

	switch req.ActionID {
	case "featurebase.list_boards":
		path, mode = "/v2/boards", "list"
	case "featurebase.get_board":
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		path, mode = "/v2/boards/"+providers.JSEncode(id), "object"
	case "featurebase.list_posts", "featurebase.list_contacts":
		mode = "list"
		if req.ActionID == "featurebase.list_posts" {
			path = "/v2/posts"
			for _, key := range []string{"cursor", "boardId", "statusId", "q", "sortBy"} {
				if value := providers.ProviderOptionalString(req.Input, key); value != "" {
					query.Set(key, value)
				}
			}
			if tags, ok := req.Input["tags"].([]any); ok {
				values := make([]string, 0, len(tags))
				for _, item := range tags {
					if tag, ok := item.(string); ok && tag != "" {
						values = append(values, tag)
					}
				}
				if len(values) > 0 {
					query.Set("tags", strings.Join(values, ","))
				}
			}
			if value, ok := req.Input["inReview"]; ok && value != nil {
				flag, isBool := value.(bool)
				if !isBool {
					return nil, contract.Errorf(contract.ErrInvalidInput, "inReview must be a boolean.")
				}
				query.Set("inReview", strconv.FormatBool(flag))
			}
		} else {
			path = "/v2/contacts"
			for _, key := range []string{"cursor", "contactType"} {
				if value := providers.ProviderOptionalString(req.Input, key); value != "" {
					query.Set(key, value)
				}
			}
		}
		limit, ok, err := providers.ProviderOptionalInt(req.Input, "limit")
		if err != nil {
			return nil, err
		}
		if ok {
			query.Set("limit", strconv.Itoa(limit))
		}
	case "featurebase.create_post", "featurebase.update_post":
		method = http.MethodPost
		mode = "object"
		path = "/v2/posts"
		if req.ActionID == "featurebase.update_post" {
			id, err := providers.ProviderInputString(req.Input, "id")
			if err != nil {
				return nil, err
			}
			method = http.MethodPatch
			path += "/" + providers.JSEncode(id)
		}
		body = featurebaseCopyFields(req.Input, []string{
			"title", "boardId", "content", "tags", "statusId", "commentsEnabled",
			"inReview", "customFields", "eta", "assigneeId", "visibility", "author",
			"createdAt", "sendStatusUpdateEmail",
		})
		if req.ActionID == "featurebase.create_post" {
			if _, ok := body["title"].(string); !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "title must be a non-empty string.")
			}
		}
	case "featurebase.get_post":
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		path, mode = "/v2/posts/"+providers.JSEncode(id), "object"
	case "featurebase.delete_post":
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		method, path, mode = http.MethodDelete, "/v2/posts/"+providers.JSEncode(id), "delete"
	case "featurebase.upsert_contact":
		method, path, mode = http.MethodPost, "/v2/contacts", "object"
		body = featurebaseCopyFields(req.Input, []string{
			"email", "userId", "name", "profilePicture", "companies", "customFields",
			"subscribedToChangelog", "locale", "phone", "roles", "userHash", "createdAt",
		})
		if providers.ProviderOptionalString(body, "email") == "" && providers.ProviderOptionalString(body, "userId") == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "featurebase contact upsert requires email or userId.")
		}
	case "featurebase.get_contact":
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		path, mode = "/v2/contacts/"+providers.JSEncode(id), "object"
	case "featurebase.delete_contact":
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		method, path, mode = http.MethodDelete, "/v2/contacts/"+providers.JSEncode(id), "delete"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	call := providers.ProviderCall{
		Method:  method,
		URL:     target,
		Headers: map[string]string{"Authorization": auth.HeaderValue},
	}
	if len(body) > 0 {
		call.Body = body
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(featurebaseErrorMessage(value), secret))
	}
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Featurebase returned a non-object JSON response.")
	}

	switch mode {
	case "list":
		data := []any{}
		if items, ok := record["data"].([]any); ok {
			data = items
		}
		nextCursor := record["nextCursor"]
		if nextCursor == nil {
			nextCursor = ""
		}
		object := record["object"]
		if object == nil {
			object = "list"
		}
		return map[string]any{"object": object, "data": data, "nextCursor": nextCursor}, nil
	case "delete":
		id, _ := record["id"].(string)
		object := record["object"]
		if object == nil {
			object = "deleted"
		}
		return map[string]any{"id": id, "object": object, "deleted": record["deleted"] == true}, nil
	default:
		return map[string]any{"object": record}, nil
	}
}

func featurebaseCopyFields(input map[string]any, fields []string) map[string]any {
	body := map[string]any{}
	for _, key := range fields {
		if value, ok := input[key]; ok && value != nil {
			body[key] = value
		}
	}

	return body
}

func featurebaseErrorMessage(value any) string {
	record, ok := value.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"message", "error"} {
		if message, ok := record[key].(string); ok && message != "" {
			return message
		}
	}
	if errors, ok := record["errors"].([]any); ok {
		for _, item := range errors {
			if errRecord, ok := item.(map[string]any); ok {
				if message, ok := errRecord["message"].(string); ok && message != "" {
					return message
				}
			}
		}
	}

	return ""
}
