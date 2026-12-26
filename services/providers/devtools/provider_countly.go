package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const countlyDefaultBaseURL = "https://countly.example.com"

type countlyExecutor struct {
	client       *http.Client
	baseURL      string
	allowPrivate bool
}

func NewCountlyExecutor() *countlyExecutor {
	return &countlyExecutor{client: http.DefaultClient, baseURL: countlyDefaultBaseURL}
}

func (e *countlyExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "countly.get_current_user", "countly.list_apps", "countly.get_app_details",
		"countly.get_dashboard_analytics", "countly.list_session_analytics", "countly.list_event_analytics":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Countly", providers.APIKeyQuery("api_key"))
	if err != nil {
		return nil, err
	}
	if err := countlyCheckBaseURL(req.Credentials, e.allowPrivate || providers.AllowPrivateNetwork()); err != nil {
		return nil, err
	}

	path := ""
	query := url.Values{}
	switch req.ActionID {
	case "countly.get_current_user":
		path = "/o/users/me"
	case "countly.list_apps":
		path = "/o/apps/mine"
	case "countly.get_app_details":
		appID, err := providers.ProviderInputString(req.Input, "appId")
		if err != nil {
			return nil, err
		}
		path, query = "/o/apps/details", url.Values{"app_id": {appID}}
	case "countly.get_dashboard_analytics":
		appID, err := providers.ProviderInputString(req.Input, "appId")
		if err != nil {
			return nil, err
		}
		path, query = "/o/analytics/dashboard", url.Values{"app_id": {appID}}
	case "countly.list_session_analytics":
		appID, err := providers.ProviderInputString(req.Input, "appId")
		if err != nil {
			return nil, err
		}
		path, query = "/o/analytics/sessions", url.Values{"app_id": {appID}}
		if period := providers.ProviderOptionalString(req.Input, "period"); period != "" {
			query.Set("period", period)
		}
	case "countly.list_event_analytics":
		appID, err := providers.ProviderInputString(req.Input, "appId")
		if err != nil {
			return nil, err
		}
		event := providers.ProviderOptionalString(req.Input, "event")
		events, _ := req.Input["events"].([]any)
		if event == "" && len(events) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "event or events is required.")
		}
		path, query = "/o/analytics/events", url.Values{"app_id": {appID}}
		if event != "" {
			query.Set("event", event)
		}
		if len(events) > 0 {
			encoded, err := json.Marshal(events)
			if err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "events is not JSON serializable.")
			}
			query.Set("events", string(encoded))
		}
		if segmentation := providers.ProviderOptionalString(req.Input, "segmentation"); segmentation != "" {
			query.Set("segmentation", segmentation)
		}
		if period := providers.ProviderOptionalString(req.Input, "period"); period != "" {
			query.Set("period", period)
		}
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	query.Set(auth.QueryName, auth.QueryValue)
	target += "?" + query.Encode()
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet, URL: target,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, message := countlyDecode(raw, status)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(message, secret))
	}

	switch req.ActionID {
	case "countly.get_current_user", "countly.get_app_details", "countly.get_dashboard_analytics":
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Countly returned an invalid object response.")
		}
		key := map[string]string{
			"countly.get_current_user":        "user",
			"countly.get_app_details":         "details",
			"countly.get_dashboard_analytics": "analytics",
		}[req.ActionID]
		return map[string]any{key: record}, nil
	case "countly.list_apps":
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Countly returned an invalid object response.")
		}
		adminOf, _ := record["admin_of"].(map[string]any)
		userOf, _ := record["user_of"].(map[string]any)
		return map[string]any{"adminOf": adminOf, "userOf": userOf}, nil
	default:
		items, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Countly returned an invalid array response.")
		}
		for _, item := range items {
			if _, ok := item.(map[string]any); !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Countly returned an invalid array response.")
			}
		}
		key := map[string]string{
			"countly.list_session_analytics": "sessions",
			"countly.list_event_analytics":   "events",
		}[req.ActionID]
		return map[string]any{key: items}, nil
	}
}

func countlyCheckBaseURL(credentials string, allowPrivate bool) error {
	var credential struct {
		BaseURL string `json:"baseUrl"`
	}
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return contract.Errorf(contract.ErrCredentialInvalid, "The Countly Connection credential must be JSON with apiKey and baseUrl.")
	}
	raw := strings.TrimSpace(credential.BaseURL)
	if raw == "" {
		return contract.Errorf(contract.ErrCredentialInvalid, "The Countly Connection credential needs a baseUrl.")
	}
	parsed, err := url.Parse(raw)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" ||
		parsed.User != nil || (parsed.Path != "" && parsed.Path != "/") {
		return contract.Errorf(contract.ErrInvalidInput, "baseUrl must be an HTTP(S) instance root URL without credentials or a path.")
	}
	if !allowPrivate {
		if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
			return contract.Errorf(contract.ErrInvalidInput, "baseUrl must be a public HTTP(S) instance root URL.")
		}
	}
	return nil
}

func countlyDecode(raw []byte, status int) (any, string) {
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		if status < 200 || status >= 300 {
			return nil, strings.TrimSpace(string(raw))
		}
		return nil, "Countly returned invalid JSON."
	}
	if record, ok := value.(map[string]any); ok {
		for _, key := range []string{"message", "error", "result"} {
			if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
				return value, strings.TrimSpace(text)
			}
		}
		return value, ""
	}
	return value, ""
}
