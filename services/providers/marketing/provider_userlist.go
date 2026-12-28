package marketing

import (
	"context"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const userlistAPIBaseURL = "https://push.userlist.com"

type userlistExecutor struct {
	client  *http.Client
	baseURL string
}

func NewUserlistExecutor() *userlistExecutor {
	return &userlistExecutor{client: http.DefaultClient, baseURL: userlistAPIBaseURL}
}

func (e *userlistExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Userlist", providers.APIKeyHeader("Authorization", "Push "))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}

	var path string
	switch strings.TrimPrefix(req.ActionID, "userlist.") {
	case "push_user":
		if input["email"] == nil && input["identifier"] == nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "identifier or email is required.")
		}
		path = "/users"
	case "push_company":
		path = "/companies"
	case "push_relationship":
		path = "/relationships"
	case "create_event":
		if input["user"] == nil && input["company"] == nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "user or company is required.")
		}
		path = "/events"
	case "send_message":
		if err := userlistValidateMessage(input); err != nil {
			return nil, err
		}
		path = "/messages"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	headers := map[string]string{
		"content-type": "application/json; charset=utf-8",
		"accept":       "application/json",
	}
	headers[auth.HeaderName] = auth.HeaderValue
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     strings.TrimRight(e.baseURL, "/") + path,
		Body:    providers.ProviderCompactMap(input),
		Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status != http.StatusAccepted {
		message := userlistErrorMessage(raw)
		if message == "" {
			message = "Userlist Push API request failed"
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	return map[string]any{"accepted": true, "status": status}, nil
}

func userlistValidateMessage(input map[string]any) error {
	if input["user"] == nil && input["to"] == nil {
		return contract.Errorf(contract.ErrInvalidInput, "user or to is required.")
	}
	if input["channel"] == "web" && input["to"] != nil {
		return contract.Errorf(contract.ErrInvalidInput, "to must not be provided for web messages.")
	}
	if input["template"] == nil && (input["subject"] == nil || input["body"] == nil) {
		return contract.Errorf(contract.ErrInvalidInput, "template or both subject and body are required.")
	}
	body, ok := input["body"].(map[string]any)
	if !ok {
		return nil
	}
	bodyType, _ := body["type"].(string)
	_, contentIsArray := body["content"].([]any)
	if bodyType == "multipart" && !contentIsArray {
		return contract.Errorf(contract.ErrInvalidInput, "content must be an array when type is multipart.")
	}
	if (bodyType == "html" || bodyType == "text") && contentIsArray {
		return contract.Errorf(contract.ErrInvalidInput, "content must be a string when type is html or text.")
	}
	return nil
}

func userlistErrorMessage(raw []byte) string {
	if message := providers.ProviderRESTMessage(raw); message != "" {
		return message
	}
	decoded, _ := providers.ProviderJSONValue(raw)
	if errors, ok := decoded.(map[string]any); ok {
		if list, ok := errors["errors"].([]any); ok && len(list) > 0 {
			parts := make([]string, 0, len(list))
			for _, item := range list {
				if text := providers.ProviderStringValue(item); text != "" {
					parts = append(parts, text)
				}
			}
			if len(parts) > 0 {
				return strings.Join(parts, "; ")
			}
		}
	}
	return ""
}
