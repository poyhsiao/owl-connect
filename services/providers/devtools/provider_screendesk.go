package devtools

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const screendeskBaseURL = "https://app.screendesk.io/api/v2"

type screendeskExecutor struct {
	client  *http.Client
	baseURL string
}

func NewScreendeskExecutor() *screendeskExecutor {
	return &screendeskExecutor{client: http.DefaultClient, baseURL: screendeskBaseURL}
}

func (e *screendeskExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Screendesk", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	method := http.MethodGet
	query := url.Values{}
	var path string
	var body map[string]any
	switch req.ActionID {
	case "screendesk.list_recordings":
		path = "/recordings"
		providers.SetQueryInt(query, input, "page")
		if value := providers.ProviderOptionalString(input, "ticketId"); value != "" {
			query.Set("ticket_id", value)
		}
		if value := providers.ProviderOptionalString(input, "provider"); value != "" {
			query.Set("provider", value)
		}
	case "screendesk.get_recording":
		id, err := providers.ProviderInputString(input, "recordingUuid")
		if err != nil {
			return nil, err
		}
		path = "/recordings/" + providers.JSEncode(id)
	case "screendesk.update_recording":
		id, err := providers.ProviderInputString(input, "recordingUuid")
		if err != nil {
			return nil, err
		}
		recording := map[string]any{}
		for _, key := range []string{"title", "summary", "description"} {
			if value := providers.ProviderOptionalString(input, key); value != "" {
				recording[key] = value
			}
		}
		if len(recording) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "title, summary, or description is required.")
		}
		method = http.MethodPatch
		path = "/recordings/" + providers.JSEncode(id)
		body = map[string]any{"recording": recording}
	case "screendesk.get_recording_transcript":
		id, err := providers.ProviderInputString(input, "recordingUuid")
		if err != nil {
			return nil, err
		}
		path = "/recordings/" + providers.JSEncode(id) + "/transcript"
		providers.SetQueryInt(query, input, "page")
	case "screendesk.list_users":
		path = "/users"
		providers.SetQueryInt(query, input, "page")
	case "screendesk.search_user":
		email, err := providers.ProviderInputString(input, "email")
		if err != nil {
			return nil, err
		}
		path = "/users/search"
		query.Set("email", email)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Headers: map[string]string{"Authorization": auth.HeaderValue, "accept": "application/json"},
		Body:    body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(screendeskUpstreamError(raw, status, secret), secret)
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return map[string]any{}, nil
	}
	return providers.ProviderJSONValue(raw)
}

func screendeskUpstreamError(raw []byte, status int, secret string) error {
	message := providers.ProviderExtractErrorMessage(raw)
	if message == "" {
		message = strings.TrimSpace(string(raw))
	}
	if message == "" {
		message = "Screendesk request failed"
	}
	return providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
}
