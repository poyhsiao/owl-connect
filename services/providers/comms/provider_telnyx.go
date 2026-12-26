package comms

import (
	"context"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const telnyxBaseURL = "https://api.telnyx.com/v2"

type telnyxExecutor struct {
	client  *http.Client
	baseURL string
}

func NewTelnyxExecutor() *telnyxExecutor {
	return &telnyxExecutor{client: http.DefaultClient, baseURL: telnyxBaseURL}
}

func (e *telnyxExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	spec := providers.RESTSpec{
		Label:   "Telnyx",
		BaseURL: e.baseURL,
		Auth:    providers.APIKeyHeader("Authorization", "Bearer "),
		Headers: map[string]string{"accept": "application/json", "content-type": "application/json"},
		Message: telnyxErrorMessage,
		Validate: func(action string, input map[string]any) error {
			if action == "telnyx.retrieve_message" || action == "telnyx.retrieve_messaging_profile" {
				_, err := providers.ProviderInputString(input, "id")
				return err
			}
			if action == "telnyx.send_message" {
				if _, err := providers.ProviderInputString(input, "to"); err != nil {
					return err
				}
				from := providers.ProviderOptionalString(input, "from")
				profile := providers.ProviderOptionalString(input, "messagingProfileId")
				if from == "" && profile == "" {
					return contract.Errorf(contract.ErrInvalidInput, "from or messagingProfileId is required to send a Telnyx message.")
				}
				text := providers.ProviderOptionalString(input, "text")
				media, _, err := providers.ProviderOptionalStrings(input, "mediaUrls")
				if err != nil {
					return err
				}
				typ := providers.ProviderOptionalString(input, "type")
				if typ == "SMS" && text == "" {
					return contract.Errorf(contract.ErrInvalidInput, "text is required when type is SMS.")
				}
				if typ == "MMS" && len(media) == 0 {
					return contract.Errorf(contract.ErrInvalidInput, "mediaUrls is required when type is MMS.")
				}
				if typ == "" && text == "" && len(media) == 0 {
					return contract.Errorf(contract.ErrInvalidInput, "text or mediaUrls is required.")
				}
			}
			return nil
		},
		Prepare: func(action string, input map[string]any) (map[string]any, error) {
			if action != "telnyx.send_message" {
				return input, nil
			}
			mapping := map[string]string{
				"to": "to", "from": "from", "messagingProfileId": "messaging_profile_id", "text": "text",
				"subject": "subject", "mediaUrls": "media_urls", "webhookUrl": "webhook_url",
				"webhookFailoverUrl": "webhook_failover_url", "useProfileWebhooks": "use_profile_webhooks",
				"type": "type", "autoDetect": "auto_detect", "sendAt": "send_at", "encoding": "encoding",
			}
			body := map[string]any{}
			for src, dst := range mapping {
				if value, ok := input[src]; ok {
					body[dst] = value
				}
			}
			return body, nil
		},
		ExtraQuery: func(action string, input map[string]any) map[string]string {
			if action != "telnyx.list_messaging_profiles" {
				return nil
			}
			query := map[string]string{}
			for _, pair := range [][2]string{
				{"filterName", "filter[name]"}, {"filterNameEq", "filter[name][eq]"},
				{"filterNameContains", "filter[name][contains]"}, {"pageNumber", "page[number]"}, {"pageSize", "page[size]"},
			} {
				if value := input[pair[0]]; value != nil {
					query[pair[1]] = providers.ProviderQueryString(value)
				}
			}
			return query
		},
		ResolvePath: func(_, path string, input map[string]any) (string, error) {
			if !strings.Contains(path, "__ID__") {
				return path, nil
			}
			id, err := providers.ProviderInputString(input, "id")
			if err != nil {
				return "", err
			}
			return strings.ReplaceAll(path, "__ID__", providers.JSEncode(id)), nil
		},
		Routes: map[string]providers.RESTRoute{
			"telnyx.send_message":               {Method: http.MethodPost, Path: "/messages", ForwardInput: true},
			"telnyx.retrieve_message":           {Path: "/messages/__ID__"},
			"telnyx.list_messaging_profiles":    {Path: "/messaging_profiles"},
			"telnyx.retrieve_messaging_profile": {Path: "/messaging_profiles/__ID__"},
		},
	}

	return providers.ExecuteREST(ctx, e.client, spec, req)
}

func telnyxErrorMessage(payload any, _ int) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return providers.ProviderRESTPayloadMessage(payload)
	}
	if errorsList, ok := record["errors"].([]any); ok {
		for _, item := range errorsList {
			if entry, ok := item.(map[string]any); ok {
				for _, key := range []string{"detail", "title", "code"} {
					if text := providers.ProviderOptionalString(entry, key); text != "" {
						return text
					}
				}
			}
		}
	}
	return providers.ProviderRESTPayloadMessage(payload)
}
