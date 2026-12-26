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

const mattermostAPIPathPrefix = "/api/v4"

type mattermostExecutor struct {
	client  *http.Client
	baseURL string
	// AllowPrivateNetwork permits self-hosted Mattermost instances on private networks.
	AllowPrivateNetwork bool
}

func NewMattermostExecutor() *mattermostExecutor {
	return &mattermostExecutor{client: http.DefaultClient, AllowPrivateNetwork: providers.AllowPrivateNetwork()}
}

func (e *mattermostExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "mattermost.get_current_user", "mattermost.list_user_teams", "mattermost.get_team",
		"mattermost.list_team_channels", "mattermost.get_channel", "mattermost.list_channel_posts",
		"mattermost.create_post":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Mattermost", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	baseURL, err := mattermostBaseURL(req.Credentials, e.baseURL, e.AllowPrivateNetwork)
	if err != nil {
		return nil, err
	}

	call := func(method, path string, query url.Values, body any) (any, error) {
		return mattermostCall(ctx, e.client, baseURL, auth.HeaderValue, secret, method, path, query, body)
	}

	switch req.ActionID {
	case "mattermost.get_current_user":
		payload, err := call(http.MethodGet, "/users/me", nil, nil)
		if err != nil {
			return nil, err
		}
		user, err := mattermostObject(payload, "Mattermost user")
		if err != nil {
			return nil, err
		}
		return map[string]any{"user": user, "raw": payload}, nil

	case "mattermost.list_user_teams":
		payload, err := call(http.MethodGet, "/users/me/teams", nil, nil)
		if err != nil {
			return nil, err
		}
		teams, err := mattermostObjectArray(payload, "Mattermost teams")
		if err != nil {
			return nil, err
		}
		return map[string]any{"teams": teams, "raw": payload}, nil

	case "mattermost.get_team":
		teamID, err := mattermostPathSegment(req.Input, "teamId")
		if err != nil {
			return nil, err
		}
		payload, err := call(http.MethodGet, "/teams/"+teamID, nil, nil)
		if err != nil {
			return nil, err
		}
		team, err := mattermostObject(payload, "Mattermost team")
		if err != nil {
			return nil, err
		}
		return map[string]any{"team": team, "raw": payload}, nil

	case "mattermost.list_team_channels":
		teamID, err := mattermostPathSegment(req.Input, "teamId")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		if err := mattermostAddIntQuery(query, req.Input, "page", "page"); err != nil {
			return nil, err
		}
		if err := mattermostAddIntQuery(query, req.Input, "perPage", "per_page"); err != nil {
			return nil, err
		}
		payload, err := call(http.MethodGet, "/teams/"+teamID+"/channels", query, nil)
		if err != nil {
			return nil, err
		}
		channels, err := mattermostObjectArray(payload, "Mattermost channels")
		if err != nil {
			return nil, err
		}
		return map[string]any{"channels": channels, "raw": payload}, nil

	case "mattermost.get_channel":
		channelID, err := mattermostPathSegment(req.Input, "channelId")
		if err != nil {
			return nil, err
		}
		payload, err := call(http.MethodGet, "/channels/"+channelID, nil, nil)
		if err != nil {
			return nil, err
		}
		channel, err := mattermostObject(payload, "Mattermost channel")
		if err != nil {
			return nil, err
		}
		return map[string]any{"channel": channel, "raw": payload}, nil

	case "mattermost.list_channel_posts":
		channelID, err := mattermostPathSegment(req.Input, "channelId")
		if err != nil {
			return nil, err
		}
		if _, ok := req.Input["since"]; ok {
			for _, field := range []string{"page", "perPage", "beforePostId", "afterPostId"} {
				if _, conflict := req.Input[field]; conflict {
					return nil, contract.Errorf(contract.ErrInvalidInput, "since cannot be used with %s.", field)
				}
			}
		}
		query := url.Values{}
		if err := mattermostAddIntQuery(query, req.Input, "page", "page"); err != nil {
			return nil, err
		}
		if err := mattermostAddIntQuery(query, req.Input, "perPage", "per_page"); err != nil {
			return nil, err
		}
		if err := mattermostAddIntQuery(query, req.Input, "since", "since"); err != nil {
			return nil, err
		}
		for inputName, queryName := range map[string]string{"beforePostId": "before", "afterPostId": "after"} {
			if value := providers.ProviderOptionalString(req.Input, inputName); value != "" {
				query.Set(queryName, value)
			}
		}
		payload, err := call(http.MethodGet, "/channels/"+channelID+"/posts", query, nil)
		if err != nil {
			return nil, err
		}
		rawPosts, err := mattermostObject(payload, "Mattermost post list")
		if err != nil {
			return nil, err
		}
		order := []any{}
		if rawOrder, ok := rawPosts["order"].([]any); ok {
			for _, item := range rawOrder {
				if text, ok := item.(string); ok {
					order = append(order, text)
				}
			}
		}
		postsByID, _ := rawPosts["posts"].(map[string]any)
		posts := []any{}
		if postsByID != nil && len(order) > 0 {
			for _, item := range order {
				id, _ := item.(string)
				post, ok := postsByID[id].(map[string]any)
				if !ok {
					post = map[string]any{"id": id}
				}
				posts = append(posts, post)
			}
		} else if postsByID != nil {
			for _, item := range postsByID {
				post, ok := item.(map[string]any)
				if !ok {
					post = map[string]any{"value": item}
				}
				posts = append(posts, post)
			}
		}
		return map[string]any{"posts": posts, "order": order, "raw": payload}, nil

	default:
		channelID, err := providers.ProviderInputString(req.Input, "channelId")
		if err != nil {
			return nil, err
		}
		message, err := providers.ProviderInputString(req.Input, "message")
		if err != nil {
			return nil, err
		}
		body := map[string]any{"channel_id": channelID, "message": message}
		if rootID := providers.ProviderOptionalString(req.Input, "rootId"); rootID != "" {
			body["root_id"] = rootID
		}
		if props := req.Input["props"]; props != nil {
			object, ok := props.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "props must be an object.")
			}
			body["props"] = object
		}
		payload, err := call(http.MethodPost, "/posts", nil, body)
		if err != nil {
			return nil, err
		}
		post, err := mattermostObject(payload, "Mattermost post")
		if err != nil {
			return nil, err
		}
		return map[string]any{"post": post, "raw": payload}, nil
	}
}

