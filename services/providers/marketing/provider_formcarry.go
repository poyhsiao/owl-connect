package marketing

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"

	"app/services/contract"
	"app/services/providers"
)

const formcarryBaseURL = "https://formcarry.com"

type formcarryExecutor struct {
	client  *http.Client
	baseURL string
}

func NewFormcarryExecutor() *formcarryExecutor {
	return &formcarryExecutor{client: http.DefaultClient, baseURL: formcarryBaseURL}
}

func (e *formcarryExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Formcarry", providers.APIKeyHeader("api_key", ""))
	if err != nil {
		return nil, err
	}

	var call providers.ProviderCall
	switch req.ActionID {
	case "formcarry.create_form":
		if _, err := providers.ProviderInputString(req.Input, "name"); err != nil {
			return nil, err
		}
		if _, err := providers.ProviderInputString(req.Input, "email"); err != nil {
			return nil, err
		}
		call = providers.ProviderCall{
			Method: http.MethodPut,
			URL:    e.baseURL + "/api/form",
			Form:   formcarryCreateFormBody(req.Input),
		}
	case "formcarry.delete_form":
		formID, err := providers.ProviderInputString(req.Input, "form_id")
		if err != nil {
			return nil, err
		}
		call = providers.ProviderCall{Method: http.MethodDelete, URL: e.baseURL + "/api/form/" + providers.JSEncode(formID)}
	case "formcarry.list_submissions":
		formID, err := providers.ProviderInputString(req.Input, "form_id")
		if err != nil {
			return nil, err
		}
		if value, ok, err := providers.ProviderOptionalInt(req.Input, "limit"); err != nil || (ok && (value < 1 || value > 50)) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "limit must be between 1 and 50.")
		}
		if value, ok, err := providers.ProviderOptionalInt(req.Input, "page"); err != nil || (ok && value < 1) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "page must be a positive integer.")
		}
		params := url.Values{}
		for _, key := range []string{"limit", "page", "sort", "filter"} {
			if value := req.Input[key]; value != nil {
				params.Set(key, fmt.Sprint(value))
			}
		}
		target := e.baseURL + "/api/form/" + providers.JSEncode(formID) + "/submissions"
		if encoded := params.Encode(); encoded != "" {
			target += "?" + encoded
		}
		call = providers.ProviderCall{Method: http.MethodGet, URL: target}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	call.Headers = map[string]string{"api_key": auth.HeaderValue}

	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, decodeErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := formcarryErrorMessage(payload)
		if message == "" {
			message = "formcarry request failed with " + strconv.Itoa(status)
		}
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(message, secret))
	}
	if decodeErr != nil {
		return nil, providers.ProviderRedactError(decodeErr, secret)
	}
	if _, ok := payload.(map[string]any); !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Formcarry returned a non-object JSON response.")
	}

	return payload, nil
}

func formcarryCreateFormBody(input map[string]any) url.Values {
	body := url.Values{}
	for _, key := range []string{"name", "email", "returnUrl", "failUrl", "googleRecaptcha", "webhook"} {
		if value, ok := input[key].(string); ok && value != "" {
			body.Set(key, value)
		}
	}
	for _, key := range []string{"returnParams", "retention"} {
		if value, ok := input[key].(bool); ok {
			body.Set(key, strconv.FormatBool(value))
		}
	}

	return body
}

func formcarryErrorMessage(payload any) string {
	object, ok := payload.(map[string]any)
	if !ok {
		if text, ok := payload.(string); ok {
			return text
		}
		return ""
	}
	for _, key := range []string{"message", "error", "title", "status"} {
		if value, ok := object[key].(string); ok && value != "" {
			return value
		}
	}

	return ""
}
