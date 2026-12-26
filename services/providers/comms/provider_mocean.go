package comms

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const moceanAPIBaseURL = "https://rest.moceanapi.com/rest/2"

type moceanExecutor struct {
	client  *http.Client
	baseURL string
}

func NewMoceanExecutor() *moceanExecutor {
	return &moceanExecutor{client: http.DefaultClient, baseURL: moceanAPIBaseURL}
}

func (e *moceanExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Mocean", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	method, path, params, err := moceanBuildRequest(req.ActionID, req.Input)
	if err != nil {
		return nil, err
	}

	values := url.Values{}
	values.Set("mocean-resp-format", "json")
	for key, value := range params {
		if value != "" {
			values.Set(key, value)
		}
	}

	headers := map[string]string{
		auth.HeaderName: auth.HeaderValue,
		"Accept":        "application/json",
	}
	call := providers.ProviderCall{
		Method:  method,
		URL:     e.baseURL + path,
		Headers: headers,
	}
	if method == http.MethodGet {
		call.URL += "?" + values.Encode()
	} else {
		call.Form = values
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if record, ok := payload.(map[string]any); ok {
		if statusCode, _, err := providers.ProviderOptionalNumber(record, "status"); err == nil && statusCode != 0 {
			return nil, providers.ProviderRedactError(moceanStatusError(statusCode, moceanErrorMessage(record)), secret)
		}
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, moceanErrorMessage(payload)), secret)
	}

	return payload, nil
}

func moceanBuildRequest(action string, input map[string]any) (string, string, map[string]string, error) {
	switch action {
	case "mocean.get_balance":
		return http.MethodGet, "/account/balance", nil, nil
	case "mocean.list_pricing":
		mcc := providers.ProviderOptionalString(input, "mcc")
		mnc := providers.ProviderOptionalString(input, "mnc")
		if (mcc == "") != (mnc == "") {
			return "", "", nil, contract.Errorf(contract.ErrInvalidInput, "mcc and mnc must be provided together.")
		}
		return http.MethodGet, "/account/pricing", map[string]string{
			"mocean-type": optionalMoceanField(input, "type"),
			"mocean-mcc":  mcc,
			"mocean-mnc":  mnc,
		}, nil
	case "mocean.get_message_status":
		id, err := providers.ProviderInputString(input, "messageId")
		if err != nil {
			return "", "", nil, err
		}
		return http.MethodGet, "/report/message", map[string]string{"mocean-msgid": id}, nil
	case "mocean.lookup_number":
		to, err := providers.ProviderInputString(input, "to")
		if err != nil {
			return "", "", nil, err
		}
		return http.MethodPost, "/nl", map[string]string{"mocean-to": to}, nil
	case "mocean.send_sms":
		from, err := providers.ProviderInputString(input, "from")
		if err != nil {
			return "", "", nil, err
		}
		to, err := providers.ProviderInputString(input, "to")
		if err != nil {
			return "", "", nil, err
		}
		text, err := providers.ProviderInputString(input, "text")
		if err != nil {
			return "", "", nil, err
		}
		params := map[string]string{
			"mocean-from": from,
			"mocean-to":   to,
			"mocean-text": text,
		}
		if callback := providers.ProviderOptionalString(input, "deliveryReportUrl"); callback != "" {
			params["mocean-dlr-mask"] = "1"
			params["mocean-dlr-url"] = callback
		}
		return http.MethodPost, "/sms", params, nil
	default:
		return "", "", nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", action)
	}
}

func optionalMoceanField(input map[string]any, key string) string {
	if value, ok := input[key]; ok && value != nil {
		if text := strings.TrimSpace(providers.ProviderStringValue(value)); text != "" {
			return text
		}
	}
	return ""
}

func moceanErrorMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"err_msg", "error_message", "message", "error"} {
		if message := providers.ProviderOptionalString(record, key); message != "" {
			return message
		}
	}
	return ""
}

func moceanStatusError(code float64, message string) error {
	if message == "" {
		message = fmt.Sprintf("mocean request failed with status %d", int(code))
	}
	switch int(code) {
	case 1:
		return contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
	case 32:
		return contract.Errorf(&contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests}, "%s", message)
	case 2, 3, 5, 6, 14, 26, 28, 29, 34, 46, 51, 72:
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	default:
		return contract.Errorf(contract.ErrProviderRequest, "%s", message)
	}
}