func mattermostBaseURL(credentials, override string, allowPrivate bool) (string, error) {
	var credential struct {
		InstanceURL string `json:"instanceUrl"`
	}
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Mattermost Connection credential needs an instanceUrl.")
	}
	raw := strings.TrimSpace(credential.InstanceURL)
	if raw == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Mattermost Connection credential needs an instanceUrl.")
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.User != nil {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "instanceUrl must be a public https URL without credentials.")
	}
	if !allowPrivate {
		if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
			return "", contract.Errorf(contract.ErrCredentialInvalid, "instanceUrl must be a public https URL.")
		}
	}
	parsed.RawQuery, parsed.Fragment = "", ""
	path := strings.TrimRight(parsed.Path, "/")
	path = strings.TrimSuffix(path, mattermostAPIPathPrefix)
	parsed.Path = path
	base := strings.TrimRight(parsed.String(), "/")
	if override != "" {
		base = strings.TrimRight(override, "/")
	}
	return base + mattermostAPIPathPrefix, nil
}

func mattermostPathSegment(input map[string]any, name string) (string, error) {
	value, err := providers.ProviderInputString(input, name)
	if err != nil {
		return "", err
	}
	if strings.ContainsAny(value, "/?#\\") {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s must be a Mattermost path segment.", name)
	}
	return providers.JSEncode(value), nil
}

func mattermostAddIntQuery(query url.Values, input map[string]any, inputName, queryName string) error {
	value, ok, err := providers.ProviderOptionalInt(input, inputName)
	if err != nil {
		return err
	}
	if ok {
		query.Set(queryName, strconv.Itoa(value))
	}
	return nil
}

func mattermostCall(ctx context.Context, client *http.Client, baseURL, authorization, secret, method, path string, query url.Values, body any) (any, error) {
	target := baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: map[string]string{"Authorization": authorization},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, err.Error()), secret)
	}
	if status < 200 || status >= 300 {
		message := mattermostErrorMessage(payload)
		if message == "" {
			message = "Mattermost request failed."
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	return payload, nil
}

func mattermostObject(payload any, label string) (map[string]any, error) {
	object, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s response was not an object.", label)
	}
	return object, nil
}

func mattermostErrorMessage(payload any) string {
	object, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"message", "error", "details", "id"} {
		if text, ok := object[key].(string); ok && strings.TrimSpace(text) != "" {
			return text
		}
	}
	return ""
}

func mattermostObjectArray(payload any, label string) ([]any, error) {
	array, ok := payload.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s response was not an array.", label)
	}
	for index, item := range array {
		if _, ok := item.(map[string]any); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "%s response item %d was not an object.", label, index)
		}
	}
	return array, nil
}
