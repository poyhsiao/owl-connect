package comms

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const timelinesaiBaseURL = "https://app.timelines.ai/integrations/api"

type timelinesaiExecutor struct {
	client  *http.Client
	baseURL string
}

func NewTimelinesAIExecutor() *timelinesaiExecutor {
	return &timelinesaiExecutor{client: http.DefaultClient, baseURL: timelinesaiBaseURL}
}

func (e *timelinesaiExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	spec := providers.RESTSpec{
		Label:   "TimelinesAI",
		BaseURL: e.baseURL,
		Auth:    providers.APIKeyHeader("Authorization", "Bearer "),
		Message: func(payload any, _ int) string { return providers.ProviderRESTPayloadMessage(payload) },
		Validate: func(action string, input map[string]any) error {
			switch action {
			case "timelinesai.get_chat", "timelinesai.list_chat_messages":
				_, err := providers.ProviderInputString(input, "chatId")
				return err
			case "timelinesai.get_message", "timelinesai.get_message_status":
				_, err := providers.ProviderInputString(input, "messageUid")
				return err
			case "timelinesai.send_message_to_chat":
				for _, key := range []string{"chatId", "text"} {
					if _, err := providers.ProviderInputString(input, key); err != nil {
						return err
					}
				}
			case "timelinesai.send_message_to_phone":
				for _, key := range []string{"phone", "text"} {
					if _, err := providers.ProviderInputString(input, key); err != nil {
						return err
					}
				}
			}
			return nil
		},
		Prepare: func(action string, input map[string]any) (map[string]any, error) {
			switch action {
			case "timelinesai.send_message_to_chat":
				body := map[string]any{"chatId": input["chatId"], "text": input["text"]}
				if value, ok := input["replyTo"]; ok {
					body["reply_to"] = value
				}
				return body, nil
			case "timelinesai.send_message_to_phone":
				body := map[string]any{"phone": input["phone"], "text": input["text"]}
				if value, ok := input["whatsappAccountPhone"]; ok {
					body["whatsapp_account_phone"] = value
				}
				return body, nil
			}
			return input, nil
		},
		ExtraQuery: func(action string, input map[string]any) map[string]string {
			query := map[string]string{}
			setBool := func(param, field string) {
				if value, ok, err := providers.ProviderOptionalBool(input, field); err == nil && ok {
					query[param] = strconv.FormatBool(value)
				}
			}
			setString := func(param, field string) {
				if value := strings.TrimSpace(providers.ProviderOptionalString(input, field)); value != "" {
					query[param] = value
				}
			}
			switch action {
			case "timelinesai.list_chats":
				for param, field := range map[string]string{
					"label": "labels", "whatsapp_account_id": "whatsappAccountIds",
					"responsible": "responsibleEmails", "name": "names",
				} {
					if values, ok, err := providers.ProviderOptionalStrings(input, field); err == nil && ok {
						query[param] = strings.Join(values, ",")
					}
				}
				setBool("group", "group")
				setString("phone", "phone")
				setBool("read", "read")
				setBool("closed", "closed")
				setBool("chatgpt_autoresponse_enabled", "chatgptAutoresponseEnabled")
				if page, ok, err := providers.ProviderOptionalInt(input, "page"); err == nil && ok {
					query["page"] = strconv.Itoa(page)
				}
				setString("created_after", "createdAfter")
				setString("created_before", "createdBefore")
			case "timelinesai.list_chat_messages":
				setBool("from_me", "fromMe")
				setString("after", "after")
				setString("before", "before")
				setString("after_message", "afterMessage")
				setString("before_message", "beforeMessage")
				setString("sorting_order", "sortingOrder")
			}
			return query
		},
		Transform: func(action string, payload any, _ http.Header, _ map[string]any) (any, error) {
			if action == "timelinesai.get_message_status" {
				items, ok := payload.([]any)
				if !ok {
					items = []any{}
				}
				return map[string]any{"history": items}, nil
			}
			record, ok := payload.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "TimelinesAI response must be an object.")
			}
			switch action {
			case "timelinesai.list_chats":
				items, _ := record["chats"].([]any)
				if items == nil {
					items = []any{}
				}
				return map[string]any{"chats": items, "hasMorePages": record["has_more_pages"]}, nil
			case "timelinesai.list_chat_messages":
				items, _ := record["messages"].([]any)
				if items == nil {
					items = []any{}
				}
				return map[string]any{"messages": items, "hasMorePages": record["has_more_pages"]}, nil
			case "timelinesai.list_whatsapp_accounts":
				items, _ := record["whatsapp_accounts"].([]any)
				if items == nil {
					items = []any{}
				}
				return map[string]any{"accounts": items}, nil
			case "timelinesai.send_message_to_chat", "timelinesai.send_message_to_phone":
				return map[string]any{"messageUid": record["message_uid"]}, nil
			case "timelinesai.get_workspace":
				return map[string]any{"workspace": record}, nil
			case "timelinesai.get_chat":
				return map[string]any{"chat": record}, nil
			case "timelinesai.get_message":
				return map[string]any{"message": record}, nil
			}
			return record, nil
		},
		Routes: map[string]providers.RESTRoute{
			"timelinesai.get_workspace":          {Path: "/workspace"},
			"timelinesai.list_whatsapp_accounts": {Path: "/whatsapp_accounts"},
			"timelinesai.list_chats":             {Path: "/chats"},
			"timelinesai.get_chat":               {Path: "/chats/{chatId}", PathParams: map[string]string{"chatId": "chatId"}},
			"timelinesai.list_chat_messages":     {Path: "/chats/{chatId}/messages", PathParams: map[string]string{"chatId": "chatId"}},
			"timelinesai.get_message":            {Path: "/messages/{messageUid}", PathParams: map[string]string{"messageUid": "messageUid"}},
			"timelinesai.get_message_status":     {Path: "/messages/{messageUid}/status_history", PathParams: map[string]string{"messageUid": "messageUid"}},
			"timelinesai.send_message_to_chat":   {Method: http.MethodPost, Path: "/chats/{chatId}/messages", PathParams: map[string]string{"chatId": "chatId"}, ForwardInput: true},
			"timelinesai.send_message_to_phone":  {Method: http.MethodPost, Path: "/messages", ForwardInput: true},
		},
	}

	return providers.ExecuteREST(ctx, e.client, spec, req)
}
