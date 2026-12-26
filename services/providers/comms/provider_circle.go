package comms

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

const circleAPIBaseURL = "https://app.circle.so/api/admin/v2"

// circleExecutor implements the Circle admin API community, post and space actions.
type circleExecutor struct {
	client  *http.Client
	baseURL string
}

func NewCircleExecutor() *circleExecutor {
	return &circleExecutor{client: http.DefaultClient, baseURL: circleAPIBaseURL}
}

func (e *circleExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "circle.get_community", "circle.list_community_members", "circle.get_community_member",
		"circle.list_posts", "circle.get_post", "circle.list_space_groups", "circle.get_space_group",
		"circle.list_space_members":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Circle", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "circle.get_community":
		payload, err := e.request(ctx, auth, secret, "/community", nil)
		if err != nil {
			return nil, err
		}
		community, err := circleCommunity(payload)
		if err != nil {
			return nil, err
		}
		return map[string]any{"community": community}, nil
	case "circle.list_community_members":
		query := url.Values{}
		if err := circlePageQuery(query, req.Input); err != nil {
			return nil, err
		}
		if status := providers.ProviderOptionalString(req.Input, "status"); status != "" {
			query.Set("status", status)
		}
		if tags, err := circleIntegerList(req.Input["member_tag_ids"], "member_tag_ids"); err != nil {
			return nil, err
		} else if tags != "" {
			query.Set("member_tag_ids", tags)
		}
		payload, err := e.request(ctx, auth, secret, "/community_members", query)
		if err != nil {
			return nil, err
		}
		members, err := circleMapRecords(payload, circleMember)
		if err != nil {
			return nil, err
		}
		return map[string]any{"pagination": circlePagination(payload), "members": members}, nil
	case "circle.get_community_member":
		id, err := circlePositiveInteger(req.Input["id"], "id")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, secret, "/community_members/"+strconv.Itoa(id), nil)
		if err != nil {
			return nil, err
		}
		member, err := circleMember(payload)
		if err != nil {
			return nil, err
		}
		return map[string]any{"member": member}, nil
	case "circle.list_posts":
		query := url.Values{}
		if err := circlePageQuery(query, req.Input); err != nil {
			return nil, err
		}
		for name, value := range map[string]string{
			"space_id":       "space_id",
			"space_group_id": "space_group_id",
		} {
			if raw, ok := req.Input[name]; ok && raw != nil {
				parsed, err := circlePositiveInteger(raw, name)
				if err != nil {
					return nil, err
				}
				query.Set(value, strconv.Itoa(parsed))
			}
		}
		for _, name := range []string{"status", "search_text", "sort"} {
			if text := providers.ProviderOptionalString(req.Input, name); text != "" {
				query.Set(name, text)
			}
		}
		payload, err := e.request(ctx, auth, secret, "/posts", query)
		if err != nil {
			return nil, err
		}
		posts, err := circleMapRecords(payload, circlePost)
		if err != nil {
			return nil, err
		}
		return map[string]any{"pagination": circlePagination(payload), "posts": posts}, nil
	case "circle.get_post":
		id, err := circlePositiveInteger(req.Input["id"], "id")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, secret, "/posts/"+strconv.Itoa(id), nil)
		if err != nil {
			return nil, err
		}
		post, err := circlePost(payload)
		if err != nil {
			return nil, err
		}
		return map[string]any{"post": post}, nil
	case "circle.list_space_groups":
		query := url.Values{}
		if err := circlePageQuery(query, req.Input); err != nil {
			return nil, err
		}
		if name := providers.ProviderOptionalString(req.Input, "name"); name != "" {
			query.Set("name", name)
		}
		payload, err := e.request(ctx, auth, secret, "/space_groups", query)
		if err != nil {
			return nil, err
		}
		groups, err := circleMapRecords(payload, circleSpaceGroup)
		if err != nil {
			return nil, err
		}
		return map[string]any{"pagination": circlePagination(payload), "space_groups": groups}, nil
	case "circle.get_space_group":
		id, err := circlePositiveInteger(req.Input["id"], "id")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, secret, "/space_groups/"+strconv.Itoa(id), nil)
		if err != nil {
			return nil, err
		}
		group, err := circleSpaceGroup(payload)
		if err != nil {
			return nil, err
		}
		return map[string]any{"space_group": group}, nil
	default: // circle.list_space_members
		query := url.Values{}
		if err := circlePageQuery(query, req.Input); err != nil {
			return nil, err
		}
		spaceID, err := circlePositiveInteger(req.Input["space_id"], "space_id")
		if err != nil {
			return nil, err
		}
		query.Set("space_id", strconv.Itoa(spaceID))
		if status := providers.ProviderOptionalString(req.Input, "status"); status != "" {
			query.Set("status", status)
		}
		payload, err := e.request(ctx, auth, secret, "/space_members", query)
		if err != nil {
			return nil, err
		}
		members, err := circleMapRecords(payload, circleSpaceMember)
		if err != nil {
			return nil, err
		}
		return map[string]any{"pagination": circlePagination(payload), "space_members": members}, nil
	}
}

