package comms

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const respondIOBaseURL = "https://api.respond.io/v2"

type respondIOExecutor struct {
	client  *http.Client
	baseURL string
}

func NewRespondIOExecutor() *respondIOExecutor {
	return &respondIOExecutor{client: http.DefaultClient, baseURL: respondIOBaseURL}
}

var respondIOContactFields = []string{
	"firstName", "lastName", "phone", "email", "language", "profilePic", "countryCode", "custom_fields",
}

func (e *respondIOExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	spec := providers.RESTSpec{
		Label:   "Respond.io",
		BaseURL: e.baseURL,
		Auth:    providers.APIKeyHeader("Authorization", "Bearer "),
		Headers: map[string]string{"content-type": "application/json"},
		Message: func(payload any, _ int) string { return providers.ProviderRESTPayloadMessage(payload) },
		Validate: func(action string, input map[string]any) error {
			_, needsIdentifier := respondIOIdentifierActions[action]
			if needsIdentifier {
				allowID := action != "respond_io.create_contact"
				if _, err := respondIOEncodeIdentifier(input["identifier"], allowID); err != nil {
					return err
				}
			}
			switch action {
			case "respond_io.update_contact":
				found := false
				for _, key := range respondIOContactFields {
					if _, ok := input[key]; ok {
						found = true
					}
				}
				if !found {
					return contract.Errorf(contract.ErrInvalidInput, "at least one contact field must be provided.")
				}
			case "respond_io.add_contact_tags", "respond_io.remove_contact_tags":
				items, ok := input["tags"].([]any)
				if !ok {
					return contract.Errorf(contract.ErrInvalidInput, "tags must be an array.")
				}
				for _, item := range items {
					if text, ok := item.(string); !ok || strings.TrimSpace(text) == "" {
						return contract.Errorf(contract.ErrInvalidInput, "tags must contain non-empty strings.")
					}
				}
			case "respond_io.assign_conversation":
				if _, err := providers.ProviderInputString(input, "assignee"); err != nil {
					return err
				}
			case "respond_io.update_conversation_status":
				if _, err := providers.ProviderInputString(input, "status"); err != nil {
					return err
				}
			case "respond_io.create_comment":
				if _, err := providers.ProviderInputString(input, "text"); err != nil {
					return err
				}
			}

			return nil
		},
		ResolvePath: func(action, path string, input map[string]any) (string, error) {
			if !strings.Contains(path, "__IDENTIFIER__") {
				return path, nil
			}
			allowID := action != "respond_io.create_contact"
			encoded, err := respondIOEncodeIdentifier(input["identifier"], allowID)
			if err != nil {
				return "", err
			}

			return strings.ReplaceAll(path, "__IDENTIFIER__", encoded), nil
		},
		Prepare: func(action string, input map[string]any) (map[string]any, error) {
			out := map[string]any{}
			for key, value := range input {
				out[key] = value
			}
			body := map[string]any{}
			switch action {
			case "respond_io.create_contact", "respond_io.update_contact", "respond_io.create_or_update_contact":
				for _, key := range respondIOContactFields {
					if value, ok := input[key]; ok && value != nil {
						body[key] = value
					}
				}
				if firstName, ok := body["firstName"].(string); ok {
					body["firstName"] = strings.TrimSpace(firstName)
				}
			case "respond_io.list_contacts":
				for _, key := range []string{"search", "timezone", "filter"} {
					if value, ok := input[key]; ok && value != nil {
						body[key] = value
					}
				}
			case "respond_io.add_contact_tags", "respond_io.remove_contact_tags":
				items, _ := input["tags"].([]any)
				tags := make([]string, 0, len(items))
				for _, item := range items {
					tags = append(tags, strings.TrimSpace(item.(string)))
				}
				body = map[string]any{"tags": tags}
			case "respond_io.assign_conversation":
				assignee := input["assignee"]
				if text, ok := assignee.(string); ok {
					assignee = strings.TrimSpace(text)
				}
				body["assignee"] = assignee
			case "respond_io.update_conversation_status":
				body["status"] = input["status"]
				for _, key := range []string{"category", "summary"} {
					if value, ok := input[key]; ok && value != nil {
						body[key] = value
					}
				}
			case "respond_io.create_comment":
				body["text"] = strings.TrimSpace(input["text"].(string))
			}

			for key, value := range body {
				out[key] = value
			}

			return out, nil
		},
		Routes: map[string]providers.RESTRoute{
			"respond_io.get_contact":                {Path: "/contact/__IDENTIFIER__"},
			"respond_io.create_contact":             {Method: http.MethodPost, Path: "/contact/__IDENTIFIER__", Body: respondIOContactFields},
			"respond_io.update_contact":             {Method: http.MethodPut, Path: "/contact/__IDENTIFIER__", Body: respondIOContactFields},
			"respond_io.delete_contact":             {Method: http.MethodDelete, Path: "/contact/__IDENTIFIER__"},
			"respond_io.create_or_update_contact":   {Method: http.MethodPost, Path: "/contact/create_or_update/__IDENTIFIER__", Body: respondIOContactFields},
			"respond_io.list_contacts":              {Method: http.MethodPost, Path: "/contact/list", Query: []string{"limit", "cursorId"}, Body: []string{"search", "timezone", "filter"}},
			"respond_io.add_contact_tags":           {Method: http.MethodPost, Path: "/contact/__IDENTIFIER__/tag", Body: []string{"tags"}},
			"respond_io.remove_contact_tags":        {Method: http.MethodDelete, Path: "/contact/__IDENTIFIER__/tag", Body: []string{"tags"}},
			"respond_io.assign_conversation":        {Method: http.MethodPost, Path: "/contact/__IDENTIFIER__/conversation/assignee", Body: []string{"assignee"}},
			"respond_io.update_conversation_status": {Method: http.MethodPost, Path: "/contact/__IDENTIFIER__/conversation/status", Body: []string{"status", "category", "summary"}},
			"respond_io.create_comment":             {Method: http.MethodPost, Path: "/contact/__IDENTIFIER__/comment", Body: []string{"text"}},
			"respond_io.list_users":                 {Path: "/space/user", Query: []string{"limit", "cursorId"}},
			"respond_io.list_channels":              {Path: "/space/channel", Query: []string{"limit", "cursorId"}},
		},
	}

	return providers.ExecuteREST(ctx, e.client, spec, req)
}

