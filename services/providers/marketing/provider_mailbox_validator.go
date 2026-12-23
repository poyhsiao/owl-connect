package marketing

import (
	"app/services/contract"
	"app/services/providers"
	"context"
	"net/http"
	"net/url"
)

const mailboxValidatorBaseURL = "https://api.mailboxvalidator.com"

// mailboxValidatorExecutor implements the MailboxValidator email checks.
type mailboxValidatorExecutor struct {
	client  *http.Client
	baseURL string
}

func NewMailboxValidatorExecutor() *mailboxValidatorExecutor {
	return &mailboxValidatorExecutor{client: http.DefaultClient, baseURL: mailboxValidatorBaseURL}
}

func (e *mailboxValidatorExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, err := providers.ResolveAPIKey(req.Credentials, "MailboxValidator", providers.APIKeyQuery("key"))
	if err != nil {
		return nil, err
	}

	path := ""
	switch req.ActionID {
	case "mailbox_validator.validate_email":
		path = "/v2/validation/single"
	case "mailbox_validator.check_disposable_email":
		path = "/v2/email/disposable"
	case "mailbox_validator.check_free_email":
		path = "/v2/email/free"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	email, err := providers.ProviderInputString(req.Input, "email")
	if err != nil {
		return nil, err
	}

	params := url.Values{}
	params.Set(auth.QueryName, auth.QueryValue)
	params.Set("format", "json")
	params.Set("email", email)
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{Method: http.MethodGet, URL: e.baseURL + path + "?" + params.Encode()})
	if err != nil {
		return nil, providers.ProviderRedactError(err, auth.QueryValue)
	}
	payload, decodeErr := providers.ProviderJSONValue(raw)
	if decodeErr != nil {
		return nil, decodeErr
	}
	object, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "MailboxValidator returned an invalid response.")
	}
	if errorObject, ok := object["error"].(map[string]any); ok {
		return nil, mailboxValidatorPayloadError(errorObject)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, http.StatusText(status))
	}

	return object, nil
}

func mailboxValidatorPayloadError(object map[string]any) error {
	message := providers.ProviderStringOrEmpty(object["error_message"])
	code, _ := providers.ProviderInteger(object["error_code"])
	switch {
	case code == 10001 || code == 10002 || code == 10003 || code == 10004:
		return providers.ProviderStatusError(http.StatusBadRequest, message)
	case code == 10006:
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	default:
		return providers.ProviderStatusError(http.StatusBadGateway, message)
	}
}