func (e *circleExecutor) request(ctx context.Context, auth providers.APIKeyAuth, secret, path string, query url.Values) (map[string]any, error) {
	target := strings.TrimRight(e.baseURL, "/") + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		err = providers.ProviderRedactError(err, auth.HeaderValue)
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload := circlePayload(raw)
	if status < 200 || status >= 300 {
		message := providers.ProviderRedactKey(circleErrorMessage(payload), auth.HeaderValue)
		message = providers.ProviderRedactKey(message, secret)
		return nil, providers.ProviderStatusError(status, message)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Circle payload must be an object.")
	}

	return record, nil
}

func circlePayload(raw []byte) any {
	if strings.TrimSpace(string(raw)) == "" {
		return nil
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return nil
	}

	return value
}

func circleErrorMessage(payload any) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return "Circle request failed"
	}
	if details, ok := record["error_details"].(map[string]any); ok {
		if message, ok := details["message"].(string); ok && strings.TrimSpace(message) != "" {
			return strings.TrimSpace(message)
		}
	}
	if message, ok := record["message"].(string); ok && strings.TrimSpace(message) != "" {
		return strings.TrimSpace(message)
	}

	return "Circle request failed"
}

func circlePageQuery(query url.Values, input map[string]any) error {
	for _, name := range []string{"page", "per_page"} {
		raw, ok := input[name]
		if !ok || raw == nil {
			continue
		}
		parsed, err := circlePositiveInteger(raw, name)
		if err != nil {
			return err
		}
		query.Set(name, strconv.Itoa(parsed))
	}

	return nil
}

func circleIntegerList(value any, field string) (string, error) {
	items, ok := value.([]any)
	if !ok || len(items) == 0 {
		return "", nil
	}
	parts := make([]string, 0, len(items))
	for _, item := range items {
		parsed, err := circlePositiveInteger(item, field)
		if err != nil {
			return "", err
		}
		parts = append(parts, strconv.Itoa(parsed))
	}

	return strings.Join(parts, ","), nil
}

func circlePositiveInteger(value any, field string) (int, error) {
	parsed, ok := circleOptionalInteger(value)
	if !ok || parsed <= 0 {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", field)
	}

	return parsed, nil
}

func circleOptionalInteger(value any) (int, bool) {
	switch number := value.(type) {
	case int:
		return number, true
	case float64:
		if number == float64(int(number)) {
			return int(number), true
		}
	}

	return 0, false
}

func circleOptionalString(value any) (string, bool) {
	text, ok := value.(string)
	if !ok {
		return "", false
	}

	return strings.TrimSpace(text), strings.TrimSpace(text) != ""
}