var respondIOIdentifierActions = map[string]bool{
	"respond_io.get_contact":                true,
	"respond_io.create_contact":             true,
	"respond_io.update_contact":             true,
	"respond_io.delete_contact":             true,
	"respond_io.create_or_update_contact":   true,
	"respond_io.add_contact_tags":           true,
	"respond_io.remove_contact_tags":        true,
	"respond_io.assign_conversation":        true,
	"respond_io.update_conversation_status": true,
	"respond_io.create_comment":             true,
}

func respondIOEncodeIdentifier(value any, allowID bool) (string, error) {
	text, ok := value.(string)
	if !ok {
		return "", contract.Errorf(contract.ErrInvalidInput, "identifier is required.")
	}
	separator := strings.Index(text, ":")
	if separator <= 0 {
		return "", contract.Errorf(contract.ErrInvalidInput, "identifier must use id:<number>, email:<address>, or phone:<number> format.")
	}
	prefix := text[:separator]
	identifier := strings.TrimSpace(text[separator+1:])
	if identifier == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "identifier must use id:<number>, email:<address>, or phone:<number> format.")
	}
	if prefix == "email" || prefix == "phone" {
		return prefix + ":" + providers.JSEncode(identifier), nil
	}
	if allowID && prefix == "id" {
		if id, err := strconv.Atoi(identifier); err == nil && id > 0 {
			return "id:" + strconv.Itoa(id), nil
		}
	}

	return "", contract.Errorf(contract.ErrInvalidInput, "identifier must use id:<number>, email:<address>, or phone:<number> format.")
}
