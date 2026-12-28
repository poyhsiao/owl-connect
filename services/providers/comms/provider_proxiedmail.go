package comms

import (
	"context"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const proxiedmailAPIBaseURL = "https://proxiedmail.com/api/v1"

type proxiedmailExecutor struct {
	client  *http.Client
	baseURL string
}

func NewProxiedmailExecutor() *proxiedmailExecutor {
	return &proxiedmailExecutor{client: http.DefaultClient, baseURL: proxiedmailAPIBaseURL}
}

var proxiedmailActionNames = map[string]bool{
	"proxiedmail.list_proxy_bindings":       true,
	"proxiedmail.create_proxy_binding":      true,
	"proxiedmail.update_proxy_binding":      true,
	"proxiedmail.list_received_email_links": true,
	"proxiedmail.get_received_email":        true,
}

func (e *proxiedmailExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !proxiedmailActionNames[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "ProxiedMail", providers.APIKeyHeader("Token", ""))
	if err != nil {
		return nil, err
	}

	method, path := http.MethodGet, ""
	var body map[string]any
	switch req.ActionID {
	case "proxiedmail.list_proxy_bindings":
		path = "/proxy-bindings"
	case "proxiedmail.create_proxy_binding":
		addresses, err := proxiedmailStringSlice(req.Input, "realAddresses", false)
		if err != nil {
			return nil, err
		}
		attrs := map[string]any{"real_addresses": addresses}
		if value := strings.TrimSpace(providers.ProviderOptionalString(req.Input, "proxyAddress")); value != "" {
			attrs["proxy_address"] = value
		}
		if value := strings.TrimSpace(providers.ProviderOptionalString(req.Input, "callbackUrl")); value != "" {
			attrs["callback_url"] = value
		}
		if browsable, ok, err := providers.ProviderOptionalBool(req.Input, "isBrowsable"); err != nil {
			return nil, err
		} else if ok {
			attrs["is_browsable"] = browsable
		}
		method, path = http.MethodPost, "/proxy-bindings"
		body = map[string]any{"data": map[string]any{"type": "proxy_bindings", "attributes": attrs}}
	case "proxiedmail.update_proxy_binding":
		id, err := providers.ProviderInputString(req.Input, "proxyBindingId")
		if err != nil {
			return nil, err
		}
		attrs := map[string]any{}
		if raw, exists := req.Input["realAddresses"]; exists && raw != nil {
			updates, ok := raw.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "realAddresses must be an object of email to boolean.")
			}
			for _, enabled := range updates {
				if _, ok := enabled.(bool); !ok {
					return nil, contract.Errorf(contract.ErrInvalidInput, "realAddresses values must be booleans.")
				}
			}
			attrs["real_addresses"] = updates
		}
		if value := providers.ProviderOptionalString(req.Input, "proxyAddress"); value != "" {
			attrs["proxy_address"] = value
		}
		if description, ok := req.Input["description"].(string); ok {
			attrs["description"] = description
		}
		if value := strings.TrimSpace(providers.ProviderOptionalString(req.Input, "callbackUrl")); value != "" {
			attrs["callback_url"] = value
		}
		if browsable, ok, err := providers.ProviderOptionalBool(req.Input, "isBrowsable"); err != nil {
			return nil, err
		} else if ok {
			attrs["is_browsable"] = browsable
		}
		if len(attrs) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "at least one ProxiedMail proxy binding field is required.")
		}
		method, path = http.MethodPatch, "/proxy-bindings/"+providers.JSEncode(id)
		body = map[string]any{"data": map[string]any{"id": id, "type": "proxy_bindings", "attributes": attrs}}
	case "proxiedmail.list_received_email_links":
		id, err := providers.ProviderInputString(req.Input, "proxyBindingId")
		if err != nil {
			return nil, err
		}
		path = "/received-emails-links/" + providers.JSEncode(id)
	case "proxiedmail.get_received_email":
		id, err := providers.ProviderInputString(req.Input, "receivedEmailId")
		if err != nil {
			return nil, err
		}
		path = "/received-emails/" + providers.JSEncode(id)
	}

	headers := map[string]string{"accept": "application/json", "Token": auth.HeaderValue}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     strings.TrimRight(e.baseURL, "/") + path,
		Body:    body,
		Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := providers.ProviderExtractErrorMessage(raw)
		if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusUnprocessableEntity {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s", providers.ProviderRedactKey(message, secret))
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	if parseErr != nil {
		return nil, providers.ProviderRedactError(parseErr, secret)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "ProxiedMail returned an invalid response.")
	}
	return record, nil
}

func proxiedmailStringSlice(input map[string]any, name string, optional bool) ([]string, error) {
	items, ok := input[name].([]any)
	if !ok {
		if optional {
			return nil, nil
		}
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an array of strings.", name)
	}
	result := make([]string, 0, len(items))
	for _, item := range items {
		text, ok := item.(string)
		if !ok || strings.TrimSpace(text) == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must contain non-empty strings.", name)
		}
		result = append(result, strings.TrimSpace(text))
	}
	return result, nil
}