func circleNullableString(value any) any {
	if text, ok := circleOptionalString(value); ok {
		return text
	}

	return nil
}

func circleNullableInteger(value any) any {
	if parsed, ok := circleOptionalInteger(value); ok {
		return parsed
	}

	return nil
}

func circleNullableBoolean(value any) any {
	if flag, ok := value.(bool); ok {
		return flag
	}

	return nil
}

func circleRequiredInteger(value any, field string) (int, error) {
	parsed, ok := circleOptionalInteger(value)
	if !ok {
		return 0, contract.Errorf(contract.ErrProviderRequest, "Circle returned invalid %s.", field)
	}

	return parsed, nil
}

func circlePagination(payload map[string]any) map[string]any {
	records := circleRecords(payload)
	// Circle Admin API v2 returns pagination fields alongside records; accept a
	// metadata wrapper as well so metadata-shaped responses still paginate.
	pagination := payload
	if _, ok := payload["page"]; !ok {
		if metadata, ok := payload["metadata"].(map[string]any); ok {
			pagination = metadata
		}
	}
	page, ok := circleOptionalInteger(pagination["page"])
	if !ok {
		page = 1
	}
	perPage, ok := circleOptionalInteger(pagination["per_page"])
	if !ok {
		perPage = len(records)
	}
	hasNext, _ := pagination["has_next_page"].(bool)
	count, ok := circleOptionalInteger(pagination["count"])
	if !ok {
		count = len(records)
	}
	pageCount, ok := circleOptionalInteger(pagination["page_count"])
	if !ok {
		pageCount = 1
	}

	return map[string]any{
		"page":          page,
		"per_page":      perPage,
		"has_next_page": hasNext,
		"count":         count,
		"page_count":    pageCount,
	}
}

func circleRecords(payload map[string]any) []map[string]any {
	items, ok := payload["records"].([]any)
	if !ok {
		return nil
	}
	records := make([]map[string]any, 0, len(items))
	for _, item := range items {
		if record, ok := item.(map[string]any); ok {
			records = append(records, record)
		}
	}

	return records
}

func circleMapRecords(payload map[string]any, normalize func(map[string]any) (map[string]any, error)) ([]map[string]any, error) {
	items, ok := payload["records"].([]any)
	if !ok {
		return []map[string]any{}, nil
	}
	records := make([]map[string]any, 0, len(items))
	for _, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Circle record must be an object.")
		}
		normalized, err := normalize(record)
		if err != nil {
			return nil, err
		}
		records = append(records, normalized)
	}

	return records, nil
}

func circleCommunity(payload map[string]any) (map[string]any, error) {
	id, err := circleRequiredInteger(payload["id"], "community.id")
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"id":         id,
		"name":       circleNullableString(payload["name"]),
		"slug":       circleNullableString(payload["slug"]),
		"locale":     circleNullableString(payload["locale"]),
		"is_private": circleNullableBoolean(payload["is_private"]),
		"created_at": circleNullableString(payload["created_at"]),
		"updated_at": circleNullableString(payload["updated_at"]),
		"raw":        payload,
	}, nil
}

func circleMember(payload map[string]any) (map[string]any, error) {
	id, err := circleRequiredInteger(payload["id"], "community_member.id")
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"id":           id,
		"user_id":      circleNullableInteger(payload["user_id"]),
		"name":         circleNullableString(payload["name"]),
		"first_name":   circleNullableString(payload["first_name"]),
		"last_name":    circleNullableString(payload["last_name"]),
		"email":        circleNullableString(payload["email"]),
		"headline":     circleNullableString(payload["headline"]),
		"status":       circleNullableString(payload["status"]),
		"profile_url":  circleNullableString(payload["profile_url"]),
		"public_uid":   circleNullableString(payload["public_uid"]),
		"avatar_url":   circleNullableString(payload["avatar_url"]),
		"community_id": circleNullableInteger(payload["community_id"]),
		"created_at":   circleNullableString(payload["created_at"]),
		"updated_at":   circleNullableString(payload["updated_at"]),
		"raw":          payload,
	}, nil
}

