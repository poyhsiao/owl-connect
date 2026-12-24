package devtools

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const anchorBrowserAPIBaseURL = "https://api.anchorbrowser.io"

// anchorBrowserExecutor implements the Anchor Browser billing, session and
// project metadata actions.
type anchorBrowserExecutor struct {
	client *http.Client
	// baseURL overrides the API host in tests.
	baseURL string
}

func NewAnchorBrowserExecutor() *anchorBrowserExecutor {
	return &anchorBrowserExecutor{client: http.DefaultClient}
}

func (e *anchorBrowserExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "anchor_browser.get_billing_info", "anchor_browser.start_browser_session", "anchor_browser.get_project_metadata":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "Anchor Browser", providers.APIKeyHeader("anchor-api-key", ""))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "anchor_browser.get_billing_info":
		payload, err := e.request(ctx, auth, http.MethodGet, "/v1/billing", nil)
		if err != nil {
			return nil, err
		}
		raw, err := anchorBrowserRecord(payload)
		if err != nil {
			return nil, err
		}
		billing, err := anchorBrowserBilling(raw)
		if err != nil {
			return nil, err
		}

		return map[string]any{"billing": billing, "raw": raw}, nil
	case "anchor_browser.start_browser_session":
		body := map[string]any{}
		for _, name := range []string{"session", "browser", "integrations", "identities"} {
			if value, ok := req.Input[name]; ok && value != nil {
				body[name] = value
			}
		}
		payload, err := e.request(ctx, auth, http.MethodPost, "/v1/sessions", body)
		if err != nil {
			return nil, err
		}
		raw, err := anchorBrowserRecord(payload)
		if err != nil {
			return nil, err
		}
		data, ok := raw["data"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Anchor Browser session response is missing data.")
		}
		id, err := anchorBrowserString(data["id"], "id")
		if err != nil {
			return nil, err
		}
		cdpURL, err := anchorBrowserString(data["cdp_url"], "cdp_url")
		if err != nil {
			return nil, err
		}
		liveViewURL, err := anchorBrowserString(data["live_view_url"], "live_view_url")
		if err != nil {
			return nil, err
		}

		return map[string]any{
			"session": map[string]any{"id": id, "cdp_url": cdpURL, "live_view_url": liveViewURL},
			"raw":     raw,
		}, nil
	default:
		projectID, err := providers.ProviderInputString(req.Input, "projectId")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, http.MethodGet, "/v1/projects/"+providers.JSEncode(projectID)+"/metadata", nil)
		if err != nil {
			return nil, err
		}
		raw, err := anchorBrowserRecord(payload)
		if err != nil {
			return nil, err
		}
		name, err := anchorBrowserString(raw["name"], "name")
		if err != nil {
			return nil, err
		}
		domain, err := anchorBrowserString(raw["domain"], "domain")
		if err != nil {
			return nil, err
		}
		var logoURL any
		if text, ok := raw["logo_url"].(string); ok {
			logoURL = text
		}

		return map[string]any{
			"project": map[string]any{"name": name, "domain": domain, "logo_url": logoURL},
			"raw":     raw,
		}, nil
	}
}

func (e *anchorBrowserExecutor) request(ctx context.Context, auth providers.APIKeyAuth, method, path string, body any) (any, error) {
	target := e.baseURL
	if target == "" {
		target = anchorBrowserAPIBaseURL
	}
	call := providers.ProviderCall{
		Method:  method,
		URL:     target + path,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	}
	if body != nil {
		call.Body = body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, auth.HeaderValue)
	}
	var payload any
	if text := strings.TrimSpace(string(raw)); text != "" {
		if err := json.Unmarshal(raw, &payload); err != nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Anchor Browser returned invalid JSON.")
		}
	} else {
		payload = map[string]any{}
	}
	if status < 200 || status >= 300 {
		message := anchorBrowserErrorMessage(payload)
		if message == "" {
			message = fmt.Sprintf("Anchor Browser request failed with status %d", status)
		}

		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(message, auth.HeaderValue))
	}

	return payload, nil
}

func anchorBrowserErrorMessage(payload any) string {
	record, _ := payload.(map[string]any)
	if message, ok := record["error"].(string); ok && message != "" {
		return message
	}
	if nested, ok := record["error"].(map[string]any); ok {
		if message, ok := nested["message"].(string); ok && message != "" {
			return message
		}
	}
	if message, ok := record["message"].(string); ok {
		return message
	}

	return ""
}

func anchorBrowserRecord(payload any) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Anchor Browser response must be an object.")
	}

	return record, nil
}

func anchorBrowserBilling(raw map[string]any) (map[string]any, error) {
	data, _ := raw["data"].(map[string]any)
	if data == nil {
		data = raw
	}
	credits, err := anchorBrowserNumber(data["credits"], "credits")
	if err != nil {
		return nil, err
	}
	creditsUsed, err := anchorBrowserNumber(data["credits_used"], "credits_used")
	if err != nil {
		return nil, err
	}
	includedCredits, err := anchorBrowserNumber(data["included_credits"], "included_credits")
	if err != nil {
		return nil, err
	}
	billingPeriod, err := anchorBrowserString(data["billing_period"], "billing_period")
	if err != nil {
		return nil, err
	}
	tier, err := anchorBrowserString(data["tier"], "tier")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"credits":                 credits,
		"credits_used":            creditsUsed,
		"included_credits":        includedCredits,
		"billing_period":          billingPeriod,
		"tier":                    tier,
		"gifts_balance":           anchorBrowserOptionalNumber(data["gifts_balance"]),
		"max_concurrent_browsers": anchorBrowserOptionalNumber(data["max_concurrent_browsers"]),
		"cost_limit":              anchorBrowserOptionalNumber(data["cost_limit"]),
	}, nil
}

func anchorBrowserString(value any, name string) (string, error) {
	text, ok := value.(string)
	if !ok {
		return "", contract.Errorf(contract.ErrProviderRequest, "Anchor Browser response is missing %s.", name)
	}

	return text, nil
}

func anchorBrowserNumber(value any, name string) (any, error) {
	switch number := value.(type) {
	case float64, int:
		return number, nil
	default:
		return nil, contract.Errorf(contract.ErrProviderRequest, "Anchor Browser response is missing %s.", name)
	}
}

func anchorBrowserOptionalNumber(value any) any {
	switch number := value.(type) {
	case float64, int:
		return number
	default:
		return nil
	}
}

// anchorBrowserProxy forwards caller requests to the Anchor Browser API with
// the connection's key, reusing the bounded generic proxy.
type anchorBrowserProxy struct {
	forward *providers.HTTPProxyExecutor
}

func NewAnchorBrowserProxy() *anchorBrowserProxy {
	return &anchorBrowserProxy{
		forward: &providers.HTTPProxyExecutor{
			MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
			Authorize: func(apiKey string) (string, string) {
				return "anchor-api-key", apiKey
			},
		},
	}
}

func (p *anchorBrowserProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "Anchor Browser")
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": anchorBrowserAPIBaseURL, "apiKey": apiKey})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Anchor Browser Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return p.forward.Proxy(ctx, req)
}
