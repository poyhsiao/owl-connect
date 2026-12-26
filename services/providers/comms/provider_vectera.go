package comms

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const vecteraAPIBaseURL = "https://www.vectera.com/api/v2"

type vecteraExecutor struct {
	client  *http.Client
	baseURL string
}

func NewVecteraExecutor() *vecteraExecutor {
	return &vecteraExecutor{client: http.DefaultClient, baseURL: vecteraAPIBaseURL}
}

func (e *vecteraExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Vectera", providers.APIKeyHeader("Authorization", "Token "))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	action := strings.TrimPrefix(req.ActionID, "vectera.")

	method := http.MethodGet
	query := url.Values{}
	var body map[string]any
	var path, wrapper string
	switch action {
	case "get_current_user":
		path, wrapper = "/users/me", "user"
		vecteraCSV(query, input, "include")
	case "list_meeting_rooms":
		path = "/meetingRooms"
		for _, key := range []string{"page", "perPage", "search", "filter"} {
			if text := providers.ProviderQueryString(input[key]); text != "" {
				query.Set(key, text)
			}
		}
		vecteraCSV(query, input, "orderBy", "include")
	case "get_meeting_room":
		id, err := providers.ProviderInputString(input, "meetingRoomId")
		if err != nil {
			return nil, err
		}
		path, wrapper = "/meetingRooms/"+providers.JSEncode(id), "meetingRoom"
		vecteraCSV(query, input, "include")
	case "create_meeting_room":
		if input["key"] != nil && input["preferredKey"] != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "key and preferredKey cannot be used together.")
		}
		method, path, wrapper = http.MethodPost, "/meetingRooms", "meetingRoom"
		vecteraCSV(query, input, "include")
		body = providers.ProviderPickMap(input, "key", "preferredKey", "templateId", "ownerId", "publicAccessLevel", "teamAccessLevel")
	case "update_meeting_room":
		id, err := providers.ProviderInputString(input, "meetingRoomId")
		if err != nil {
			return nil, err
		}
		body = providers.ProviderPickMap(input, "key", "ownerId", "publicAccessLevel", "teamAccessLevel")
		if len(body) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "at least one meeting room field is required.")
		}
		method, path, wrapper = http.MethodPut, "/meetingRooms/"+providers.JSEncode(id), "meetingRoom"
		vecteraCSV(query, input, "include")
	case "get_meeting_room_settings":
		id, err := providers.ProviderInputString(input, "meetingRoomId")
		if err != nil {
			return nil, err
		}
		path, wrapper = "/meetingRooms/"+providers.JSEncode(id)+"/settings", "settings"
	case "update_meeting_room_settings":
		id, err := providers.ProviderInputString(input, "meetingRoomId")
		if err != nil {
			return nil, err
		}
		body = providers.ProviderPickMap(input, "showPrivateNotes", "presenterMode", "forwardUrl")
		if len(body) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "at least one meeting room setting is required.")
		}
		method, path, wrapper = http.MethodPut, "/meetingRooms/"+providers.JSEncode(id)+"/settings", "settings"
	case "create_meeting_room_permission":
		if input["email"] != nil && input["userId"] != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "email and userId cannot be used together.")
		}
		if _, err := providers.ProviderInputString(input, "meetingRoomId"); err != nil {
			return nil, err
		}
		method, path, wrapper = http.MethodPost, "/permissions", "permission"
		body = providers.ProviderPickMap(input, "meetingRoomId", "accessLevel", "email", "userId", "inviteMessage")
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := providers.ProviderURL(e.baseURL, path, query)
	responseHeader := http.Header{}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Body: body, ResponseHeader: &responseHeader,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, decodeErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := vecteraErrorMessage(payload, raw)
		if message == "" {
			message = "Vectera request failed"
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	if decodeErr != nil {
		return nil, providers.ProviderRedactError(decodeErr, secret)
	}
	if action == "list_meeting_rooms" {
		items, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Vectera meeting room list must be an array.")
		}
		page, _, _ := providers.ProviderOptionalInt(input, "page")
		if page < 1 {
			page = 1
		}
		return map[string]any{"meetingRooms": items, "pagination": vecteraPagination(responseHeader.Get("link"), page)}, nil
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Vectera %s response must be an object.", wrapper)
	}
	return map[string]any{wrapper: record}, nil
}

func vecteraCSV(query url.Values, input map[string]any, keys ...string) {
	for _, key := range keys {
		items, ok, err := providers.ProviderOptionalStrings(input, key)
		if err != nil || !ok {
			continue
		}
		query.Set(key, strings.Join(items, ","))
	}
}

func vecteraErrorMessage(payload any, raw []byte) string {
	if message := providers.ProviderErrorMessage(payload); message != "" {
		return message
	}
	record, ok := payload.(map[string]any)
	if ok {
		parts := []string{}
		for key, value := range record {
			switch typed := value.(type) {
			case string:
				parts = append(parts, key+": "+typed)
			case []any:
				for _, item := range typed {
					parts = append(parts, key+": "+providers.ProviderStringValue(item))
				}
			}
		}
		if len(parts) > 0 {
			return strings.Join(parts, "; ")
		}
	}
	return providers.ProviderRESTMessage(raw)
}

func vecteraPagination(linkHeader string, page int) map[string]any {
	links := map[string]string{}
	for _, segment := range strings.Split(linkHeader, ",") {
		start := strings.IndexByte(segment, '<')
		end := strings.IndexByte(segment, '>')
		if start < 0 || end <= start {
			continue
		}
		targetURL := strings.TrimSpace(segment[start+1 : end])
		for _, parameter := range strings.Split(segment[end+1:], ";") {
			name, value, _ := strings.Cut(strings.TrimSpace(parameter), "=")
			if name == "rel" && value != "" {
				links[strings.Trim(value, `"`)] = targetURL
			}
		}
	}
	return map[string]any{
		"page": page,
		"next": links["next"], "previous": links["prev"],
		"first": links["first"], "last": links["last"],
	}
}
