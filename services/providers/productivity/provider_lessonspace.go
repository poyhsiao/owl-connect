package productivity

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

const lessonspaceAPIBaseURL = "https://api.thelessonspace.com/v2"

type lessonspaceExecutor struct {
	client  *http.Client
	baseURL string
}

func NewLessonspaceExecutor() *lessonspaceExecutor {
	return &lessonspaceExecutor{client: http.DefaultClient, baseURL: lessonspaceAPIBaseURL}
}

func (e *lessonspaceExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "lessonspace.list_organisation_sessions", "lessonspace.get_organisation_session",
		"lessonspace.get_session_recording_url", "lessonspace.create_unified_space":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Lessonspace", providers.APIKeyHeader("authorization", "Organisation "))
	if err != nil {
		return nil, err
	}
	orgID, err := lessonspaceOrgID(req.Credentials, req.Input)
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "lessonspace.list_organisation_sessions":
		query := url.Values{}
		for _, field := range []string{
			"search", "start_time_after", "start_time_before", "end_time_after", "end_time_before",
			"date_after", "date_before", "launch_id", "user_external_id", "user_name",
		} {
			if value := providers.ProviderOptionalString(req.Input, field); value != "" {
				query.Set(field, value)
			}
		}
		for _, field := range []string{"page", "duration_min", "duration_max"} {
			if value, ok, err := providers.ProviderOptionalInt(req.Input, field); ok && err == nil {
				query.Set(field, lessonspaceIntString(value))
			}
		}
		for _, field := range []string{"include_single_user", "in_progress_only"} {
			if value, ok := req.Input[field].(bool); ok {
				query.Set(field, lessonspaceBoolString(value))
			}
		}
		for _, field := range []string{"tags", "user", "space"} {
			values := lessonspaceQueryValues(req.Input[field])
			if field == "tags" {
				if len(values) == 1 {
					query.Set(field, values[0])
				}
				continue
			}
			for _, value := range values {
				query.Add(field, value)
			}
		}
		payload, err := e.request(ctx, auth, secret, http.MethodGet, "/organisations/"+providers.JSEncode(orgID)+"/sessions/", query, nil)
		if err != nil {
			return nil, err
		}
		items, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Lessonspace sessions response must be an array.")
		}
		return map[string]any{"sessions": items}, nil
	case "lessonspace.get_organisation_session", "lessonspace.get_session_recording_url":
		uuid, err := providers.ProviderInputString(req.Input, "session_uuid")
		if err != nil {
			return nil, err
		}
		path := "/organisations/" + providers.JSEncode(orgID) + "/sessions/" + providers.JSEncode(uuid) + "/"
		if req.ActionID == "lessonspace.get_session_recording_url" {
			path += "playback/"
		}
		payload, err := e.request(ctx, auth, secret, http.MethodGet, path, nil, nil)
		if err != nil {
			return nil, err
		}
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Lessonspace response must be an object.")
		}
		if req.ActionID == "lessonspace.get_session_recording_url" {
			url := providers.ProviderOptionalString(record, "recording_url")
			if url == "" {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Lessonspace response is missing recording_url.")
			}
			return map[string]any{"recordingUrl": url}, nil
		}
		return map[string]any{"session": record}, nil
	case "lessonspace.create_unified_space":
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		body := map[string]any{"id": id}
		for _, field := range []string{"name", "invite_url", "resource_url"} {
			if value := providers.ProviderOptionalString(req.Input, field); value != "" {
				body[field] = value
			}
		}
		for _, field := range []string{"user", "features", "tags", "space_tags", "holodeck_parameters", "auth_external"} {
			if value, ok := req.Input[field].(map[string]any); ok {
				body[field] = value
			}
		}
		payload, status, err := e.requestRaw(ctx, auth, secret, http.MethodPost, "/spaces/launch/", nil, body)
		if err != nil {
			return nil, err
		}
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Lessonspace launch response must be an object.")
		}
		userID, _ := record["user_id"].(float64)
		settings, _ := record["room_settings"].(map[string]any)
		if settings == nil {
			settings = map[string]any{}
		}
		return map[string]any{
			"statusCode":   status,
			"clientUrl":    providers.ProviderStringValue(record["client_url"]),
			"apiBase":      providers.ProviderStringValue(record["api_base"]),
			"roomId":       providers.ProviderStringValue(record["room_id"]),
			"secret":       providers.ProviderStringValue(record["secret"]),
			"sessionId":    providers.ProviderStringValue(record["session_id"]),
			"userId":       userID,
			"roomSettings": settings,
			"raw":          record,
		}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *lessonspaceExecutor) request(ctx context.Context, auth providers.APIKeyAuth, secret, method, path string, query url.Values, body map[string]any) (any, error) {
	payload, _, err := e.requestRaw(ctx, auth, secret, method, path, query, body)
	return payload, err
}

func (e *lessonspaceExecutor) requestRaw(ctx context.Context, auth providers.APIKeyAuth, secret, method, path string, query url.Values, body map[string]any) (any, int, error) {
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: map[string]string{auth.HeaderName: auth.HeaderValue}, Body: body,
	})
	if err != nil {
		return nil, 0, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if parseErr != nil {
		if status < 200 || status >= 300 {
			payload = strings.TrimSpace(string(raw))
		} else {
			return nil, status, contract.Errorf(contract.ErrProviderRequest, "Lessonspace response was not valid JSON.")
		}
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderRedactKey(lessonspaceErrorMessage(payload, status), secret)
		return nil, status, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	return payload, status, nil
}

func lessonspaceErrorMessage(payload any, status int) string {
	if text, ok := payload.(string); ok {
		return text
	}
	if record, ok := payload.(map[string]any); ok {
		for _, key := range []string{"detail", "message"} {
			if value := providers.ProviderOptionalString(record, key); value != "" {
				return value
			}
		}
	}
	return ""
}

func lessonspaceOrgID(credentials string, input map[string]any) (string, error) {
	if value := providers.ProviderOptionalString(input, "organisation_id"); value != "" {
		return value, nil
	}
	var credential struct {
		OrganisationID string `json:"organisationId"`
	}
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil || strings.TrimSpace(credential.OrganisationID) == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Lessonspace Connection credential needs an organisationId.")
	}
	return strings.TrimSpace(credential.OrganisationID), nil
}

func lessonspaceIntString(value int) string {
	return strconv.Itoa(value)
}

func lessonspaceBoolString(value bool) string {
	if value {
		return "true"
	}
	return "false"
}

func lessonspaceQueryValues(value any) []string {
	switch typed := value.(type) {
	case string:
		if typed != "" {
			return []string{typed}
		}
	case []any:
		var out []string
		for _, item := range typed {
			if text, ok := item.(string); ok && text != "" {
				out = append(out, text)
			}
		}
		return out
	case map[string]any:
		for _, item := range typed {
			if text := providers.ProviderStringValue(item); text != "" {
				return []string{text}
			}
		}
	}
	return nil
}
