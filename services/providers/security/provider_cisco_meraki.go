package security

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const ciscoMerakiAPIBaseURL = "https://api.meraki.com/api/v1"

// ciscoMerakiExecutor implements the Meraki organization, network, inventory
// and device reads.
type ciscoMerakiExecutor struct {
	client  *http.Client
	baseURL string
}

func NewCiscoMerakiExecutor() *ciscoMerakiExecutor {
	return &ciscoMerakiExecutor{client: http.DefaultClient, baseURL: ciscoMerakiAPIBaseURL}
}

var ciscoMerakiActionNames = map[string]bool{
	"cisco_meraki.list_organizations":                  true,
	"cisco_meraki.list_organization_networks":          true,
	"cisco_meraki.list_organization_inventory_devices": true,
	"cisco_meraki.get_device":                          true,
}

func (e *ciscoMerakiExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !ciscoMerakiActionNames[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Cisco Meraki", providers.APIKeyHeader("X-Cisco-Meraki-API-Key", ""))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "cisco_meraki.list_organizations":
		return e.list(ctx, auth, secret, "/organizations", ciscoMerakiSearch(req.Input, nil), "organizations")
	case "cisco_meraki.list_organization_networks":
		organizationID, err := providers.ProviderInputString(req.Input, "organizationId")
		if err != nil {
			return nil, err
		}
		return e.list(ctx, auth, secret, "/organizations/"+providers.JSEncode(organizationID)+"/networks", ciscoMerakiSearch(req.Input, []string{"organizationId"}), "networks")
	case "cisco_meraki.list_organization_inventory_devices":
		organizationID, err := providers.ProviderInputString(req.Input, "organizationId")
		if err != nil {
			return nil, err
		}
		return e.list(ctx, auth, secret, "/organizations/"+providers.JSEncode(organizationID)+"/inventory/devices", ciscoMerakiSearch(req.Input, []string{"organizationId"}), "devices")
	case "cisco_meraki.get_device":
		serial, err := providers.ProviderInputString(req.Input, "serial")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, secret, "/devices/"+providers.JSEncode(serial), nil)
		if err != nil {
			return nil, err
		}
		device, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Cisco Meraki returned an invalid device response.")
		}

		return map[string]any{"device": device, "raw": device}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *ciscoMerakiExecutor) list(ctx context.Context, auth providers.APIKeyAuth, secret, path string, search url.Values, field string) (any, error) {
	header := http.Header{}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:         http.MethodGet,
		URL:            ciscoMerakiURL(e.baseURL, path, search),
		Headers:        map[string]string{auth.HeaderName: auth.HeaderValue, "accept": "application/json"},
		ResponseHeader: &header,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(ciscoMerakiErrorMessage(payload, status), secret))
	}
	if parseErr != nil {
		return nil, parseErr
	}
	items, ok := payload.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Cisco Meraki returned a non-array response.")
	}
	records := make([]any, 0, len(items))
	for _, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Cisco Meraki returned an invalid list item.")
		}
		records = append(records, record)
	}
	link := header.Get("link")

	return map[string]any{field: records, "link": ciscoMerakiNullable(link), "raw": records}, nil
}

func (e *ciscoMerakiExecutor) request(ctx context.Context, auth providers.APIKeyAuth, secret, path string, search url.Values) (any, error) {
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     ciscoMerakiURL(e.baseURL, path, search),
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue, "accept": "application/json"},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(ciscoMerakiErrorMessage(payload, status), secret))
	}
	if parseErr != nil {
		return nil, parseErr
	}

	return payload, nil
}

func ciscoMerakiURL(baseURL, path string, search url.Values) string {
	target := strings.TrimRight(baseURL, "/") + path
	if len(search) > 0 {
		target += "?" + search.Encode()
	}

	return target
}

func ciscoMerakiSearch(input map[string]any, omitted []string) url.Values {
	skip := map[string]bool{}
	for _, key := range omitted {
		skip[key] = true
	}
	search := url.Values{}
	for key, value := range input {
		if skip[key] || value == nil {
			continue
		}
		if items, ok := value.([]any); ok {
			// Meraki Dashboard API v1 array query parameters use repeated keys
			// (e.g. tags=a&tags=b), per its query-parameter documentation.
			for _, item := range items {
				if text := providers.ProviderStringValue(item); text != "" {
					search.Add(key, text)
				}
			}
			continue
		}
		text := providers.ProviderStringValue(value)
		if text == "" {
			continue
		}
		search.Set(key, text)
	}

	return search
}

func ciscoMerakiNullable(value string) any {
	if value == "" {
		return nil
	}

	return value
}

// ciscoMerakiProxy forwards caller requests to the Meraki Dashboard API with
// the stored API key.
type ciscoMerakiProxy struct {
	forward *providers.HTTPProxyExecutor
	baseURL string
}

func NewCiscoMerakiProxy() *ciscoMerakiProxy {
	return &ciscoMerakiProxy{
		forward: &providers.HTTPProxyExecutor{
			MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
			Authorize:        func(apiKey string) (string, string) { return "X-Cisco-Meraki-API-Key", apiKey },
			Headers: func(string) map[string]string {
				return map[string]string{"accept": "application/json"}
			},
		},
		baseURL: ciscoMerakiAPIBaseURL,
	}
}

func (p *ciscoMerakiProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	_, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Cisco Meraki", providers.APIKeyHeader("X-Cisco-Meraki-API-Key", ""))
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": p.baseURL, "apiKey": secret})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Cisco Meraki Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return p.forward.Proxy(ctx, req)
}

func ciscoMerakiErrorMessage(payload any, status int) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	if record, ok := payload.(map[string]any); ok {
		if errors, ok := record["errors"].([]any); ok && len(errors) > 0 {
			if text, ok := errors[0].(string); ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
		}
		for _, field := range []string{"message", "error", "detail"} {
			if text, ok := record[field].(string); ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
		}
	}

	return fmt.Sprintf("Cisco Meraki API request failed with status %d.", status)
}
