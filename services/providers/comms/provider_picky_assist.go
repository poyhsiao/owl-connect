package comms

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const pickyAssistBaseURL = "https://app.pickyassist.com/api/v2"

type pickyAssistExecutor struct {
	client  *http.Client
	baseURL string
}

func NewPickyAssistExecutor() *pickyAssistExecutor {
	return &pickyAssistExecutor{client: http.DefaultClient, baseURL: pickyAssistBaseURL}
}

func (e *pickyAssistExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Picky Assist", providers.APIKeyJSONBody("token"))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	endpoint := "push"
	if req.ActionID == "picky_assist.get_balance" {
		endpoint = "check-balance"
	} else if req.ActionID != "picky_assist.send_messages" {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	} else {
		if err := pickyAssistValidateMessages(input); err != nil {
			return nil, err
		}
	}
	body := make(map[string]any, len(input)+1)
	for key, value := range input {
		if value != nil {
			body[key] = value
		}
	}
	body["token"] = auth.BodyValue
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodPost,
		URL:    e.baseURL + "/" + endpoint,
		Body:   body,
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secret)
	}
	payload, _ := providers.ProviderJSONValue(raw)
	record, _ := payload.(map[string]any)
	apiStatus, hasStatus := record["status"].(float64)
	if status >= 300 || !hasStatus || apiStatus != 100 {
		code := ""
		if hasStatus {
			code = " (status " + strconv.Itoa(int(apiStatus)) + ")"
		}
		message := providers.ProviderRedactKey("Picky Assist"+code+": "+pickyAssistMessage(record, status), secret)
		if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusUnprocessableEntity {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s", message)
		}
		return nil, providers.ProviderStatusError(status, message)
	}
	return record, nil
}

func pickyAssistValidateMessages(input map[string]any) error {
	items, ok := input["data"].([]any)
	if !ok {
		return nil
	}
	recipientField := "number"
	if app, ok := input["application"].(float64); ok && app == 5 {
		recipientField = "messenger_id"
	}
	globalText := strings.TrimSpace(providers.ProviderOptionalString(input, "globalmessage"))
	globalMedia := strings.TrimSpace(providers.ProviderOptionalString(input, "globalmedia"))
	for _, item := range items {
		recipient, ok := item.(map[string]any)
		if !ok {
			return contract.Errorf(contract.ErrInvalidInput, "data[] must be an object.")
		}
		if _, err := providers.ProviderInputString(recipient, recipientField); err != nil {
			return contract.Errorf(contract.ErrInvalidInput, "data[].%s is required.", recipientField)
		}
		hasContent := globalText != "" || globalMedia != "" ||
			strings.TrimSpace(providers.ProviderOptionalString(recipient, "message")) != "" ||
			strings.TrimSpace(providers.ProviderOptionalString(recipient, "media")) != ""
		if !hasContent {
			return contract.Errorf(contract.ErrInvalidInput, "Each recipient requires text or media, either individual or global.")
		}
	}
	return nil
}

func pickyAssistMessage(record map[string]any, status int) string {
	if message := providers.ProviderErrorMessage(record); message != "" {
		return message
	}
	return "request failed with HTTP " + strconv.Itoa(status)
}