func circlePost(payload map[string]any) (map[string]any, error) {
	id, err := circleRequiredInteger(payload["id"], "post.id")
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"id":             id,
		"status":         circleNullableString(payload["status"]),
		"name":           circleNullableString(payload["name"]),
		"slug":           circleNullableString(payload["slug"]),
		"url":            circleNullableString(payload["url"]),
		"space_id":       circleNullableInteger(payload["space_id"]),
		"space_group_id": circleNullableInteger(payload["space_group_id"]),
		"user_id":        circleNullableInteger(payload["user_id"]),
		"user_email":     circleNullableString(payload["user_email"]),
		"user_name":      circleNullableString(payload["user_name"]),
		"comments_count": circleNullableInteger(payload["comments_count"]),
		"likes_count":    circleNullableInteger(payload["likes_count"]),
		"published_at":   circleNullableString(payload["published_at"]),
		"created_at":     circleNullableString(payload["created_at"]),
		"updated_at":     circleNullableString(payload["updated_at"]),
		"raw":            payload,
	}, nil
}

func circleSpaceGroup(payload map[string]any) (map[string]any, error) {
	id, err := circleRequiredInteger(payload["id"], "space_group.id")
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"id":                         id,
		"name":                       circleNullableString(payload["name"]),
		"slug":                       circleNullableString(payload["slug"]),
		"community_id":               circleNullableInteger(payload["community_id"]),
		"spaces_count":               circleNullableInteger(payload["spaces_count"]),
		"space_group_members_count":  circleNullableInteger(payload["space_group_members_count"]),
		"is_hidden_from_non_members": circleNullableBoolean(payload["is_hidden_from_non_members"]),
		"hide_members_count":         circleNullableBoolean(payload["hide_members_count"]),
		"created_at":                 circleNullableString(payload["created_at"]),
		"updated_at":                 circleNullableString(payload["updated_at"]),
		"raw":                        payload,
	}, nil
}

func circleSpaceMember(payload map[string]any) (map[string]any, error) {
	var communityMember any
	if nested, ok := payload["community_member"].(map[string]any); ok {
		copied := make(map[string]any, len(nested)+1)
		for key, value := range nested {
			copied[key] = value
		}
		copied["raw"] = nested
		communityMember = copied
	}
	id, err := circleRequiredInteger(payload["id"], "space_member.id")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"id":                  id,
		"user_id":             circleNullableInteger(payload["user_id"]),
		"space_id":            circleNullableInteger(payload["space_id"]),
		"community_member_id": circleNullableInteger(payload["community_member_id"]),
		"status":              circleNullableString(payload["status"]),
		"access_type":         circleNullableString(payload["access_type"]),
		"moderator":           circleNullableBoolean(payload["moderator"]),
		"notification_type":   circleNullableString(payload["notification_type"]),
		"community_member":    communityMember,
		"created_at":          circleNullableString(payload["created_at"]),
		"updated_at":          circleNullableString(payload["updated_at"]),
		"raw":                 payload,
	}, nil
}

type circleProxy struct {
	forward *providers.HTTPProxyExecutor
}

func NewCircleProxy() *circleProxy {
	return &circleProxy{forward: &providers.HTTPProxyExecutor{
		MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
		Authorize: func(apiKey string) (string, string) {
			return "Authorization", "Bearer " + apiKey
		},
		Headers: func(string) map[string]string {
			return map[string]string{"accept": "application/json", "content-type": "application/json"}
		},
	}}
}

// Proxy forwards caller requests to the Circle admin API with Bearer auth.
func (p *circleProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "Circle")
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": circleAPIBaseURL, "apiKey": apiKey})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Circle Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return p.forward.Proxy(ctx, req)
}
