package marketing

import (
	"context"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const replyIOBaseURL = "https://api.reply.io"

type replyIOExecutor struct {
	client  *http.Client
	baseURL string
}

func NewReplyIOExecutor() *replyIOExecutor {
	return &replyIOExecutor{client: http.DefaultClient, baseURL: replyIOBaseURL}
}

var replyIOContactFields = []string{
	"email", "firstName", "lastName", "company", "title", "phone", "city", "state", "country",
	"industry", "companySize", "timeZone", "linkedInProfile", "linkedInSalesNavigator",
	"linkedInRecruiter", "notes", "ownerUserId", "customFields",
}

func (e *replyIOExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	spec := providers.RESTSpec{
		Label:   "Reply.io",
		BaseURL: e.baseURL,
		Auth:    providers.APIKeyHeader("Authorization", "Bearer "),
		Headers: map[string]string{"content-type": "application/json"},
		Message: func(payload any, _ int) string { return providers.ProviderRESTPayloadMessage(payload) },
		Validate: func(action string, input map[string]any) error {
			if action == "reply_io.create_contact" && !replyIOHasIdentity(input) {
				return contract.Errorf(contract.ErrInvalidInput, "reply_io create_contact requires email, linkedInProfile, linkedInSalesNavigator, or linkedInRecruiter.")
			}
			switch action {
			case "reply_io.get_current_user", "reply_io.list_contacts", "reply_io.create_contact", "reply_io.list_sequences":
				return nil
			default:
				_, err := providers.ProviderInputString(input, "id")
				return err
			}
		},
		Prepare: func(action string, input map[string]any) (map[string]any, error) {
			if action != "reply_io.create_contact" && action != "reply_io.update_contact" {
				return input, nil
			}
			out := map[string]any{}
			for key, value := range input {
				if text, ok := value.(string); ok {
					out[key] = strings.TrimSpace(text)
					continue
				}
				out[key] = value
			}

			return out, nil
		},
		Transform: func(action string, payload any, _ http.Header, _ map[string]any) (any, error) {
			record, ok := payload.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Reply.io response must be an object.")
			}
			switch action {
			case "reply_io.get_current_user":
				return map[string]any{"user": record}, nil
			case "reply_io.list_contacts", "reply_io.list_sequences":
				field := "contacts"
				if action == "reply_io.list_sequences" {
					field = "sequences"
				}
				items, ok := record["items"].([]any)
				if !ok {
					return nil, contract.Errorf(contract.ErrProviderRequest, "Reply.io response is missing items array.")
				}
				hasMore, _ := record["hasMore"].(bool)
				return map[string]any{field: items, "hasMore": hasMore}, nil
			default:
				field := "contact"
				if strings.Contains(action, "sequence") {
					field = "sequence"
				}
				return map[string]any{field: record}, nil
			}
		},
		Routes: map[string]providers.RESTRoute{
			"reply_io.get_current_user": {Path: "/v3/whoami"},
			"reply_io.list_contacts":    {Path: "/v3/contacts", ForwardQuery: true},
			"reply_io.create_contact":   {Method: http.MethodPost, Path: "/v3/contacts", Body: replyIOContactFields},
			"reply_io.get_contact":      {Path: "/v3/contacts/{id}", PathParams: map[string]string{"id": "id"}},
			"reply_io.update_contact":   {Method: http.MethodPatch, Path: "/v3/contacts/{id}", PathParams: map[string]string{"id": "id"}, Body: replyIOContactFields},
			"reply_io.list_sequences":   {Path: "/v3/sequences", ForwardQuery: true},
			"reply_io.get_sequence":     {Path: "/v3/sequences/{id}", PathParams: map[string]string{"id": "id"}},
			"reply_io.start_sequence":   {Method: http.MethodPost, Path: "/v3/sequences/{id}/start", PathParams: map[string]string{"id": "id"}},
			"reply_io.pause_sequence":   {Method: http.MethodPost, Path: "/v3/sequences/{id}/pause", PathParams: map[string]string{"id": "id"}},
		},
	}

	return providers.ExecuteREST(ctx, e.client, spec, req)
}

func replyIOHasIdentity(input map[string]any) bool {
	for _, key := range []string{"email", "linkedInProfile", "linkedInSalesNavigator", "linkedInRecruiter"} {
		if text, err := providers.ProviderInputString(input, key); err == nil && text != "" {
			return true
		}
	}

	return false
}
