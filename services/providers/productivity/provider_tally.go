package productivity

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const tallyBaseURL = "https://api.tally.so"

type tallyExecutor struct {
	client  *http.Client
	baseURL string
}

func NewTallyExecutor() *tallyExecutor {
	return &tallyExecutor{client: http.DefaultClient, baseURL: tallyBaseURL}
}

func (e *tallyExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	secret, err := providers.ProviderAPIKey(req.Credentials, "Tally", true)
	if err != nil {
		return nil, err
	}
	if secret == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Tally Connection needs an apiKey.")
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	var path string
	query := url.Values{}
	switch req.ActionID {
	case "tally.list_forms":
		path = "/forms"
		for _, key := range []string{"page", "limit"} {
			if value, ok := input[key]; ok && value != nil {
				query.Set(key, providers.ProviderQueryString(value))
			}
		}
		if items, ok := input["workspaceIds"].([]any); ok {
			for _, item := range items {
				if text := providers.ProviderQueryString(item); text != "" {
					query.Add("workspaceIds", text)
				}
			}
		}
	case "tally.get_form":
		formID, err := providers.ProviderInputString(input, "formId")
		if err != nil {
			return nil, err
		}
		path = "/forms/" + providers.JSEncode(formID)
	case "tally.list_submissions":
		formID, err := providers.ProviderInputString(input, "formId")
		if err != nil {
			return nil, err
		}
		path = "/forms/" + providers.JSEncode(formID) + "/submissions"
		for _, key := range []string{"page", "limit", "filter", "startDate", "endDate", "afterId"} {
			if value, ok := input[key]; ok && value != nil {
				query.Set(key, providers.ProviderQueryString(value))
			}
		}
	case "tally.get_submission":
		formID, err := providers.ProviderInputString(input, "formId")
		if err != nil {
			return nil, err
		}
		submissionID, err := providers.ProviderInputString(input, "submissionId")
		if err != nil {
			return nil, err
		}
		path = "/forms/" + providers.JSEncode(formID) + "/submissions/" + providers.JSEncode(submissionID)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"accept": "application/json", "authorization": "Bearer " + secret},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(tallyStatusError(status, raw), secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	return payload, nil
}

func tallyStatusError(status int, raw []byte) error {
	message := providers.ProviderRESTMessage(raw)
	if message == "" {
		message = "Tally request failed with HTTP " + http.StatusText(status)
	}
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
	}
	if status >= 400 && status < 500 {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}
